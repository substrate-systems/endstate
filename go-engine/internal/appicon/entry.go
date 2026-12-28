// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package appicon

import (
	"encoding/xml"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
)

// noApp are the names of programs that install, update or remove an app and are not the app.
// nosemgrep: ep-word-search-go -- names of program files, not free text; a wrong guess costs one icon
var noApp = regexp.MustCompile(`(?i)unins|setup|install|updat|crash`)

// startMenu are the entries of all users and of the person. One run reads them once.
var startMenu = sync.OnceValue(func() (links []shortcut) {
	for _, name := range []string{"ProgramData", "APPDATA"} {
		if folder := os.Getenv(name); folder != "" {
			links = append(links, shortcutsBelow(filepath.Join(folder, "Microsoft", "Windows", "Start Menu", "Programs"))...)
		}
	}
	return links
})

// FromEntry gives the icon of a program in the uninstall list of Windows whose entry names none that can be
// read: the one that Windows Installer keeps, else that of its start menu entry, else that of its program.
func FromEntry(entry arp.Entry) ([]byte, error) {
	for _, find := range []func() []string{
		func() []string { return installerIcons(packedCode(entry.Key)) },
		func() []string { return linkedIcons(entry, startMenu()) },
		func() []string { return programIn(entry) },
	} {
		for _, value := range find() {
			if icon, err := FromDisplayIcon(value); err == nil {
				return icon, nil
			}
		}
	}
	return nil, errKind
}

var productCode = regexp.MustCompile(`^\{([0-9A-Fa-f]{8})-([0-9A-Fa-f]{4})-([0-9A-Fa-f]{4})-([0-9A-Fa-f]{4})-([0-9A-Fa-f]{12})\}$`)

// packedCode is a product code as Windows Installer writes it in its own keys, and empty for another key.
func packedCode(key string) string {
	parts := productCode.FindStringSubmatch(key)
	if parts == nil {
		return ""
	}
	var packed strings.Builder
	backwards := func(text string) {
		for i := len(text) - 1; i >= 0; i-- {
			packed.WriteByte(text[i])
		}
	}
	for _, part := range parts[1:4] {
		backwards(part)
	}
	for last := parts[4] + parts[5]; last != ""; last = last[2:] {
		backwards(last[:2])
	}
	return strings.ToUpper(packed.String())
}

// linkedIcons are the icons of the start menu entry with the name of the program. Without one, they are
// those of the only program in its folder that the start menu names.
func linkedIcons(entry arp.Entry, links []shortcut) []string {
	names := namesOf(entry)
	for _, link := range links {
		if slices.Contains(names, arp.NameKey(link.name)) {
			return link.icons()
		}
	}
	folder := ownFolder(entry.InstallLocation)
	if folder == "" {
		return nil
	}
	var found *shortcut
	for _, link := range links {
		target := strings.ToLower(link.target)
		if !strings.HasPrefix(target, folder+`\`) || noApp.MatchString(link.name) || noApp.MatchString(target[len(folder):]) {
			continue
		}
		if found != nil && !strings.EqualFold(found.target, link.target) {
			return nil
		}
		found = &link
	}
	if found == nil {
		return nil
	}
	return found.icons()
}

func (l shortcut) icons() []string {
	return slices.DeleteFunc([]string{l.icon, l.target}, func(value string) bool { return value == "" })
}

// namesOf are the names of a program without its version, as arp.NameKey writes them.
func namesOf(entry arp.Entry) []string {
	names := []string{arp.NameKey(arp.NameWithoutVersion(entry.DisplayName, entry.DisplayVersion)), arp.NameKey(arp.ProgramName(entry.DisplayName))}
	return slices.DeleteFunc(names, func(name string) bool { return name == "" })
}

// ownFolder is the folder of one program, in lower case. It is empty for a folder that others share.
func ownFolder(location string) string {
	folder := strings.ToLower(strings.TrimRight(strings.Trim(strings.TrimSpace(location), `"`), `\`))
	if len(folder) < 4 || folder[1:3] != `:\` || strings.Contains(folder, "..") {
		return ""
	}
	for _, name := range []string{"ProgramFiles", "ProgramFiles(x86)", "ProgramData", "LOCALAPPDATA", "APPDATA", "SystemRoot"} {
		shared := strings.ToLower(os.Getenv(name))
		if shared == "" {
			continue
		}
		if strings.HasPrefix(shared+`\programs\`, folder+`\`) || name == "SystemRoot" && strings.HasPrefix(folder, shared+`\`) {
			return ""
		}
	}
	return folder
}

// programIn is the program in the folder of entry that has its name.
func programIn(entry arp.Entry) []string {
	folder := ownFolder(entry.InstallLocation)
	if folder == "" {
		return nil
	}
	var files []string
	for _, file := range namesIn(folder) {
		files = append(files, file.Name())
	}
	if file := programNamed(entry, files); file != "" {
		return []string{folder + `\` + file}
	}
	return nil
}

// programNamed is the program in files that has the whole name of entry, else the only one that has the
// first or the last words of it.
func programNamed(entry arp.Entry, files []string) (found string) {
	names, parts := namesOf(entry), map[string]bool{}
	words := strings.Fields(arp.ProgramName(entry.DisplayName))
	for i := 1; i < len(words); i++ {
		parts[arp.NameKey(strings.Join(words[:i], " "))] = true
		parts[arp.NameKey(strings.Join(words[i:], " "))] = true
	}
	several := false
	for _, file := range files {
		stem, isProgram := strings.CutSuffix(strings.ToLower(file), ".exe")
		if !isProgram || noApp.MatchString(stem) {
			continue
		}
		key := arp.NameKey(stem)
		if slices.Contains(names, key) {
			return file
		}
		if len(key) > 2 && parts[key] {
			found, several = file, found != ""
		}
	}
	if several {
		return ""
	}
	return found
}

// FromStorePackage gives the logo of an installed app of the Store. fullName is the name that Windows
// gives to this one version of the package.
func FromStorePackage(fullName string) ([]byte, error) {
	folder := storeFolder(fullName)
	parent := filepath.Dir(folder)
	if !strings.EqualFold(filepath.Base(folder), fullName) || !strings.EqualFold(filepath.Base(parent), "WindowsApps") {
		return nil, errPlace
	}
	// A person may open the folder of a package and not list the one that holds all of them, so no part
	// above it is opened.
	if err := mayOpen(folder); err != nil {
		return nil, err
	}
	return storeLogo(folder)
}

func storeLogo(folder string) ([]byte, error) {
	f, err := openInside(folder, "AppxManifest.xml")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var manifest struct {
		Logo string `xml:"Properties>Logo"`
		Apps []struct {
			Looks struct {
				Logo   string `xml:"Square44x44Logo,attr"`
				Hidden string `xml:"AppListEntry,attr"`
			} `xml:"VisualElements"`
		} `xml:"Applications>Application"`
	}
	if err := xml.NewDecoder(io.LimitReader(f, maxRead)).Decode(&manifest); err != nil {
		return nil, err
	}
	var logos []string
	for _, app := range manifest.Apps {
		if app.Looks.Logo != "" && !strings.EqualFold(app.Looks.Hidden, "none") {
			logos = append(logos, app.Looks.Logo)
			break
		}
	}
	for _, logo := range append(logos, manifest.Logo) {
		logo = strings.ReplaceAll(logo, `\`, "/")
		if logo == "" {
			continue
		}
		if icon, err := storePicture(folder, path.Dir(logo), path.Base(logo)); err == nil {
			return icon, nil
		}
	}
	return nil, errKind
}

func storePicture(root, folder, logo string) ([]byte, error) {
	list, err := openInside(root, folder)
	if err != nil {
		return nil, err
	}
	files, _ := list.ReadDir(maxFolder)
	list.Close()
	var chosen string
	side := 0
	for _, file := range files {
		if s := logoSide(file.Name(), logo); s > 0 && (chosen == "" || side < maxSide && s > side || s >= maxSide && s < side) {
			chosen, side = file.Name(), s
		}
	}
	if chosen == "" {
		return nil, errKind
	}
	return readInside(root, path.Join(folder, chosen))
}

// logoSide is the size of the picture that file has of logo, by its name such as Logo.targetsize-48.png or
// Logo.scale-200.png. It is 0 for another picture, and for one that only fits one colour behind it.
func logoSide(file, logo string) int {
	file, logo = strings.ToLower(file), strings.ToLower(logo)
	extension := path.Ext(logo)
	middle, starts := strings.CutPrefix(file, strings.TrimSuffix(logo, extension))
	middle, ends := strings.CutSuffix(middle, extension)
	if !starts || !ends || extension != ".png" || middle != "" && middle[0] != '.' {
		return 0
	}
	if strings.Contains(middle, "contrast") || strings.Contains(middle, "lightunplated") {
		return 0
	}
	for _, part := range strings.FieldsFunc(middle, func(r rune) bool { return r == '.' || r == '_' }) {
		if number, ok := strings.CutPrefix(part, "targetsize-"); ok {
			side, _ := strconv.Atoi(number)
			return side
		}
		if number, ok := strings.CutPrefix(part, "scale-"); ok {
			percent, _ := strconv.Atoi(number)
			return 44 * percent / 100
		}
	}
	return 44
}
