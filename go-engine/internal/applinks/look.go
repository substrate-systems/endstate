// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package applinks

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// Found is what Endstate finds in a file that nobody installed.
type Found struct {
	Host     string   `json:"host"`
	SHA256   string   `json:"sha256"`
	Programs []string `json:"programs"`          // in the archive, as paths with slashes
	Program  string   `json:"program,omitempty"` // whose signature Windows checked
	// Signature is Signed, NotSigned, Invalid or NotChecked. Only the first two have a signer.
	Signature string  `json:"signature,omitempty"`
	Signer    *string `json:"signer,omitempty"` // empty means not signed
	Message   string  `json:"message"`
}

// Examine looks into the file that came from an address. For the signature of program it makes one file in a folder that
// makeFolder gives, and deletes both. It starts nothing and writes no record.
func (n Installer) Examine(file *os.File, address, program string, makeFolder func() (string, error)) (*Found, error) {
	content, err := readEntries(file, length(filepath.Join(n.root, newWorkingName("new"))), n.entries)
	if err != nil {
		return nil, err
	}
	if content.size > n.bytes {
		return nil, refused("its files have more than %d GiB together", n.bytes>>30)
	}
	found := &Found{Host: hostOf(manifest.Download{URL: address}), Programs: []string{}}
	for _, name := range content.names {
		if strings.EqualFold(filepath.Ext(name), ".exe") && !manifest.HasHidden(name) {
			found.Programs = append(found.Programs, name)
		}
	}
	slices.Sort(found.Programs)
	switch {
	case len(found.Programs) == 0:
		found.Message = "The file has no program that Endstate can use."
		if program == "" {
			return found, nil
		}
		return nil, refused("the program %.200q is not in it", program)
	case program == "":
		found.Message = "Choose the program that starts the app. Then look again with --program, for the publisher."
		return found, nil
	case !slices.Contains(found.Programs, program):
		return nil, refused("the program %.200q is not in it", program)
	}
	folder, err := makeFolder()
	if err != nil {
		return nil, failure(ReasonFailed, "A folder for the look at the program cannot be made: %v.", err)
	}
	signature, err := n.signatureIn(folder, address, content, program)
	// A virus scanner can hold the file for a moment.
	if left := safepath.Insist(func() error { return os.RemoveAll(folder) }); left != nil && err == nil {
		err = failure(ReasonFailed, "The folder of this look cannot be deleted: %v. The next command that unpacks a save or looks at a file deletes it.", left)
	}
	if err != nil {
		return nil, err
	}
	found.Program, found.Signature, found.Signer, found.Message = program, signature.State, signature.signer(), signature.found(program)
	if found.Signer == nil && signature.State == Signed { // nobody can read whose signature it is
		found.Signature = NotChecked
	}
	return found, nil
}

// signatureIn writes the program of an archive into folder, with the mark of a file from the internet, and asks
// Windows about it. No publisher is expected yet, so no address in a certificate is asked.
func (n Installer) signatureIn(folder, address string, content *archive, program string) (Signature, error) {
	n.root = folder // where the free space counts
	entry, path := content.files[slices.Index(content.names, program)], filepath.Join(folder, "program.exe")
	if err := n.room(entry.UncompressedSize64); err != nil {
		return Signature{}, err
	}
	left, looked := n.bytes, uint64(0)
	w, err := n.unpack(path, program, address, entry, &left, &looked)
	if err != nil {
		return Signature{}, err
	}
	checkpoint.Reached("link look", path)
	file, err := w.open(path)
	if err != nil {
		return Signature{}, err
	}
	defer file.Close()
	return n.signatureOf(file, ""), nil
}

// signer is the one that a setup has to name for this program, or nothing when no setup can name one.
func (s Signature) signer() *string {
	if s.State == NotSigned || s.State == Signed && s.Name != "" {
		return &s.Name
	}
	return nil
}

// found says what Windows found, without anything to compare it with.
func (s Signature) found(program string) string {
	switch {
	case s.State == NotSigned:
		return fmt.Sprintf("Windows checked the signature of %q alone: it is not signed.", program)
	case s.State == Signed && s.Name != "":
		return fmt.Sprintf("Windows checked the signature of %q alone: %q signed it. The lists of revoked certificates were not asked yet.", program, s.Name)
	}
	if s.State == Signed {
		return fmt.Sprintf("Not checked: %q has a signature that Windows accepts, and Endstate cannot read whose it is. So it cannot install this app.", program)
	}
	_, err := s.fits(program, "")
	return fmt.Sprintf("%v Endstate cannot install this app from the file.", err)
}
