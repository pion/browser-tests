// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

package testserver

import (
	"errors"
	"io"
	"strings"
	"sync"

	"github.com/pion/interceptor"
	"github.com/pion/interceptor/pkg/packetdump"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
)

// Allow two 256-packet sources plus browser startup and padding packets.
const maxRTPObservations = 2048

var errInvalidRTPPadding = errors.New("invalid RTP padding")

type redSourceOptions struct {
	Tracks int `json:"tracks"`
}

type observedRTP struct {
	SSRC           uint32 `json:"ssrc"`
	SequenceNumber uint16 `json:"sequenceNumber"`
	Timestamp      uint32 `json:"timestamp"`
	PayloadType    uint8  `json:"payloadType"`
	Payload        []byte `json:"payload"`
	Padding        bool   `json:"padding,omitempty"`
	PaddingSize    uint8  `json:"paddingSize,omitempty"`
}

type rtpSnapshot struct {
	Inbound     []observedRTP `json:"inbound"`
	Outbound    []observedRTP `json:"outbound"`
	Application []observedRTP `json:"application"`
	Source      []observedRTP `json:"source"`
	Errors      []string      `json:"errors"`
	Truncated   bool          `json:"truncated"`
}

// RED peers retain a bounded prefix; ordinary peers have no recorder.
type rtpRecorder struct {
	*packetdump.ReceiverInterceptorFactory
	mu           sync.Mutex
	observation  rtpSnapshot
	sourceTracks int
}

func newRTPRecorder(source *redSourceOptions) (*rtpRecorder, error) {
	tracks := 1
	if source != nil && source.Tracks != 0 {
		tracks = source.Tracks
	}
	if tracks < 1 || tracks > 2 {
		return nil, errors.New("redSource tracks must be between 1 and 2")
	}

	recorder := &rtpRecorder{sourceTracks: tracks}
	receiver, err := packetdump.NewReceiverInterceptor(packetdump.PacketLog(recorder))
	if err != nil {
		return nil, err
	}
	recorder.ReceiverInterceptorFactory = receiver

	return recorder, nil
}

func observeRTP(header *rtp.Header, payload []byte) observedRTP {
	return observedRTP{
		SSRC: header.SSRC, SequenceNumber: header.SequenceNumber, Timestamp: header.Timestamp,
		PayloadType: header.PayloadType, Payload: append([]byte{}, payload...),
		Padding: header.Padding, PaddingSize: header.PaddingSize,
	}
}

func (r *rtpRecorder) record(target *[]observedRTP, header *rtp.Header, payload []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(*target) >= maxRTPObservations {
		r.observation.Truncated = true

		return
	}
	*target = append(*target, observeRTP(header, payload))
}

func (r *rtpRecorder) recordError(err error) {
	if err == nil || errors.Is(err, io.EOF) || errors.Is(err, io.ErrClosedPipe) {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.observation.Errors) < 8 {
		r.observation.Errors = append(r.observation.Errors, err.Error())
	}
}

func (r *rtpRecorder) snapshot() rtpSnapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	// Payloads are copied on capture and never mutated.
	return rtpSnapshot{
		Inbound:     append([]observedRTP{}, r.observation.Inbound...),
		Outbound:    append([]observedRTP{}, r.observation.Outbound...),
		Application: append([]observedRTP{}, r.observation.Application...),
		Source:      append([]observedRTP{}, r.observation.Source...),
		Errors:      append([]string{}, r.observation.Errors...),
		Truncated:   r.observation.Truncated,
	}
}

func (r *rtpRecorder) NewInterceptor(id string) (interceptor.Interceptor, error) {
	receiver, err := r.ReceiverInterceptorFactory.NewInterceptor(id)
	if err != nil {
		return nil, err
	}

	return newRTPObserver(r, receiver), nil
}

// Infer the stream type from packetdump so the same Opus filter works
// with both the reader and processor APIs.
type remoteReceiver[T any] interface {
	BindRemoteStream(*interceptor.StreamInfo, T) T
	io.Closer
}

type rtpObserver[T any] struct {
	interceptor.NoOp
	recorder *rtpRecorder
	receiver remoteReceiver[T]
}

func newRTPObserver[T any](r *rtpRecorder, receiver remoteReceiver[T]) *rtpObserver[T] {
	return &rtpObserver[T]{recorder: r, receiver: receiver}
}

func (o *rtpObserver[T]) Close() error {
	return o.receiver.Close()
}

func (o *rtpObserver[T]) BindLocalStream(
	info *interceptor.StreamInfo, writer interceptor.RTPWriter,
) interceptor.RTPWriter {
	if !strings.EqualFold(info.MimeType, "audio/opus") {
		return writer
	}

	return interceptor.RTPWriterFunc(func(header *rtp.Header, payload []byte, attrs interceptor.Attributes) (int, error) {
		o.recorder.record(&o.recorder.observation.Outbound, header, payload)
		n, err := writer.Write(header, payload, attrs)
		o.recorder.recordError(err)

		return n, err
	})
}

func (o *rtpObserver[T]) BindRemoteStream(info *interceptor.StreamInfo, next T) T {
	if !strings.EqualFold(info.MimeType, "audio/opus") {
		return next
	}

	return o.receiver.BindRemoteStream(info, next)
}

func (r *rtpRecorder) LogRTCPPackets([]rtcp.Packet, interceptor.Attributes) {}

func (r *rtpRecorder) LogRTPPacket(header *rtp.Header, payload []byte, _ interceptor.Attributes) {
	// packetdump includes wire padding in the payload and shares the header.
	if header.Padding {
		var padding uint8
		if len(payload) > 0 {
			padding = payload[len(payload)-1]
		}
		if padding == 0 || int(padding) > len(payload) {
			r.recordError(errInvalidRTPPadding)

			return
		}
		padded := *header
		padded.PaddingSize = padding
		header = &padded
		payload = payload[:len(payload)-int(padding)]
	}

	r.record(&r.observation.Inbound, header, payload)
}
