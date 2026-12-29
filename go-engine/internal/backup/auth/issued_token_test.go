// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package auth_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/backup/keychain"
)

// Sign-in stores the token that the server gives, and each later command sends it. A token that another
// key signed, that belongs to another person or that never ends must not become the session.
func TestAuthenticator_CompleteLogin_StoresNoTokenThatItCannotTrust(t *testing.T) {
	_, otherKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	for name, token := range map[string]func(*fakeBackend) string{
		"signed by another key": func(fb *fakeBackend) string {
			stranger := &fakeBackend{srv: fb.srv, privateKey: otherKey}
			return stranger.accessToken(t, "user-1")
		},
		"of another person": func(fb *fakeBackend) string { return fb.accessToken(t, "user-2") },
		"without an end":    func(fb *fakeBackend) string { return fb.accessTokenWithExpiry(t, "user-1", time.Time{}) },
	} {
		t.Run(name, func(t *testing.T) {
			fb := newFakeBackend(t)
			fb.loginCompleteFn = func(w http.ResponseWriter, _ *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]string{
					"userId": "user-1", "accessToken": token(fb), "refreshToken": "refresh-1", "wrappedDEK": "AAAA",
				})
			}
			a, kc := newAuthForTest(t, fb)
			if _, err := a.CompleteLogin(context.Background(), "user@example.com", []byte("server-pw")); err == nil {
				t.Error("CompleteLogin() accepts the token")
			}
			if _, err := kc.Load(keychain.AccountForUser("user-1")); err == nil || a.Session().SignedIn() {
				t.Error("the session is stored")
			}
		})
	}
}
