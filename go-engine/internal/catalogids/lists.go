// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package catalogids

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	_ "embed"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/releaseinputs"
)

// Reader reads the public lists. The addresses are fields so that a test can serve its own small lists.
type Reader struct {
	Client *http.Client

	WingetArchive  string // the repository of the Winget list as .tar.gz
	FlathubApps    string // the AppStream list as .xml.gz
	FlathubMessage string // the reasons for the end of an app, by ID
	FlathubRebase  string // the earlier IDs of an app, by its ID of now
	BrewCasks      string
	BrewFormulae   string
	GitHub         string
	ChocoPackage   string // with the ID behind it, the newest package

	// Nix evaluates the expression with the attributes and gives the JSON of the result.
	Nix func(ctx context.Context, expression string, attributes []string) ([]byte, error)
}

// Public reads the real lists.
func Public() *Reader {
	return &Reader{
		Client:         &http.Client{Timeout: 30 * time.Minute},
		WingetArchive:  "https://codeload.github.com/microsoft/winget-pkgs/tar.gz/refs/heads/master",
		FlathubApps:    "https://dl.flathub.org/repo/appstream/x86_64/appstream.xml.gz",
		FlathubMessage: "https://flathub.org/api/v2/eol/message",
		FlathubRebase:  "https://flathub.org/api/v2/eol/rebase",
		BrewCasks:      "https://formulae.brew.sh/api/cask.json",
		BrewFormulae:   "https://formulae.brew.sh/api/formula.json",
		ChocoPackage:   "https://community.chocolatey.org/api/v2/package/",
		GitHub:         "https://github.com/",
		Nix:            evaluateAtPin,
	}
}

// Read asks the list of each entry. A list that fails has its error in the answer, and the others go on.
func (r *Reader) Read(ctx context.Context, entries []Entry) map[string]Answer {
	ids := map[string][]string{}
	for _, entry := range entries {
		ids[entry.List] = append(ids[entry.List], entry.ID)
	}
	read := map[string]func(context.Context, []string) Answer{
		Winget:     whole(r.winget),
		Flathub:    whole(r.flathub),
		Nixpkgs:    whole(r.nixpkgs),
		Homebrew:   whole(r.homebrew),
		Chocolatey: r.chocolatey,
	}
	answers := map[string]Answer{}
	var lock sync.Mutex
	var wait sync.WaitGroup
	for list, wanted := range ids {
		wait.Go(func() {
			answer := read[list](ctx, wanted)
			lock.Lock()
			defer lock.Unlock()
			answers[list] = answer
		})
	}
	wait.Wait()
	return answers
}

// whole is for a list that is read as one: it has an answer for every ID, or for none.
func whole(read func(context.Context, []string) (map[string]*Found, error)) func(context.Context, []string) Answer {
	return func(ctx context.Context, ids []string) Answer {
		found, err := read(ctx, ids)
		if err != nil {
			return Answer{Err: fmt.Errorf("the list could not be read: %w", err)}
		}
		return Answer{Found: found}
	}
}

func (r *Reader) request(ctx context.Context, method, address string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, address, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "endstate-catalog-ids")
	return r.Client.Do(request)
}

func (r *Reader) get(ctx context.Context, address string) (io.ReadCloser, error) {
	response, err := r.request(ctx, http.MethodGet, address)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, fmt.Errorf("%s answered %s", address, response.Status)
	}
	return response.Body, nil
}

// errTooFew is for a list that is far shorter than the real one, such as an answer that was cut off.
// Without it, every ID after the cut would be "gone".
var errTooFew = errors.New("the list is shorter than it can be")

// winget reads the repository of the list, because it has the spelling and the text of each package.
func (r *Reader) winget(ctx context.Context, ids []string) (map[string]*Found, error) {
	body, err := r.get(ctx, r.WingetArchive)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	unpacked, err := gzip.NewReader(body)
	if err != nil {
		return nil, err
	}
	type best struct {
		id, version string
		texts       map[string]string // by the end of the file name: "", ".installer", ".locale.en-US"
	}
	wanted := map[string]bool{}
	for _, id := range ids {
		wanted[strings.ToLower(id)] = true
	}
	packages := map[string]*best{} // by the ID as the list writes it
	files := tar.NewReader(unpacked)
	for {
		file, err := files.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		// REPOSITORY/manifests/e/Example/App/1.0/Example.App.installer.yaml
		parts := strings.Split(file.Name, "/")
		if len(parts) < 7 || parts[1] != "manifests" || !strings.HasSuffix(file.Name, ".yaml") {
			continue
		}
		id := strings.Join(parts[3:len(parts)-2], ".")
		kind, ours := strings.CutPrefix(strings.TrimSuffix(parts[len(parts)-1], ".yaml"), id)
		if !ours || !wanted[strings.ToLower(id)] {
			continue
		}
		version := parts[len(parts)-2]
		current := packages[id]
		if current == nil || compareVersions(version, current.version) > 0 {
			current = &best{id: id, version: version, texts: map[string]string{}}
			packages[id] = current
		}
		if current.version != version {
			continue
		}
		text, err := io.ReadAll(io.LimitReader(files, 1<<20))
		if err != nil {
			return nil, err
		}
		current.texts[kind] = string(text)
	}
	if len(packages) < len(ids)/2 {
		return nil, errTooFew
	}
	found := map[string]*Found{}
	for _, id := range ids {
		match := packages[id]
		if match == nil {
			for spelled, other := range packages {
				if strings.EqualFold(spelled, id) {
					match = other
				}
			}
		}
		if match == nil {
			continue
		}
		about := match.texts[""]
		if name := yamlValue(about, "DefaultLocale"); name != "" && match.texts[".locale."+name] != "" {
			about = match.texts[".locale."+name]
		}
		entry := &Found{ID: match.id, Version: match.version, Maker: yamlValue(about, "Publisher")}
		entry.Names = present(yamlValue(about, "PackageName"), yamlValue(match.texts[".locale.en-US"], "PackageName"), yamlValue(about, "Moniker"))
		entry.Pages = present(yamlValue(about, "PackageUrl"), yamlValue(about, "PublisherUrl"))
		found[id] = entry
	}
	return found, nil
}

// yamlValue reads one key at the start of a line. The files of Winget have the values that this package
// needs in that form only.
func yamlValue(text, key string) string {
	for line := range strings.Lines(text) {
		if value, found := strings.CutPrefix(line, key+":"); found {
			value = strings.TrimSpace(value)
			if len(value) > 1 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
				value = value[1 : len(value)-1]
			}
			return value
		}
	}
	return ""
}

func present(values ...string) []string {
	var kept []string
	for _, value := range values {
		if value != "" && !slices.Contains(kept, value) {
			kept = append(kept, value)
		}
	}
	return kept
}

func (r *Reader) flathub(ctx context.Context, ids []string) (map[string]*Found, error) {
	var messages map[string]string
	var rebased map[string][]string
	for address, into := range map[string]any{r.FlathubMessage: &messages, r.FlathubRebase: &rebased} {
		if err := r.json(ctx, address, into); err != nil {
			return nil, err
		}
	}
	body, err := r.get(ctx, r.FlathubApps)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	unpacked, err := gzip.NewReader(body)
	if err != nil {
		return nil, err
	}
	type text struct {
		Lang  string `xml:"http://www.w3.org/XML/1998/namespace lang,attr"`
		Value string `xml:",chardata"`
	}
	type component struct {
		ID        string `xml:"id"`
		Bundle    string `xml:"bundle"`
		Names     []text `xml:"name"`
		Developer []text `xml:"developer>name"`
		Earlier   []text `xml:"developer_name"`
		URLs      []struct {
			Type  string `xml:"type,attr"`
			Value string `xml:",chardata"`
		} `xml:"url"`
		Releases []struct {
			Version string `xml:"version,attr"`
		} `xml:"releases>release"`
	}
	plain := func(texts []text) string {
		for _, one := range texts {
			if one.Lang == "" {
				return strings.TrimSpace(one.Value)
			}
		}
		return ""
	}
	all := map[string]*Found{}
	decoder := xml.NewDecoder(unpacked)
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		start, isStart := token.(xml.StartElement)
		if !isStart || start.Name.Local != "component" {
			continue
		}
		var one component
		if err := decoder.DecodeElement(&one, &start); err != nil {
			return nil, err
		}
		// "app/org.example.App/x86_64/stable". Its ID is the one that Flatpak installs.
		bundle := strings.Split(one.Bundle, "/")
		if len(bundle) < 2 || bundle[0] != "app" {
			continue
		}
		entry := &Found{ID: bundle[1], Names: present(plain(one.Names)), Maker: plain(one.Developer)}
		if entry.Maker == "" {
			entry.Maker = plain(one.Earlier)
		}
		for _, address := range one.URLs {
			if address.Type == "homepage" || address.Type == "vcs-browser" || address.Type == "bugtracker" {
				entry.Pages = append(entry.Pages, strings.TrimSpace(address.Value))
			}
		}
		for _, release := range one.Releases {
			if compareVersions(release.Version, entry.Version) > 0 {
				entry.Version = release.Version
			}
		}
		all[strings.ToLower(entry.ID)] = entry
	}
	if len(all) < len(ids)/2 {
		return nil, errTooFew
	}
	newID := map[string]string{}
	for now, earlier := range rebased {
		for _, id := range earlier {
			newID[id] = now
		}
	}
	found := map[string]*Found{}
	for _, id := range ids {
		entry := all[strings.ToLower(id)]
		ended := messages[id]
		if now := newID[id]; now != "" {
			ended = "the list has it as " + now + " now"
		}
		if entry == nil && ended == "" {
			continue
		}
		if entry == nil {
			entry = &Found{ID: id}
		}
		copied := *entry
		copied.Ended = ended
		found[id] = &copied
	}
	return found, nil
}

func (r *Reader) json(ctx context.Context, address string, into any) error {
	body, err := r.get(ctx, address)
	if err != nil {
		return err
	}
	defer body.Close()
	if err := json.NewDecoder(body).Decode(into); err != nil {
		return fmt.Errorf("%s: %w", address, err)
	}
	return nil
}

type brewItem struct {
	Token     string          `json:"token"`
	Name      json.RawMessage `json:"name"` // a list for a cask, one text for a formula
	OldTokens []string        `json:"old_tokens"`
	OldNames  []string        `json:"oldnames"`
	Aliases   []string        `json:"aliases"`
	Homepage  string          `json:"homepage"`
	URL       string          `json:"url"`
	Version   string          `json:"version"`
	Versions  struct {
		Stable string `json:"stable"`
	} `json:"versions"`
	URLs struct {
		Stable struct {
			URL string `json:"url"`
		} `json:"stable"`
	} `json:"urls"`
	Deprecated        bool   `json:"deprecated"`
	DeprecationReason string `json:"deprecation_reason"`
	Disabled          bool   `json:"disabled"`
	DisableReason     string `json:"disable_reason"`
}

// homebrew reads the IDs in the form of the engine: "cask:example" for a cask, "example" for a formula.
func (r *Reader) homebrew(ctx context.Context, ids []string) (map[string]*Found, error) {
	found := map[string]*Found{}
	earlier := map[string]*Found{}
	count := 0
	read := func(address, prefix string) error {
		body, err := r.get(ctx, address)
		if err != nil {
			return err
		}
		defer body.Close()
		decoder := json.NewDecoder(body)
		if _, err := decoder.Token(); err != nil {
			return err
		}
		for decoder.More() {
			var item brewItem
			if err := decoder.Decode(&item); err != nil {
				return err
			}
			count++
			entry := &Found{ID: prefix + item.Token, Version: item.Version, Pages: present(item.Homepage, item.URL, item.URLs.Stable.URL)}
			if item.Token == "" {
				var name string
				if err := json.Unmarshal(item.Name, &name); err != nil {
					return err
				}
				entry.ID, entry.Names, entry.Version = prefix+name, append([]string{name}, item.Aliases...), item.Versions.Stable
			} else if err := json.Unmarshal(item.Name, &entry.Names); err != nil {
				return err
			}
			if item.Deprecated {
				entry.Ended = strings.TrimSuffix("deprecated: "+item.DeprecationReason, ": ")
			}
			if item.Disabled {
				entry.Ended = strings.TrimSuffix("disabled, nobody can install it: "+item.DisableReason, ": ")
			}
			if slices.Contains(ids, entry.ID) {
				found[entry.ID] = entry
			}
			for _, name := range slices.Concat(item.OldTokens, item.OldNames, item.Aliases) {
				if slices.Contains(ids, prefix+name) {
					renamed := *entry
					renamed.Ended = strings.TrimSuffix("the list has it as "+entry.ID+" now, "+entry.Ended, ", ")
					earlier[prefix+name] = &renamed
				}
			}
		}
		_, err = decoder.Token() // the end of the list, which a cut answer does not have
		return err
	}
	if err := read(r.BrewCasks, "cask:"); err != nil {
		return nil, err
	}
	if err := read(r.BrewFormulae, ""); err != nil {
		return nil, err
	}
	if count < len(ids)/2 {
		return nil, errTooFew
	}
	for id, entry := range earlier {
		if found[id] == nil {
			entry.ID = id
			found[id] = entry
		}
	}
	return found, nil
}

//go:embed attributes.nix
var attributesExpression string

func (r *Reader) nixpkgs(ctx context.Context, attributes []string) (map[string]*Found, error) {
	output, err := r.Nix(ctx, attributesExpression, attributes)
	if err != nil {
		return nil, err
	}
	var result map[string]struct {
		Exists   bool
		Alias    bool
		Broken   bool
		Unsafe   bool
		Name     string
		Program  string
		Version  string
		Homepage []string
	}
	if err := json.Unmarshal(output, &result); err != nil {
		return nil, err
	}
	found := map[string]*Found{}
	for _, attribute := range attributes {
		one, answered := result[attribute]
		if !answered {
			//lint:ignore ST1005 the sentence begins with a name
			return nil, fmt.Errorf("Nix gave no answer for %s", attribute)
		}
		if !one.Exists {
			continue
		}
		entry := &Found{ID: attribute, Version: one.Version, Pages: present(one.Homepage...)}
		entry.Names = present(one.Name, attribute[strings.LastIndex(attribute, ".")+1:])
		entry.Programs = present(one.Program, one.Name)
		switch {
		case one.Alias:
			entry.Ended = "an earlier name of the package " + one.Name
		case one.Unsafe:
			entry.Ended = "nixpkgs names it insecure, so it does not install"
		case one.Broken:
			entry.Ended = "nixpkgs names it broken, so it does not install"
		}
		found[attribute] = entry
	}
	return found, nil
}

func evaluateAtPin(ctx context.Context, expression string, attributes []string) ([]byte, error) {
	inputs, err := releaseinputs.Load()
	if err != nil {
		return nil, err
	}
	wanted, err := json.Marshal(attributes)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	// The data goes in as text arguments and never into the expression.
	command := exec.CommandContext(ctx, "nix", "--extra-experimental-features", "nix-command flakes", "eval", "--json",
		"--expr", expression, "--argstr", "flakeRef", inputs.Nixpkgs.FlakeRef, "--argstr", "attributesJSON", string(wanted), "result")
	var output, problems bytes.Buffer
	command.Stdout, command.Stderr = &output, &problems
	if err := command.Run(); err != nil {
		lines := strings.Split(strings.TrimSpace(problems.String()), "\n")
		return nil, fmt.Errorf("nix: %w: %s", err, strings.TrimSpace(lines[len(lines)-1]))
	}
	return output.Bytes(), nil
}

func (r *Reader) chocolatey(ctx context.Context, ids []string) Answer {
	answer := Answer{Found: map[string]*Found{}, Errs: map[string]error{}}
	for _, id := range ids {
		entry, err := r.chocoPackage(ctx, id)
		if err != nil {
			answer.Errs[id] = fmt.Errorf("the package could not be read: %w", err)
		} else if entry != nil {
			answer.Found[id] = entry
		}
	}
	return answer
}

var addressInScript = regexp.MustCompile(`https?://[^\s'"<>)]+`)

// chocoPackage reads the newest package, because only it has the addresses that it loads from.
func (r *Reader) chocoPackage(ctx context.Context, id string) (*Found, error) {
	files, done, err := r.openZip(ctx, r.ChocoPackage+id)
	if errors.Is(err, errNothingThere) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer done()
	var about struct {
		Metadata struct {
			ID         string `xml:"id"`
			Version    string `xml:"version"`
			Title      string `xml:"title"`
			Authors    string `xml:"authors"`
			ProjectURL string `xml:"projectUrl"`
			SourceURL  string `xml:"projectSourceUrl"`
		} `xml:"metadata"`
	}
	entry := &Found{ByThird: true}
	for _, file := range files.File {
		name := strings.ToLower(file.Name)
		isAbout := path.Ext(name) == ".nuspec" && !strings.Contains(name, "/")
		if !isAbout && path.Base(name) != "chocolateyinstall.ps1" {
			continue
		}
		text, err := readZipFile(file)
		if err != nil {
			return nil, err
		}
		if isAbout {
			if err := xml.Unmarshal(text, &about); err != nil {
				return nil, err
			}
			entry.Packed = file.Modified
			continue
		}
		for line := range strings.Lines(string(text)) {
			if !strings.HasPrefix(strings.TrimSpace(line), "#") {
				entry.Installers = append(entry.Installers, addressInScript.FindAllString(line, -1)...)
			}
		}
	}
	m := about.Metadata
	if m.ID == "" {
		return nil, errors.New("it has no .nuspec file")
	}
	entry.ID, entry.Version, entry.Maker = m.ID, m.Version, m.Authors
	entry.Names = present(m.Title, m.ID)
	entry.Pages = present(m.ProjectURL, m.SourceURL)
	entry.Newest = r.newestRelease(ctx, entry.Pages)
	entry.Installers = slices.Compact(slices.Sorted(slices.Values(entry.Installers)))
	for _, address := range entry.Installers {
		if r.isDead(ctx, address) {
			entry.DeadLinks = append(entry.DeadLinks, address)
		}
	}
	return entry, nil
}

// newestRelease reads the version that a program on GitHub gives as its newest, and "" when it has none.
func (r *Reader) newestRelease(ctx context.Context, pages []string) string {
	for _, page := range pages {
		_, source, onGitHub := strings.Cut(page, "://github.com/")
		parts := strings.Split(strings.TrimSuffix(source, ".git"), "/")
		if !onGitHub || len(parts) < 2 {
			continue
		}
		response, err := r.request(ctx, http.MethodGet, r.GitHub+parts[0]+"/"+parts[1]+"/releases/latest")
		if err != nil {
			continue
		}
		response.Body.Close()
		if _, tag, found := strings.Cut(response.Request.URL.Path, "/releases/tag/"); found && response.StatusCode == http.StatusOK {
			return tag
		}
	}
	return ""
}

// isDead reports whether a server says that an address has nothing. Any other answer proves nothing.
func (r *Reader) isDead(ctx context.Context, address string) bool {
	if strings.ContainsAny(address, "$`{") || site(address) == "" { // the script makes the address when it runs
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	response, err := r.request(ctx, http.MethodGet, address)
	if err != nil {
		return false
	}
	response.Body.Close()
	return response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusGone
}

// NotRead says, for each list that could not be read, why.
func NotRead(answers map[string]Answer) map[string]string {
	failed := map[string]string{}
	for list, answer := range answers {
		if answer.Err != nil {
			failed[list] = answer.Err.Error()
		}
	}
	return failed
}
