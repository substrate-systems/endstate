// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package auth orchestrates the Hosted Backup login/logout/refresh/recover
// flows defined in docs/contracts/hosted-backup-contract.md §5–§6.
//
// The crypto operations (Argon2id KDF, DEK wrap/unwrap) live in
// internal/backup/crypto and are STUBS until PROMPT 3 lands. Until then,
// any flow that requires deriving keys (login, signup, recover, push,
// pull) returns a "crypto: not implemented" error and surfaces
// INTERNAL_ERROR to the user. The orchestration code is real; the
// cryptographic primitives are not.
package auth

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/backup/keychain"
	"github.com/Artexis10/endstate/go-engine/internal/backup/oidc"
)

// accessSkewBuffer is how much wall-clock margin we add when deciding
// whether a cached access token is "still good enough to use". Keeps a
// freshly-hydrated token from being judged expired in flight just
// because the substrate clock is a few seconds ahead of ours.
const accessSkewBuffer = 30 * time.Second

// persistedAccess is the on-disk JSON shape of the `endstate-access-{userId}`
// keychain entry. Kept tiny on purpose: any growth here should be a
// versioned migration, not an additive struct field — the keychain has no
// schema-version channel of its own.
type persistedAccess struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// SessionStore caches the access + refresh tokens for the current process
// invocation. The refresh token is also persisted to the OS keychain so
// it survives process restarts.
type SessionStore struct {
	mu     sync.Mutex
	userID string
	// storedFor is the person whose refresh token this process read from the
	// keychain or wrote to it.
	storedFor      string
	email          string
	accessToken    string
	accessExpiry   time.Time
	refreshToken   string
	subscription   string
	keychainClient keychain.Keychain
	refreshFn      refreshFunc

	// lastHydrateErr is the most recent non-ErrNotFound error encountered
	// by HydrateFromCurrent when reading the current-user pointer, or nil
	// if the keychain is healthy. Surfaced to the user via
	// `backup status` so a flaky keychain doesn't read identically to "no
	// session" — the original review-endstate finding on the keychain-fix
	// commit. ErrNotFound at the pointer (i.e. genuinely signed out) is
	// not recorded; only access failures (permissions, locked store, etc.)
	// land here.
	lastHydrateErr error
}

// NewSessionStore constructs a SessionStore backed by the supplied
// keychain. Pass keychain.NewSystem() in production paths.
func NewSessionStore(kc keychain.Keychain) *SessionStore {
	return &SessionStore{keychainClient: kc}
}

// Hydrate loads the persisted refresh token for userID from the keychain
// into the in-memory session. Called by command handlers on startup so
// subsequent calls have a session to act on. Returns keychain.ErrNotFound
// if no refresh token is persisted (i.e. the user is signed out).
//
// Also opportunistically loads the persisted access token + expiry from
// the F4 entry: if present and not yet within accessSkewBuffer of
// expiry, the in-memory accessToken/accessExpiry fields are populated so
// the next request can skip the 401-refresh hop. Missing or expired
// access entries are silently ignored — the refresh path is the fallback.
func (s *SessionStore) Hydrate(userID string) error {
	rt, err := s.keychainClient.Load(keychain.AccountForUser(userID))
	if err != nil {
		return err
	}
	access, accessExp := s.loadCachedAccess(userID)
	s.mu.Lock()
	s.userID = userID
	s.storedFor = userID
	s.refreshToken = string(rt)
	s.accessToken = access
	s.accessExpiry = accessExp
	s.mu.Unlock()
	return nil
}

// loadCachedAccess reads and validates the F4 access-token entry for the
// given userId. Returns ("", time.Time{}) when the entry is missing,
// unparseable, or within accessSkewBuffer of expiring — in all such
// cases the caller falls through to the refresh path.
func (s *SessionStore) loadCachedAccess(userID string) (string, time.Time) {
	raw, err := s.keychainClient.Load(keychain.AccountForAccessToken(userID))
	if err != nil {
		return "", time.Time{}
	}
	var entry persistedAccess
	if err := json.Unmarshal(raw, &entry); err != nil {
		return "", time.Time{}
	}
	if entry.Token == "" || entry.ExpiresAt.IsZero() {
		return "", time.Time{}
	}
	if time.Now().Add(accessSkewBuffer).After(entry.ExpiresAt) {
		return "", time.Time{}
	}
	return entry.Token, entry.ExpiresAt
}

// Persist writes the refresh token to the keychain under the canonical
// account name for the current userID, and records the userID in the
// fixed current-user pointer so a subsequent fresh process can find it
// via HydrateFromCurrent. Called after a successful login, signup, claim, or
// recover-finalize. Idempotent.
//
// The pointer goes first. When a later write fails or the process ends there, a
// sign-out still finds what was written. The person has to sign in again.
func (s *SessionStore) Persist() error {
	s.mu.Lock()
	uid, rt := s.userID, s.refreshToken
	s.mu.Unlock()
	if uid == "" || rt == "" {
		return nil
	}
	if err := s.keychainClient.Store(keychain.AccountForCurrentUser(), []byte(uid)); err != nil {
		return err
	}
	return s.PersistTokens()
}

// PersistTokens is Persist for a refresh: the person is signed in already, so it
// leaves the pointer alone. Another person can have signed in at the last moment.
func (s *SessionStore) PersistTokens() error {
	s.mu.Lock()
	uid := s.userID
	rt := s.refreshToken
	access := s.accessToken
	accessExp := s.accessExpiry
	s.mu.Unlock()
	if uid == "" || rt == "" {
		return nil
	}
	if err := s.keychainClient.Store(keychain.AccountForUser(uid), []byte(rt)); err != nil {
		return err
	}
	s.mu.Lock()
	s.storedFor = uid
	s.mu.Unlock()
	// F4: persist the access token alongside the refresh token when the
	// caller supplied a parsed expiry. With no expiry we can't decide
	// when to evict, so we skip rather than store an entry we can't
	// trust. Callers (login/refresh) that parse the JWT pass a real
	// expiry; pre-F4 callers fall through harmlessly.
	if access != "" && !accessExp.IsZero() {
		entry, mErr := json.Marshal(persistedAccess{Token: access, ExpiresAt: accessExp})
		if mErr != nil {
			return mErr
		}
		if err := s.keychainClient.Store(keychain.AccountForAccessToken(uid), entry); err != nil {
			return err
		}
	}
	return nil
}

// HydrateFromCurrent loads the active userID from the fixed current-user
// pointer and then loads the refresh token for that userID into the
// in-memory session. Called by the stack factory before returning to a
// command handler so every command starts hydrated.
//
// Always returns nil so the stack factory does not need to special-case
// signed-out vs broken-keychain. Two distinct outcomes are encoded:
//
//   - keychain.ErrNotFound at the pointer → signed-out; lastHydrateErr
//     is cleared.
//   - any other error at the pointer → keychain access failure;
//     lastHydrateErr is set and `backup status` surfaces it via the
//     KeychainError field. Session stays empty.
//
// A successful pointer read followed by a Hydrate failure is treated as
// signed-out without recording the error — that case is "stale pointer"
// (pointer present, refresh entry absent), rare in practice, and self-
// heals on the next login.
func (s *SessionStore) HydrateFromCurrent() error {
	uidBytes, err := s.keychainClient.Load(keychain.AccountForCurrentUser())
	if err != nil {
		s.mu.Lock()
		if err == keychain.ErrNotFound {
			s.lastHydrateErr = nil
		} else {
			s.lastHydrateErr = err
		}
		s.mu.Unlock()
		return nil
	}
	s.mu.Lock()
	s.lastHydrateErr = nil
	s.mu.Unlock()
	uid := string(uidBytes)
	if uid == "" {
		return nil
	}
	if err := s.Hydrate(uid); err != nil {
		return nil
	}
	return nil
}

// LastHydrateError returns the most recent non-ErrNotFound error from
// HydrateFromCurrent's pointer load, or nil if the last hydration was
// healthy or genuinely signed out. `backup status` reads this to populate
// the StatusResult.KeychainError field so users can tell "no session"
// apart from "keychain is broken".
func (s *SessionStore) LastHydrateError() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastHydrateErr
}

// Person is who is signed in on this computer, or "". It comes from the keychain
// when the session has none, because a session is empty too after a failed read.
func (s *SessionStore) Person() (string, error) {
	s.mu.Lock()
	uid := s.userID
	s.mu.Unlock()
	if uid != "" {
		return uid, nil
	}
	return s.personInKeychain()
}

// Forget clears the in-memory session and removes the keys and tokens of uid from
// the keychain. Idempotent: returns nil when nothing was there. An error means that
// something can still be there; the pointer to the person then stays, so that a
// retry finds the rest.
func (s *SessionStore) Forget(uid string) error {
	s.mu.Lock()
	s.userID = ""
	s.email = ""
	s.accessToken = ""
	s.accessExpiry = time.Time{}
	s.refreshToken = ""
	s.subscription = ""
	s.mu.Unlock()
	if uid == "" {
		return nil
	}
	if err := s.forgetPerson(uid); err != nil {
		return err
	}
	// Another person can have signed in since this session read the keychain. The
	// pointer is then theirs, and without it nothing finds their keys.
	if now, err := s.personInKeychain(); err != nil || (now != "" && now != uid) {
		return err
	}
	return s.deleteIfThere(keychain.AccountForCurrentUser())
}

// ForgetAnother removes the keys and tokens of the person who is signed in on
// this computer, unless it is userID. Without it they would stay in the keychain
// after a second person signs in, and nothing would point to them any more.
func (s *SessionStore) ForgetAnother(userID string) error {
	uid, err := s.personInKeychain()
	if err != nil || uid == "" || uid == userID {
		return err
	}
	return s.forgetPerson(uid)
}

// Left says that userID was signed in through the keychain and is not any more:
// the refresh token is gone, or another person signed in.
func (s *SessionStore) Left(userID string) bool {
	s.mu.Lock()
	stored := s.storedFor == userID
	s.mu.Unlock()
	if uid, err := s.personInKeychain(); err == nil && uid != "" && uid != userID {
		return true
	}
	_, err := s.keychainClient.Load(keychain.AccountForUser(userID))
	return stored && err == keychain.ErrNotFound
}

// Replaced says that the tokens of userID are not those that a refresh started
// with: the person left, or signed in again and has newer ones.
func (s *SessionStore) Replaced(userID, refreshToken string) bool {
	if s.Left(userID) {
		return true
	}
	stored, err := s.keychainClient.Load(keychain.AccountForUser(userID))
	return err == nil && string(stored) != refreshToken
}

func (s *SessionStore) personInKeychain() (string, error) {
	uid, err := s.keychainClient.Load(keychain.AccountForCurrentUser())
	if err == keychain.ErrNotFound {
		return "", nil
	}
	return string(uid), err
}

// forgetPerson tries every entry and returns the first error. The refresh token
// goes last and only after the others: it is what makes the next command find the
// person signed in, and offer a sign-out again.
func (s *SessionStore) forgetPerson(uid string) error {
	var firstErr error
	for _, account := range []string{
		keychain.AccountForDEK(uid), keychain.AccountForWrappedDEK(uid), keychain.AccountForAccessToken(uid),
	} {
		if err := s.deleteIfThere(account); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if firstErr != nil {
		return firstErr
	}
	return s.deleteIfThere(keychain.AccountForUser(uid))
}

func (s *SessionStore) deleteIfThere(account string) error {
	if err := s.keychainClient.Delete(account); err != nil && err != keychain.ErrNotFound {
		return err
	}
	return nil
}

// StoreDEK persists the unwrapped DEK to the keychain under the canonical
// account for the current userId. Returns an error if the session has no
// userId (caller should set tokens first) or the keychain write fails.
//
// The DEK never appears on stdout, in logs, or in error messages. Callers
// SHOULD zero their local copy after StoreDEK returns; the keychain is
// the only place the DEK lives long-term.
func (s *SessionStore) StoreDEK(dek []byte) error {
	s.mu.Lock()
	uid := s.userID
	s.mu.Unlock()
	if uid == "" {
		return errors.New("session: cannot store DEK without a userId; call SetTokens first")
	}
	return s.keychainClient.Store(keychain.AccountForDEK(uid), dek)
}

// LoadDEK reads the unwrapped DEK from the keychain. Returns
// keychain.ErrNotFound if no DEK is persisted (e.g. the user logged out
// or has not signed in since this engine version). The returned slice is
// a fresh copy the caller may zero.
func (s *SessionStore) LoadDEK() ([]byte, error) {
	s.mu.Lock()
	uid := s.userID
	s.mu.Unlock()
	if uid == "" {
		return nil, errors.New("session: cannot load DEK without a userId; hydrate first")
	}
	return s.keychainClient.Load(keychain.AccountForDEK(uid))
}

// ClearDEK removes the DEK keychain entry for the current userId.
// Idempotent: returns nil if the entry was already absent.
func (s *SessionStore) ClearDEK() error {
	s.mu.Lock()
	uid := s.userID
	s.mu.Unlock()
	if uid == "" {
		return nil
	}
	if err := s.keychainClient.Delete(keychain.AccountForDEK(uid)); err != nil && err != keychain.ErrNotFound {
		return err
	}
	return nil
}

// StoreWrappedDEK persists the masterKey-wrapped DEK (60 bytes, supplied
// as a base64 string from substrate's signup / login / recover-finalize
// responses) so subsequent push calls can populate the manifest's
// `wrappedDEK` field per contract §3 without rederiving the masterKey.
//
// Stored as raw bytes in the keychain; the base64 encoding is restored
// in LoadWrappedDEK so callers see the same string substrate returned.
func (s *SessionStore) StoreWrappedDEK(b64 string) error {
	s.mu.Lock()
	uid := s.userID
	s.mu.Unlock()
	if uid == "" {
		return errors.New("session: cannot store wrappedDEK without a userId; call SetTokens first")
	}
	return s.keychainClient.Store(keychain.AccountForWrappedDEK(uid), []byte(b64))
}

// LoadWrappedDEK reads the cached wrappedDEK for the current userId,
// returning the same base64 string previously passed to StoreWrappedDEK.
// Returns keychain.ErrNotFound if no entry is present.
func (s *SessionStore) LoadWrappedDEK() (string, error) {
	s.mu.Lock()
	uid := s.userID
	s.mu.Unlock()
	if uid == "" {
		return "", errors.New("session: cannot load wrappedDEK without a userId; hydrate first")
	}
	b, err := s.keychainClient.Load(keychain.AccountForWrappedDEK(uid))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// SetTokens updates the cached access + refresh tokens and the subscription
// hint. Called after every successful login/refresh response.
func (s *SessionStore) SetTokens(userID, email, access, refresh, subscription string, accessExpiry time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.userID = userID
	s.email = email
	s.accessToken = access
	s.accessExpiry = accessExpiry
	s.refreshToken = refresh
	s.subscription = subscription
}

// Snapshot returns a read-only view of the session state.
type Snapshot struct {
	UserID             string
	Email              string
	AccessToken        string
	AccessExpiry       time.Time
	RefreshToken       string
	SubscriptionStatus string
}

// Snapshot returns a copy of the current session state. Nil-safe for the
// "not signed in" case; the returned Snapshot has empty fields.
func (s *SessionStore) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Snapshot{
		UserID:             s.userID,
		Email:              s.email,
		AccessToken:        s.accessToken,
		AccessExpiry:       s.accessExpiry,
		RefreshToken:       s.refreshToken,
		SubscriptionStatus: s.subscription,
	}
}

// SignedIn reports whether the store currently has a refresh token. A
// stale or expired access token still counts as signed in — the next
// request will refresh.
func (s *SessionStore) SignedIn() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.refreshToken != ""
}

// AccessToken implements client.TokenProvider.
//
// F4: when the cached expiry is non-zero and within accessSkewBuffer of
// expiring, return "" so the client.go 401-refresh hook fires on the
// next request instead of sending a doomed bearer. When the expiry is
// zero ("unknown") we trust the cached token — keeps pre-F4 callers
// (and the recovery-finalize bearer, which has no parsed exp) working
// unchanged.
func (s *SessionStore) AccessToken(_ context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.accessExpiry.IsZero() && time.Now().Add(accessSkewBuffer).After(s.accessExpiry) {
		return "", nil
	}
	return s.accessToken, nil
}

// RefreshAccessToken implements client.TokenProvider. Invoked by the
// client wrapper after a 401 to refresh the access token using the cached
// refresh token. The actual HTTP call lives on the high-level Authenticator
// (added in subsequent commits) — this default returns the cached value
// to keep the wiring compilable; an Authenticator implementation provided
// to a SessionStore via WithRefreshFn replaces it.
func (s *SessionStore) RefreshAccessToken(ctx context.Context) (string, error) {
	s.mu.Lock()
	fn := s.refreshFn
	s.mu.Unlock()
	if fn == nil {
		return s.AccessToken(ctx)
	}
	return fn(ctx)
}

// refreshFn is set by SessionStore.WithRefreshFn so the high-level
// Authenticator can wire its substrate /api/auth/refresh call.
type refreshFunc func(ctx context.Context) (string, error)

// WithRefreshFn installs the refresh callback. Returns the receiver for
// chaining.
func (s *SessionStore) WithRefreshFn(fn refreshFunc) *SessionStore {
	s.mu.Lock()
	s.refreshFn = fn
	s.mu.Unlock()
	return s
}

// Issuer is the canonical name of the configured backend, surfaced in
// status output. Stored next to the session so command handlers don't
// need to plumb it separately.
type Issuer struct {
	URL      string
	Audience string
}

// IssuerFromOIDC builds an Issuer from an oidc.Client.
func IssuerFromOIDC(c *oidc.Client, audience string) Issuer {
	return Issuer{URL: c.IssuerURL(), Audience: audience}
}
