// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

package testserver

import (
	"log"

	"github.com/pion/rtcp"
	"github.com/pion/webrtc/v4"
)

// flexfecEcho echoes media and forwards keyframe requests for the echoed video back to the
// browser, which owns the encoder.
func flexfecEcho(pc *webrtc.PeerConnection) error {
	return echoMedia(pc, nil, func(packets []rtcp.Packet) {
		for _, packet := range packets {
			switch packet.(type) {
			case *rtcp.PictureLossIndication, *rtcp.FullIntraRequest:
			default:
				continue
			}
			for _, receiver := range pc.GetReceivers() {
				track := receiver.Track()
				if track == nil || track.Kind() != webrtc.RTPCodecTypeVideo {
					continue
				}
				pli := &rtcp.PictureLossIndication{MediaSSRC: uint32(track.SSRC())}
				if err := pc.WriteRTCP([]rtcp.Packet{pli}); err != nil {
					log.Printf("flexfec echo: forward keyframe request: %v", err)
				}
			}
		}
	})
}
