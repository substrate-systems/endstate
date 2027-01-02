// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package manifest

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/Artexis10/endstate/go-engine/internal/addresses"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// Download is an app as one file at an address, which only Windows installs and only with an approval
// of its own. A setup can come from anybody, so a bad one never makes the setup unreadable: Problem
// then says why the person installs the app by hand.
type Download struct {
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
	Kind    string `json:"kind"`
	Version string `json:"version"`
	Program string `json:"program"` // in the archive, with slashes
	Signer  string `json:"signer"`  // empty means not signed

	// Problem is a sentence that says why this engine cannot use the link. The loader sets it, with
	// SameAs and Clash.
	Problem string `json:"-"`
	// SameAs is the id of the row before this one that is the same app.
	SameAs string `json:"-"`
	// Clash names the rows of the setup that contradict each other, this one among them.
	Clash string `json:"-"`

	// asWritten is the download in the file while this engine cannot read all of it. A save that is written
	// again keeps it. Without the part that this engine does not know, the next reader would take the link for
	// a good one.
	asWritten string
}

// The states of an app with a download. Only LinkCanInstall is open to an approval.
const (
	LinkCanInstall   = "can_install"
	LinkPresent      = "present"
	LinkChanged      = "changed"
	LinkUnclear      = "unclear"
	LinkFolderExists = "folder_exists"
	LinkSameAs       = "same_as"
	LinkConflict     = "conflict"
	LinkOtherSystem  = "other_system"
	LinkNotSupported = "not_supported"
)

// LinkRow is what the row of an app with a download says about it. An address, a program and a
// publisher that break a rule are not in it, because a person would take them as checked.
type LinkRow struct {
	State   string  `json:"state"`
	URL     string  `json:"url,omitempty"`
	Host    string  `json:"host,omitempty"`
	Page    string  `json:"page,omitempty"` // that the setup names
	Program string  `json:"program,omitempty"`
	Version string  `json:"version,omitempty"`
	Signer  *string `json:"signer,omitempty"` // empty means that the setup calls it not signed
	SHA256  string  `json:"sha256,omitempty"`
	Folder  string  `json:"folder,omitempty"`
	Number  int     `json:"number,omitempty"` // of the installation that the row is about, in the list of links
	SameAs  string  `json:"sameAs,omitempty"`
	// Message is the state as a sentence. The row has it as its own message.
	Message string `json:"-"`
}

// MarshalJSON gives a download that this engine cannot read as the file has it.
func (d Download) MarshalJSON() ([]byte, error) {
	if d.asWritten != "" {
		return []byte(d.asWritten), nil
	}
	type fields Download
	return json.Marshal(fields(d))
}

// Texts are the texts of a download that a save takes along or a message shows, for a search in them.
func (d *Download) Texts() []string {
	texts := []string{d.URL, d.SHA256, d.Kind, d.Version, d.Program, d.Signer, d.asWritten, d.Problem, d.SameAs, d.Clash}
	// The file can spell each letter as a number, so a search needs what it says too. This takes each name and
	// each value, and also the first one of a field that is there twice.
	for decoder := json.NewDecoder(strings.NewReader(d.asWritten)); ; {
		part, err := decoder.Token()
		if err != nil {
			return texts
		}
		if text, ok := part.(string); ok {
			texts = append(texts, text)
		}
	}
}

// UnmarshalJSON never fails. It leaves what it cannot use to Problem.
func (d *Download) UnmarshalJSON(data []byte) error {
	*d = Download{}
	defer func() {
		if d.Problem != "" {
			d.asWritten = string(data)
		}
	}()
	fields := map[string]json.RawMessage{}
	if json.Unmarshal(data, &fields) != nil {
		d.Problem = "The download is no list of fields."
		return nil
	}
	known := map[string]*string{
		"url": &d.URL, "sha256": &d.SHA256, "kind": &d.Kind, "version": &d.Version, "program": &d.Program, "signer": &d.Signer,
	}
	problem := func(format, name string) {
		if d.Problem == "" {
			d.Problem = fmt.Sprintf(format, name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		text, ok := known[name]
		if !ok {
			problem("This version of Endstate does not know the field %q of the download.", name)
		} else if value := any(nil); json.Unmarshal(fields[name], &value) != nil || !isText(value, text) {
			problem("The field %q of the download is no text.", name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(known)) {
		if _, ok := fields[name]; !ok {
			problem("The download has no field %q.", name)
		}
	}
	return nil
}

func isText(value any, text *string) (ok bool) {
	*text, ok = value.(string)
	return ok
}

// ByHand reports an app that no package manager installs where it has no package: a person does, or
// Endstate does from a link.
func (a App) ByHand() bool { return a.Manual != nil || a.Download != nil }

// VerifyPath is where an app without a package manager is. One with a download can have none.
func (a App) VerifyPath() string {
	if a.Manual == nil {
		return ""
	}
	return a.Manual.VerifyPath
}

// Page is the page that the setup names for an app, or empty when it names none that everybody can reach.
func (a App) Page() string {
	if a.Manual == nil {
		return ""
	}
	if _, err := PublicAddress(a.Manual.Launch, true); err != nil {
		return ""
	}
	return withSmallServer(a.Manual.Launch)
}

// Address gives the parts of the address, or an error when no app can come from there.
func (d *Download) Address() (*url.URL, error) { return PublicAddress(d.URL, false) }

// CheckLink looks at an app that a person names without a setup, as the loader looks at the ones of a setup. It
// gives the address its one spelling, and says why no app can come from there, or nothing.
func CheckLink(app App) string {
	settleDownloads([]App{app})
	return app.Download.Problem
}

// problemOf says why this engine cannot use the link of app, or nothing.
func problemOf(app App) string {
	d := app.Download
	program, badProgram := safepath.NormalizePortable(d.Program)
	_, badAddress := d.Address()
	sum, badSum := hex.DecodeString(d.SHA256)
	switch {
	case app.namesPackage():
		return "The setup names a link and a package or package manager for this app. A link has to stand alone, so neither is used."
	case d.Problem != "":
		return d.Problem
	case app.ID == "":
		return "The app has no id."
	case d.Kind != "zip":
		return fmt.Sprintf("This version of Endstate does not know the kind %q.", d.Kind)
	case badAddress != nil:
		return "The address of the download " + badAddress.Error() + "."
	case badSum != nil || len(sum) != 32:
		return "The checksum of the download is not one of 64 hexadecimal digits."
	case strings.TrimSpace(d.Version) == "" || HasHidden(d.Version):
		return "The download has no version that can be shown."
	case HasHidden(d.Signer):
		return "The publisher has a character that cannot be shown."
	case badProgram != nil || program != d.Program || HasHidden(program) || !strings.EqualFold(program[max(0, len(program)-4):], ".exe"):
		return "The program is not the path of one .exe in the archive."
	case app.Page() == "":
		return "The setup names no page for this app on a public https address."
	}
	return ""
}

// HasHidden finds a character that a screen does not show, such as one that turns the text around.
func HasHidden(text string) bool {
	return strings.ContainsFunc(text, func(r rune) bool { return !unicode.IsPrint(r) })
}

func (a App) namesPackage() bool {
	return a.Driver != "" || a.Source != "" || len(a.Equivalents) != 0 || slices.ContainsFunc(slices.Collect(maps.Values(a.Refs)), func(ref string) bool {
		return strings.TrimSpace(ref) != ""
	})
}

// PublicAddress reads an address that everybody can reach without a login. Its error goes after the
// name of the address. It looks at the text alone, and asks nobody where a name leads. The server that it
// gives is shown to the person and then asked, so both have the same small letters.
func PublicAddress(text string, query bool) (*url.URL, error) {
	if strings.ContainsFunc(text, func(r rune) bool { return r <= ' ' || r > '~' || r == '\\' }) {
		return nil, errors.New("has a character that no address can have")
	}
	address, err := url.Parse(text)
	switch {
	case err != nil || address.Scheme != "https" || address.Hostname() == "":
		return nil, errors.New("does not start with https:// and a server")
	case address.User != nil:
		return nil, errors.New("has a login")
	case !query && strings.ContainsAny(text, "?#"):
		return nil, errors.New("has a part after ? or #")
	// The parser decodes the letters of other alphabets, and they can look like the ones of another server.
	case strings.Trim(strings.ToLower(address.Hostname()), "abcdefghijklmnopqrstuvwxyz0123456789-._:") != "":
		return nil, errors.New("has a character that the name of a server cannot have")
	}
	address.Host = strings.ToLower(address.Host)
	host := hostOf(address)
	if number, err := netip.ParseAddr(host); err == nil {
		if !addresses.IsPublic(number) {
			return nil, errors.New("is not one of the public internet")
		}
		return address, nil
	}
	// A browser reads 127.1 as a number, and no public name ends with a part that starts with a digit.
	dot := strings.LastIndexByte(host, '.')
	last := host[dot+1:]
	if dot < 0 || last == "" || last[0] >= '0' && last[0] <= '9' || slices.Contains([]string{"local", "localhost", "internal"}, last) || strings.HasSuffix(host, ".home.arpa") {
		return nil, errors.New("is not one of the public internet")
	}
	return address, nil
}

func hostOf(address *url.URL) string {
	return strings.TrimSuffix(strings.ToLower(address.Hostname()), ".")
}

// withSmallServer gives a good address with the server in small letters, because a capital I looks like a
// small l.
func withSmallServer(address string) string {
	server := len("https://") + strings.IndexAny(address[len("https://"):]+"/", "/?#")
	return strings.ToLower(address[:server]) + address[server:]
}

// AddressKey is the address in one spelling, for a comparison.
func (d *Download) AddressKey() string {
	address, err := url.Parse(d.URL)
	if err != nil || address.Host == "" {
		return d.URL
	}
	port := address.Port()
	if port == "443" {
		port = ""
	}
	return hostOf(address) + ":" + port + address.Path + "?" + address.RawQuery
}

// settleDownloads says of each row with a link whether this engine can use it, and which other rows
// of the setup are the same app or contradict it. It needs all rows, before anything leaves one out.
func settleDownloads(apps []App) {
	if !slices.ContainsFunc(apps, func(app App) bool { return app.Download != nil }) {
		return
	}
	// Rows that share an id, an address or a checksum come into one group, by its first row.
	first := make([]int, len(apps))
	groupOf := func(i int) int {
		for first[i] != i {
			first[i] = first[first[i]]
			i = first[i]
		}
		return i
	}
	seen := map[string]int{}
	share := func(i int, what, value string) {
		if value == "" {
			return
		}
		other, ok := seen[what+value]
		if !ok {
			seen[what+value] = i
			return
		}
		a, b := groupOf(i), groupOf(other)
		first[max(a, b)] = min(a, b)
	}
	for i, app := range apps {
		first[i] = i
		share(i, "id ", strings.ToLower(app.ID))
		if d := app.Download; d != nil {
			if d.Problem = problemOf(app); d.Problem == "" {
				d.URL = withSmallServer(d.URL)
			}
			share(i, "address ", d.AddressKey())
			share(i, "checksum ", strings.ToLower(d.SHA256))
		}
	}
	groups := map[int][]int{}
	for i := range apps {
		group := groupOf(i)
		groups[group] = append(groups[group], i)
	}
	for _, rows := range groups {
		if len(rows) == 1 {
			continue
		}
		one := withoutName(apps[rows[0]])
		same := !slices.ContainsFunc(rows, func(i int) bool { return !reflect.DeepEqual(withoutName(apps[i]), one) })
		names := namesOf(apps, rows)
		for n, i := range rows {
			switch d := apps[i].Download; {
			case d == nil:
			case !same:
				d.Clash = names
			case n > 0:
				d.SameAs = apps[rows[0]].ID
			}
		}
	}
}

// withoutName is a row without what may differ between two names of one app. The path of the program
// has the name of its folder, which follows the name of the app.
func withoutName(app App) App {
	app.ID, app.DisplayName = "", ""
	if !app.namesPackage() {
		app.Refs = nil // an empty list says the same as none
	}
	if app.Manual != nil {
		manual := *app.Manual
		manual.VerifyPath = ""
		app.Manual = &manual
	}
	if app.Download != nil {
		download := *app.Download
		download.URL, download.SHA256, download.asWritten = download.AddressKey(), strings.ToLower(download.SHA256), ""
		app.Download = &download
	}
	return app
}

// namesOf lists rows for a person. Many rows can share an address, and each of them gets this text.
func namesOf(apps []App, rows []int) string {
	const most = 20
	names := make([]string, 0, most)
	short := func(text string) string {
		if runes := []rune(text); len(runes) > 60 {
			text = string(runes[:60]) + "..."
		}
		return strconv.Quote(text)
	}
	for _, i := range rows[:min(len(rows), most)] {
		name := short(apps[i].ID)
		if shown := apps[i].DisplayName; shown != "" && shown != apps[i].ID {
			name = short(shown) + " (" + name + ")"
		}
		names = append(names, name)
	}
	text := strings.Join(names, ", ")
	if more := len(rows) - most; more > 0 {
		text += fmt.Sprintf(" and %d more", more)
	}
	return text
}

// standAlone takes every other way to install from the rows with a link, so that no part of the engine
// finds a package there.
func standAlone(apps []App) {
	for i := range apps {
		if app := &apps[i]; app.Download != nil {
			app.Refs, app.Driver, app.Source, app.Version, app.Equivalents = nil, "", "", "", nil
		}
	}
}
