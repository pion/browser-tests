// SPDX-FileCopyrightText: 2026 The Pion community <https://pion.ly>
// SPDX-License-Identifier: MIT

package testserver

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOptionalBoolOption(t *testing.T) {
	old := struct{ ICERestart bool }{}
	current := struct{ DTLSRestart bool }{}
	wrongType := struct{ DTLSRestart string }{}
	require.False(t, boolOption(&old, "DTLSRestart").IsValid())
	require.False(t, boolOption(&wrongType, "DTLSRestart").IsValid())
	require.False(t, boolOption(nil, "DTLSRestart").IsValid())
	require.False(t, boolOption(current, "DTLSRestart").IsValid())
	field := boolOption(&current, "DTLSRestart")
	require.True(t, field.IsValid())
	field.SetBool(true)
	require.True(t, current.DTLSRestart)
}

func TestFeatureDiscoveryAndOptionalOffer(t *testing.T) {
	server := New()
	defer server.Close()
	mux := http.NewServeMux()
	server.Register(mux)
	call := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(method, path, strings.NewReader(body)))

		return response
	}
	response := call("GET", "/features", "")
	require.Equal(t, http.StatusOK, response.Code)
	var capabilities map[string]featureSupport
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &capabilities))
	require.Contains(t, capabilities, "dtlsRestart")
	require.Contains(t, capabilities, "opusRED")
	response = call("POST", "/peers", `{}`)
	require.Equal(t, http.StatusOK, response.Code)
	var created map[string]string
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &created))
	peerPath := "/peers/" + created["id"]
	require.Equal(t, http.StatusOK, call("POST", peerPath+"/create-data-channel", `{"label":"test"}`).Code)
	response = call("POST", peerPath+"/create-offer", `{"iceRestart":false}`)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	response = call("POST", peerPath+"/create-offer", `{"dtlsRestart":true}`)
	if capabilities["dtlsRestart"].Supported {
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		require.Contains(t, response.Body.String(), "a=tls-id:")
	} else {
		require.Equal(t, http.StatusNotImplemented, response.Code)
		require.NotEmpty(t, capabilities["dtlsRestart"].Reason)
		require.Contains(t, response.Body.String(), capabilities["dtlsRestart"].Reason)
	}
	response = call("POST", "/peers", `{"opusRED":true,"behavior":"media-echo"}`)
	if capabilities["opusRED"].Supported {
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &created))
		response = call("POST", "/peers/"+created["id"]+"/create-offer", `{}`)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		require.Contains(t, response.Body.String(), "a=rtpmap:63 red/48000/2")
		require.Contains(t, response.Body.String(), "a=fmtp:63 111/111")
		for _, profile := range []struct{ name, direction string }{
			{"red-audio-send", "sendonly"}, {"red-audio-receive", "recvonly"},
		} {
			response = call("POST", "/peers", `{"opusRED":true,"behavior":"`+profile.name+`"}`)
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &created))
			profilePath := "/peers/" + created["id"]
			response = call("GET", profilePath+"/rtp", "")
			require.Equal(t, http.StatusOK, response.Code)
			require.Contains(t, response.Body.String(), `"source":[]`)
			response = call("POST", profilePath+"/create-offer", `{}`)
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			require.Contains(t, response.Body.String(), "a="+profile.direction)
		}
	} else {
		require.Equal(t, http.StatusNotImplemented, response.Code)
		require.NotEmpty(t, capabilities["opusRED"].Reason)
		require.Contains(t, response.Body.String(), capabilities["opusRED"].Reason)
	}
}

func TestFlexFECMultiFrameFeature(t *testing.T) {
	server := New()
	defer server.Close()
	mux := http.NewServeMux()
	server.Register(mux)

	support, ok := features()["flexfecMultiFrame"]
	require.True(t, ok, "feature is always advertised")

	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest("POST", "/peers", strings.NewReader(`{"behavior":"flexfec-echo"}`)))
	if support.Supported {
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		var created map[string]string
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &created))
		offer := httptest.NewRecorder()
		mux.ServeHTTP(offer, httptest.NewRequest("POST", "/peers/"+created["id"]+"/create-offer", strings.NewReader(`{}`)))
		require.Equal(t, http.StatusOK, offer.Code, offer.Body.String())
		require.Contains(t, offer.Body.String(), "flexfec-03/90000")
	} else {
		require.NotEmpty(t, support.Reason)
		require.Equal(t, http.StatusBadRequest, response.Code, "behavior needs the feature")
		require.Contains(t, response.Body.String(), support.Reason)
	}
}
