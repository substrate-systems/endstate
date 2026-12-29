// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package addresses

import "regexp"

// The names that a query gives to a login, without case and punctuation. They are the parameters of OAuth,
// signed storage addresses and package registries, not words of a text. Each server can choose others, so the
// list is no proof that an address holds no login. All who look at such a name take it from here:
//
//   - HoldsLogin leaves an address out of a save, and says so. A name too many does little harm there.
//   - SettingsHoldLogin warns a person, so it takes no name with several meanings.
//   - MayNameLogin is for the settings that a person gives to others.
var (
	// nosemgrep: ep-word-search-go -- names of query parameters in a parsed address, not free text
	passwordNames = regexp.MustCompile(`(?:password|passwd|passphrase|passcode)$|^(?:pass|pwd|pw)$`)
	// nosemgrep: ep-word-search-go -- names of query parameters in a parsed address, not free text
	keyNames = regexp.MustCompile(`^(?:x|xamz|xgoog|xms)?(?:access|api|auth|bearer|bot|client|deploy|id|oauth|personalaccess|private|refresh|sas|secret|security|session)?token$|` +
		`(?:api|access|secret|private|shared|auth|subscription)key$|(?:secret|signature|credentials?|authorization)$|^(?:sig|jwt|creds?|bearer)$`)
	// severalMeanings are names such as nextPageToken. The value of one can be a login.
	// nosemgrep: ep-word-search-go -- names of query parameters in a parsed address, not free text
	severalMeanings = regexp.MustCompile(`token$|^(?:auth|key|pat|session|sessionid|sid|sas|code|otp|oauth|login)$`)
	// loginWords are in a name such as tokenValue or sortKey.
	// nosemgrep: ep-word-search-go -- names of query parameters in a parsed address, not free text
	loginWords = regexp.MustCompile(`pass|pwd|token|secret|credential|signature|jwt|(?:key|auth|sig)$`)
)

func namesPassword(name string) bool { return passwordNames.MatchString(name) }

func namesKey(name string) bool { return keyNames.MatchString(name) }

func namesLogin(name string) bool {
	return namesPassword(name) || namesKey(name) || severalMeanings.MatchString(name)
}

// MayNameLogin says whether the name of a query parameter says password, token, key or signature, also as a part of it.
func MayNameLogin(name string) bool {
	name = lettersAndDigits(name)
	return namesPassword(name) || namesKey(name) || loginWords.MatchString(name)
}
