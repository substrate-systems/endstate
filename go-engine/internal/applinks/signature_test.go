// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package applinks

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"testing"
	"time"
)

// field is one field of the subject of a certificate.
func field(value any, id ...int) pkix.AttributeTypeAndValue {
	return pkix.AttributeTypeAndValue{Type: append(asn1.ObjectIdentifier{2, 5, 4}, id...), Value: value}
}

// certificateOf gives a certificate with these fields. An authority with the name "Example Works" issued it.
func certificateOf(t *testing.T, fields ...pkix.AttributeTypeAndValue) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var subject pkix.RDNSequence
	for _, one := range fields {
		subject = append(subject, pkix.RelativeDistinguishedNameSET{one})
	}
	name, err := asn1.Marshal(subject)
	if err != nil {
		t.Fatal(err)
	}
	limits := x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now(), NotAfter: time.Now().Add(time.Hour)}
	authority, leaf := limits, limits
	authority.Subject = pkix.Name{CommonName: "Example Works"}
	leaf.RawSubject, leaf.DNSNames, leaf.EmailAddresses = name, []string{"example.com"}, []string{"works@example.com"}
	data, err := x509.CreateCertificate(rand.Reader, &leaf, &authority, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// A certificate has many names, and only one is the publisher. A name that somebody else could have put
// there, or that looks like another one on a screen, must not pass as the publisher of the setup.
func TestThePublisherIsTheOneNameOfTheCertificate(t *testing.T) {
	const commonName, organisation, unit = 3, 10, 11
	for name, test := range map[string]struct {
		fields []pkix.AttributeTypeAndValue
		want   string
	}{
		"one name":                 {[]pkix.AttributeTypeAndValue{field("Example Works", commonName)}, "Example Works"},
		"beside other fields":      {[]pkix.AttributeTypeAndValue{field("Somebody Else", organisation), field("Another", unit), field("Example Works", commonName)}, "Example Works"},
		"letters of other scripts": {[]pkix.AttributeTypeAndValue{field("Näyte Työt 例", commonName)}, "Näyte Työt 例"},
		"only an organisation":     {[]pkix.AttributeTypeAndValue{field("Example Works", organisation)}, ""},
		"no field":                 {nil, ""},
		"two names":                {[]pkix.AttributeTypeAndValue{field("Example Works", commonName), field("Somebody Else", commonName)}, ""},
		"the same name twice":      {[]pkix.AttributeTypeAndValue{field("Example Works", commonName), field("Example Works", commonName)}, ""},
		"an empty name":            {[]pkix.AttributeTypeAndValue{field("", commonName)}, ""},
		"only spaces":              {[]pkix.AttributeTypeAndValue{field("  ", commonName)}, ""},
		"an end in the middle":     {[]pkix.AttributeTypeAndValue{field("Example Works\x00 of Somebody", commonName)}, ""},
		"a new line":               {[]pkix.AttributeTypeAndValue{field("Example Works\nInstalled.", commonName)}, ""},
		"text that is turned":      {[]pkix.AttributeTypeAndValue{field("Example \u202eskroW", commonName)}, ""},
		"a space without a width":  {[]pkix.AttributeTypeAndValue{field("Example\u200b Works", commonName)}, ""},
		"half a letter":            {[]pkix.AttributeTypeAndValue{field(asn1.RawValue{Tag: asn1.TagBMPString, Bytes: []byte{0xd8, 0, 0, 'A'}}, commonName)}, ""},
		"a number":                 {[]pkix.AttributeTypeAndValue{field(7, commonName)}, ""},
	} {
		if got := publisherOf(certificateOf(t, test.fields...)); got != test.want {
			t.Errorf("%s: %q, want %q", name, got, test.want)
		}
	}
	good := certificateOf(t, field("Example Works", commonName))
	for name, data := range map[string][]byte{"nothing": nil, "half a certificate": good[:len(good)/2], "a certificate and more": append(slices.Clone(good), 0)} {
		if got := publisherOf(data); got != "" {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// Somebody can add a signature to a program that has one already.
func TestFurtherSignaturesHaveToSayTheSame(t *testing.T) {
	works, other := Signature{State: Signed, Name: "Example Works"}, Signature{State: Signed, Name: "Somebody Else"}
	bad, unread := Signature{State: Invalid, Name: "Example Works", Cause: errors.New("no")}, Signature{State: Signed}
	many := func(n int) []Signature { return slices.Repeat([]Signature{works}, n) }
	for name, test := range map[string]struct {
		all  []Signature
		want string // the state
		name string
	}{
		"one":                       {many(1), Signed, "Example Works"},
		"two of one publisher":      {many(2), Signed, "Example Works"},
		"as many as Endstate reads": {many(9), Signed, "Example Works"},
		"more than that":            {many(10), NotChecked, ""},
		"two publishers":            {[]Signature{works, other}, NotChecked, ""},
		"another one at the end":    {[]Signature{works, works, other}, NotChecked, ""},
		"a second one that is bad":  {[]Signature{works, bad}, NotChecked, ""},
		"a second one without name": {[]Signature{works, unread}, NotChecked, ""},
		"a first one without name":  {[]Signature{unread, works}, NotChecked, ""},
		"a first one that is bad":   {[]Signature{bad, works}, Invalid, "Example Works"},
	} {
		asked := []uint32{}
		got := together(test.all[0], uint32(len(test.all)-1), func(number uint32) Signature {
			asked = append(asked, number)
			return test.all[number]
		})
		if got.State != test.want || got.Name != test.name || got.State == NotChecked && got.Cause == nil {
			t.Errorf("%s: %+v after %v, want %s %q", name, got, asked, test.want, test.name)
		}
	}
}

// The certificates in a program name the addresses that Windows asks for the lists of revoked certificates. So
// a program of a stranger must be refused before that. A list that has the certificate refuses the program. A
// list that does not answer refuses none, but the person learns that nobody looked. A new Windows knows few
// authorities, so it loads the ones of a signature once, before a good program counts as one of nobody.
func TestTheListsOfRevokedCertificatesAreAskedLast(t *testing.T) {
	works, other := Signature{State: Signed, Name: "Example Works"}, Signature{State: Signed, Name: "Somebody Else"}
	silent := Signature{State: NotChecked, Cause: errors.New("offline"), NoList: true}
	revoked, bad := Signature{State: Invalid, Cause: errors.New("revoked")}, Signature{State: Invalid, Name: "Example Works", Cause: errors.New("bad")}
	noProvider := Signature{State: NotChecked, Cause: errors.New("no provider")}
	noAuthority := Signature{State: NotChecked, Cause: fmt.Errorf("%w: no way to it.", errNoAuthority), again: true}
	expired := Signature{State: Invalid, Cause: errors.New("expired"), again: true}
	stamped := Signature{State: NotChecked, Cause: errors.New("the time stamp"), again: true}
	const nobody = "no way to it. This Windows could not find an authority that vouches for this program."
	type all = []Signature // of one program
	for name, test := range map[string]struct {
		known, listed all    // the answers without the lists, and with them
		asked         string // f for a first look, k for another one without the lists, l for one with them
		want, says    string
		first         all // the answers before Windows loaded an authority, when they are others
	}{
		"a list answers":                 {all{works}, all{works}, "f0 l0", Signed, "The lists of revoked certificates gave Windows no reason to refuse it.", nil},
		"a list has the certificate":     {all{works}, all{revoked}, "f0 l0", Invalid, "revoked", nil},
		"no list answers":                {all{works}, all{silent}, "f0 l0 k0", Signed, "did not answer", nil},
		"no answer for another cause":    {all{works}, all{noProvider}, "f0 l0", NotChecked, "no provider", nil},
		"another publisher":              {all{other}, all{works}, "f0", Signed, `"Somebody Else" signed`, nil},
		"nobody can read the publisher":  {all{{State: Signed}}, all{works}, "f0", Signed, "Not checked", nil},
		"one that Windows refuses":       {all{bad}, all{works}, "f0", Invalid, "bad", nil},
		"not signed":                     {all{{State: NotSigned}}, all{works}, "f0", NotSigned, "is not signed", nil},
		"a second one of another":        {all{works, other}, all{works, works}, "f0 f1", NotChecked, "several signatures", nil},
		"a second one that is bad":       {all{works, bad}, all{works, works}, "f0 f1", NotChecked, "several signatures", nil},
		"a list has the second one":      {all{works, works}, all{works, revoked}, "f0 f1 l0 l1", NotChecked, "several signatures", nil},
		"no list for the second one":     {all{works, works}, all{works, silent}, "f0 f1 l0 l1 k1", Signed, "did not answer", nil},
		"no list for one, a list has it": {all{works, works}, all{silent, revoked}, "f0 f1 l0 k0 l1", NotChecked, "several signatures", nil},
		"an authority not loaded yet":    {all{works}, all{works}, "f0 k0 l0", Signed, "no reason to refuse it", all{noAuthority}},
		"one that nobody knows":          {all{noAuthority}, all{works}, "f0 k0", NotChecked, nobody, nil},
		"another publisher after that":   {all{other}, all{works}, "f0 k0", Signed, `"Somebody Else" signed`, all{noAuthority}},
		"the one of the second one":      {all{works, works}, all{works, works}, "f0 f1 k1 l0 l1", Signed, "no reason to refuse it", all{works, noAuthority}},
		"the one of a time stamp":        {all{works}, all{works}, "f0 k0 l0", Signed, "no reason to refuse it", all{expired}},
		"one that expired":               {all{expired}, all{works}, "f0 k0", Invalid, "expired", nil},
		"one with a time stamp":          {all{stamped}, all{works}, "f0 k0", NotChecked, "the time stamp", nil},
	} {
		var asked []string
		got := checked("Example Works", func(number uint32, how look) (Signature, uint32) {
			answers, sign := test.known, "k"
			switch {
			case how == listed:
				answers, sign = test.listed, "l"
			case how == loading && test.first != nil:
				answers, sign = test.first, "f"
			case how == loading:
				sign = "f"
			}
			asked = append(asked, fmt.Sprint(sign, number))
			return answers[number], uint32(len(answers) - 1)
		})
		text, err := got.fits("Tool.exe", "Example Works")
		if err != nil {
			text = err.Error()
		}
		if strings.Join(asked, " ") != test.asked || got.State != test.want || !strings.Contains(text, test.says) || strings.Contains(text, "vouches") != (test.says == nobody) {
			t.Errorf("%s: %+v after %v: %s", name, got, asked, text)
		}
	}
	// The setup of a stranger can say "not signed", and then no publisher is the right one.
	got := checked("", func(_ uint32, how look) (Signature, uint32) {
		if how == listed {
			t.Error("a list is asked for a program without a publisher in the setup")
		}
		return Signature{State: Signed}, 0
	})
	if _, err := got.fits("Tool.exe", ""); reasonOf(err) != ReasonNotChecked {
		t.Errorf("a signature without a name: %+v, %v", got, err)
	}
}
