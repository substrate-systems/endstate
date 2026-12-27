// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"math/rand"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// slowlyColliding compares each claim with every other one.
func slowlyColliding(claims []ownedConfigRestoreClaim) map[string]bool {
	colliding := map[string]bool{}
	for left := range claims {
		for right := left + 1; right < len(claims); right++ {
			one, other := claims[left], claims[right]
			if concreteConfigRestoreClaimsOverlap(one.claim, other.claim) && (one.ownerKey() != other.ownerKey() || one.claim != other.claim) {
				colliding[one.claim], colliding[other.claim] = true, true
			}
		}
	}
	return colliding
}

// The quick search for targets that meet finds the same ones as a comparison of all pairs.
func TestCollidingClaimsAgainstAllPairs(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	for _, name := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME"} {
		t.Setenv(name, filepath.Join(home, name))
	}
	random := rand.New(rand.NewSource(1))
	join := func(separator string) string {
		parts := make([]string, 1+random.Intn(4))
		for index := range parts {
			parts[index] = []string{"a", "b", "ab", "a b", "a.b"}[random.Intn(5)]
		}
		return strings.Join(parts, separator)
	}
	config := filepath.ToSlash(filepath.Join(home, "XDG_CONFIG_HOME"))
	kinds := []func() string{
		func() string { return "file\x00/" + join("/") },
		func() string { return "file\x00/" + join("/") },
		func() string { return "file\x00" }, // the root folder
		func() string {
			return "file\x00" + config + []string{"", "/dconf", "/dconf/user", "/dconf/user/a", "/kwinrc", "/dconfs"}[random.Intn(6)]
		},
		func() string { return "registry-key\x00" + join(`\`) },
		func() string { return "registry-value\x00" + join(`\`) + "\x00" + []string{"", "a"}[random.Intn(2)] },
		func() string {
			return "desktop\x00" + join("/") + "\x00" + []string{"${xdg.config}/dconf/user", "${xdg.config}/kwinrc", ""}[random.Intn(3)]
		},
	}
	some, none, covered := 0, 0, 0
	for round := range 4000 {
		var claims []ownedConfigRestoreClaim
		for range 1 + random.Intn(9) {
			one := ownedConfigRestoreClaim{claim: kinds[random.Intn(len(kinds))]()}
			switch random.Intn(3) {
			case 0:
				one.kind, one.setIndex = "generation", random.Intn(3)
			case 1:
				one.kind, one.captureID = "legacy", string(rune('a'+random.Intn(3)))
			default:
				one.kind, one.actionIndex = "ordinary", len(claims)
			}
			claims = append(claims, one)
		}
		want, got := slowlyColliding(claims), collidingClaims(claims)
		for _, one := range claims {
			if got[one.claim] != want[one.claim] {
				t.Fatalf("round %d: %q collides: %v, want %v, in %+v", round, one.claim, got[one.claim], want[one.claim], claims)
			}
			if want[one.claim] {
				some++
				if strings.HasPrefix(one.claim, "desktop\x00") {
					covered++
				}
			} else {
				none++
			}
		}
	}
	if some < 1000 || none < 1000 || covered < 100 && runtime.GOOS != "windows" { // which has no desktop settings
		t.Errorf("%d claims collide, %d of them desktop values, and %d do not: the claims prove too little", some, covered, none)
	}
}
