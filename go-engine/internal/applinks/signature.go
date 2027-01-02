// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package applinks

import (
	"crypto/x509"
	"encoding/asn1"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// The results of the look at the signature of a program.
const (
	Signed     = "signed"
	NotSigned  = "not_signed"
	Invalid    = "invalid"
	NotChecked = "not_checked" // nobody could check it, and it is never called not signed
)

// Signature is what Windows says of one file.
type Signature struct {
	State string
	Name  string // of the publisher, with Signed. Empty means that nobody can read whose signature it is
	Cause error  // why Windows refuses the signature or could not check it
	// NoList says that a list of revoked certificates did not answer, so nobody knows whether one has the
	// certificate.
	NoList bool
	// again says that the cause can be a public authority that this Windows has not loaded yet. Another look
	// after that can have another result.
	again bool
}

// errNoAuthority is the cause when nobody whom this Windows knows stands behind the certificate that signed.
var errNoAuthority = errors.New("this Windows does not know the authority behind it")

// look is how Windows checks a signature.
type look int

const (
	known   look = iota // with only what this Windows knows, and it asks nobody
	loading             // the same, and then Windows loads the public authorities that it does not know
	listed              // with the lists of revoked certificates, and it may ask the addresses in a certificate
)

// signatureOf asks Windows about a program that signer signed, as the setup says. Windows gives one answer for
// a program without a signature and for one whose signature it cannot read, so the table of certificates
// decides between them.
func (n Installer) signatureOf(file *os.File, signer string) Signature {
	s := n.signature(file, signer)
	if _, certificates := windowsProgram(file); s.State == NotSigned && certificates {
		return Signature{State: Invalid, Cause: s.Cause}
	}
	return s
}

// checked is the result for all signatures of a program. check looks at one of them, and says how many there
// are beside the first one. A program of a stranger names the addresses that Windows asks for the lists of
// revoked certificates. So they come only after a look without them, and only when Windows trusts the program
// and its publisher is the one of the setup. A list that does not answer would refuse good programs, so then
// the look without the lists decides, and the result says it. A new Windows does not know most of the public
// authorities, and that would refuse good programs too. So it loads the ones of each signature once.
func checked(signer string, check func(number uint32, how look) (s Signature, further uint32)) Signature {
	s := every(func(number uint32) (Signature, uint32) {
		s, further := check(number, loading)
		if s.again {
			s, further = check(number, known)
		}
		return s, further
	})
	if s.State != Signed || s.Name == "" || s.Name != signer {
		return s
	}
	return every(func(number uint32) (Signature, uint32) {
		s, further := check(number, listed)
		if s.NoList {
			s, further = check(number, known)
			s.NoList = true
		}
		return s, further
	})
}

// every gives the result for a program from the check of each of its signatures.
func every(check func(number uint32) (s Signature, further uint32)) Signature {
	first, further := check(0)
	return together(first, further, func(number uint32) Signature {
		other, _ := check(number)
		return other
	})
}

// maxFurther is how many signatures Endstate looks at beside the first one of a program.
const maxFurther = 8

// together gives the result for a program with several signatures. The first one decides, and every further
// one has to be valid and name the same publisher. ask gives the signature with a number.
func together(first Signature, further uint32, ask func(number uint32) Signature) Signature {
	if first.State != Signed {
		return first
	}
	same := further <= maxFurther
	for number := uint32(1); same && number <= further; number++ {
		other := ask(number)
		same = other.State == Signed && other.Name == first.Name
		first.NoList = first.NoList || other.NoList
	}
	if !same {
		return Signature{State: NotChecked, Cause: errors.New("it has several signatures that do not name one publisher")}
	}
	return first
}

// publisherOf reads the publisher in the certificate that signed: the one common name of its subject. It
// gives nothing when there is none, more than one, or one that a screen does not show as it is.
func publisherOf(certificate []byte) string {
	read, err := x509.ParseCertificate(certificate)
	if err != nil {
		return ""
	}
	publisher, names := "", 0
	for _, field := range read.Subject.Names {
		if field.Type.Equal(asn1.ObjectIdentifier{2, 5, 4, 3}) {
			publisher, _ = field.Value.(string)
			names++
		}
	}
	if names != 1 || strings.TrimSpace(publisher) == "" || manifest.HasHidden(publisher) {
		return ""
	}
	return publisher
}

// fits compares the signature of program with what the setup says. It gives a sentence for the result, which
// speaks of this one file. The names are texts of strangers, so they stand in quotation marks.
func (s Signature) fits(program, signer string) (string, error) {
	said := "that it is not signed"
	if signer != "" {
		said = fmt.Sprintf("that %q signed it", signer)
	}
	cause := strings.TrimSuffix(fmt.Sprint(s.Cause), ".") // Windows ends its texts with one
	switch {
	case s.State == Invalid:
		return "", failure(ReasonBadSignature, "Windows refuses the signature of %q: %s.", program, cause)
	case s.State == Signed && s.Name == "": // nobody can compare it
		return "", failure(ReasonNotChecked, "Not checked: %q has a signature that Windows accepts, and Endstate cannot read whose it is. The setup says %s.", program, said)
	case s.State == Signed && s.Name == signer:
		list := "The lists of revoked certificates gave Windows no reason to refuse it."
		if s.NoList {
			list = "The list of revoked certificates did not answer, so nobody knows whether the certificate is on it."
		}
		return fmt.Sprintf("Windows checked the signature of %q alone: %q signed it. %s", program, signer, list), nil
	case s.State == Signed:
		return "", failure(ReasonOtherPublisher, "%q signed %q, and the setup says %s.", s.Name, program, said)
	case s.State == NotSigned && signer == "":
		return fmt.Sprintf("Windows checked the signature of %q alone: it is not signed.", program), nil
	case s.State == NotSigned:
		return "", failure(ReasonOtherPublisher, "%q is not signed, and the setup says %s.", program, said)
	}
	if errors.Is(s.Cause, errNoAuthority) {
		cause += ". This Windows could not find an authority that vouches for this program"
	}
	return "", failure(ReasonNotChecked, "Not checked: Endstate got no clear answer about the signature of %q: %s.", program, cause)
}
