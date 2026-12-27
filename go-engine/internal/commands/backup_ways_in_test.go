// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/backup"
	"github.com/Artexis10/endstate/go-engine/internal/backup/crypto"
	"github.com/Artexis10/endstate/go-engine/internal/backup/keychain"
	"github.com/Artexis10/endstate/go-engine/internal/commands"
)

// The server keeps what a new account sends and cannot check it. So a wrong key shows only when the
// person needs a backup on another computer, and nothing opens it then. Each way in must give the data
// key that the first computer encrypts with.
func TestEveryWayIntoAnAccountOpensTheSameBackups(t *testing.T) {
	if testing.Short() {
		t.Skip("Argon2id v1 floor parameters are heavy; skipped in short mode")
	}
	for _, start := range []commands.BackupFlags{
		{Subcommand: "signup", Email: "user@example.com"},
		{Subcommand: "claim", Token: validClaimTokenFixture},
	} {
		t.Run(start.Subcommand, func(t *testing.T) {
			server := newKeepingServer(t)
			phraseFile := filepath.Join(t.TempDir(), "recovery.txt")
			start.SaveRecoveryTo = phraseFile
			defer commands.WithSignupReader(func(io.Reader) (string, string, error) { return "first passphrase", "", nil })()
			want := dataKeyAfter(t, server, start)

			signIn := commands.BackupFlags{Subcommand: "login", Email: "user@example.com"}
			readFirst := commands.WithPassphraseReader(func(io.Reader) (string, error) { return "first passphrase", nil })
			if got := dataKeyAfter(t, server, signIn); got != want {
				t.Error("the passphrase opens another data key")
			}
			readFirst()

			saved, err := os.ReadFile(phraseFile)
			if err != nil {
				t.Fatal(err)
			}
			phrase := lastNonHashLine(string(saved))
			defer commands.WithRecoveryReader(func(io.Reader) (string, string, error) { return phrase, "second passphrase", nil })()
			if got := dataKeyAfter(t, server, commands.BackupFlags{Subcommand: "recover", Email: "user@example.com"}); got != want {
				t.Error("the recovery phrase opens another data key")
			}
			defer commands.WithPassphraseReader(func(io.Reader) (string, error) { return "second passphrase", nil })()
			if got := dataKeyAfter(t, server, signIn); got != want {
				t.Error("the passphrase that the recovery set opens another data key")
			}

			// A person can forget the passphrase again, and has only this phrase.
			defer commands.WithRecoveryReader(func(io.Reader) (string, string, error) { return phrase, "third passphrase", nil })()
			if got := dataKeyAfter(t, server, commands.BackupFlags{Subcommand: "recover", Email: "user@example.com"}); got != want {
				t.Error("the recovery phrase opens another data key the second time")
			}
			defer commands.WithPassphraseReader(func(io.Reader) (string, error) { return "third passphrase", nil })()
			if got := dataKeyAfter(t, server, signIn); got != want {
				t.Error("the passphrase of the second recovery opens another data key")
			}
		})
	}
}

// dataKeyAfter runs one command on a computer that has no keys yet, and returns the data key that the
// next backup of that computer uses.
func dataKeyAfter(t *testing.T, server *httptest.Server, flags commands.BackupFlags) string {
	t.Helper()
	keys := keychain.NewMemory()
	defer commands.ReplaceBackupStackFactoryForTest(func() *backup.Stack { return stackForBackend(server, keys) })()
	if _, err := commands.RunBackup(flags); err != nil {
		t.Fatalf("%s: %+v", flags.Subcommand, err)
	}
	key, err := keys.Load(keychain.AccountForDEK("user-1"))
	if err != nil {
		t.Fatalf("%s: %v", flags.Subcommand, err)
	}
	return string(key)
}

// newKeepingServer keeps the account as it was sent. It gives the keys only for the password or the
// proof that belongs to them.
func newKeepingServer(t *testing.T) *httptest.Server {
	t.Helper()
	var kept struct {
		ServerPassword, Salt, WrappedDEK           string
		RecoveryKeyVerifier, RecoveryKeyWrappedDEK string
		KDFParams                                  crypto.KDFParams
	}
	rest, mux := http.NewServeMux(), http.NewServeMux()
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	addAuthRoutes(rest, server)
	mux.Handle("/", rest)
	reply := func(w http.ResponseWriter, body map[string]any) {
		w.Header().Set("X-Endstate-API-Version", "2.0")
		_ = json.NewEncoder(w).Encode(body)
	}
	signedIn := func(w http.ResponseWriter) {
		reply(w, map[string]any{
			"userId": "user-1", "email": "user@example.com", "accessToken": testAccessToken(server.URL, "user-1"),
			"refreshToken": "refresh", "wrappedDEK": kept.WrappedDEK, "subscriptionStatus": "active",
		})
	}
	create := func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&kept)
		signedIn(w)
	}
	mux.HandleFunc("/api/auth/signup", create)
	mux.HandleFunc("/api/auth/claim", create)
	mux.HandleFunc("/api/auth/login", func(w http.ResponseWriter, r *http.Request) {
		var sent struct{ ServerPassword string }
		_ = json.NewDecoder(r.Body).Decode(&sent)
		switch sent.ServerPassword {
		case "":
			reply(w, map[string]any{"salt": kept.Salt, "kdfParams": kept.KDFParams})
		case kept.ServerPassword:
			signedIn(w)
		default:
			w.WriteHeader(http.StatusUnauthorized)
		}
	})
	mux.HandleFunc("/api/auth/recover", func(w http.ResponseWriter, r *http.Request) {
		var sent struct{ RecoveryKeyProof string }
		_ = json.NewDecoder(r.Body).Decode(&sent)
		if sent.RecoveryKeyProof != kept.RecoveryKeyVerifier {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		reply(w, map[string]any{"recoveryToken": "once", "recoveryKeyWrappedDEK": kept.RecoveryKeyWrappedDEK, "ttlSeconds": 600})
	})
	mux.HandleFunc("/api/auth/recover/finalize", func(w http.ResponseWriter, r *http.Request) {
		var sent struct {
			NewServerPassword, NewSalt, NewWrappedDEK string
			NewKDFParams                              crypto.KDFParams
		}
		_ = json.NewDecoder(r.Body).Decode(&sent)
		kept.ServerPassword, kept.Salt, kept.WrappedDEK, kept.KDFParams = sent.NewServerPassword, sent.NewSalt, sent.NewWrappedDEK, sent.NewKDFParams
		signedIn(w)
	})
	return server
}
