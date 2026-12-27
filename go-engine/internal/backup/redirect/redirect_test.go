// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package redirect

import (
	"errors"
	"net/http"
	"testing"
)

// The request that follows a redirect carries the sign-in token and the body again. Every test server has
// the same address, so only this test has a redirect to another host, or without encryption, on the same port.
func TestBlockCrossOrigin_StopsAtAnotherHostAndWithoutEncryption(t *testing.T) {
	blocked := errors.New("blocked")
	request := func(url string) *http.Request {
		r, err := http.NewRequest(http.MethodPost, url, nil)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	via := []*http.Request{request("https://backup.example:8443/start")}
	for url, want := range map[string]error{
		"https://backup.example:8443/next": nil,
		"https://other.example:8443/next":  blocked,
		"http://backup.example:8443/next":  blocked,
	} {
		if got := BlockCrossOrigin(blocked)(request(url), via); got != want {
			t.Errorf("redirect to %s: %v, want %v", url, got, want)
		}
	}
}
