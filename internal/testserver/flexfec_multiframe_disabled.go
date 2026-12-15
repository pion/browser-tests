// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

//go:build !pion_flexfec_multiframe

package testserver

import (
	"errors"

	"github.com/pion/webrtc/v4"
)

var errFlexFECMultiFrameUnavailable = errors.New("flexfec.MultiFrame is unavailable in this test-server build")

func flexfecMultiFrameSupport() featureSupport {
	return featureSupport{Reason: errFlexFECMultiFrameUnavailable.Error()}
}

func newFlexFECPeer(webrtc.SettingEngine, webrtc.Configuration) (*webrtc.PeerConnection, error) {
	return nil, errFlexFECMultiFrameUnavailable
}
