// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/configdoc"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// PortableSettingDef restricts the values a reviewed catalogue target may receive.
// Free text needs its own sanitizer and does not belong in this scalar codec.
type PortableSettingDef struct {
	Type    string                   `json:"type"`
	Minimum *int64                   `json:"minimum,omitempty"`
	Maximum *int64                   `json:"maximum,omitempty"`
	Values  []string                 `json:"values,omitempty"`
	Targets map[string]SettingTarget `json:"targets"`
}

// SettingTarget is where an app keeps a preference. In the formats ini and
// kconfig, no Section means the keys before the first section header.
type SettingTarget struct {
	Format        string `json:"format"`
	File          string `json:"file,omitempty"`
	Section       string `json:"section,omitempty"`
	RegistryKey   string `json:"registryKey,omitempty"`
	Key           string `json:"key"`
	ActivateKey   string `json:"activateKey,omitempty"`
	ActivateValue string `json:"activateValue,omitempty"`
	Handler       string `json:"handler,omitempty"`
}

// OlderSettingsFile is a file that a later version of an app moves into its
// settings file. An app that moves it only from some versions keeps the version
// that wrote the file in Key of the INI Section, and moves it while that number
// is above zero and below Below. Without a Key it always moves the file.
type OlderSettingsFile struct {
	File    string `json:"file"`
	Section string `json:"section,omitempty"`
	Key     string `json:"key,omitempty"`
	Below   int64  `json:"below,omitempty"`
}

func (def PortableSettingDef) Accepts(raw json.RawMessage) bool {
	if len(raw) == 0 || len(raw) > 32 {
		return false
	}
	switch def.Type {
	case "default-handler", "direct-playback":
		return string(raw) == "true"
	case "integer":
		var n *int64
		return json.Unmarshal(raw, &n) == nil && n != nil && def.Minimum != nil && def.Maximum != nil && *n >= *def.Minimum && *n <= *def.Maximum
	case "boolean":
		var v *bool
		return json.Unmarshal(raw, &v) == nil && v != nil
	case "choice":
		// Compare the bytes, not the decoded string: an escaped spelling of a
		// listed word is refused too.
		return slices.ContainsFunc(def.Values, func(v string) bool { return string(raw) == `"`+v+`"` })
	}
	return false
}
func (m *Module) validatePortableSettings() error {
	seen := map[[4]string]bool{}
	for id, def := range m.PortableSettings {
		if strings.TrimSpace(id) == "" || len(def.Targets) == 0 {
			return fmt.Errorf("a setting needs an ID and a target")
		}
		switch def.Type {
		case "integer":
			if def.Minimum == nil || def.Maximum == nil || *def.Minimum > *def.Maximum {
				return fmt.Errorf("%s needs ordered bounds", id)
			}
		case "boolean", "default-handler", "direct-playback", "choice":
			if def.Minimum != nil || def.Maximum != nil {
				return fmt.Errorf("%s cannot use numeric bounds", id)
			}
		default:
			return fmt.Errorf("%s has an unsupported value type", id)
		}
		if def.Type == "choice" && !closedList(def.Values) || def.Type != "choice" && def.Values != nil {
			return fmt.Errorf("%s: a choice needs distinct plain words in values, and no other type takes values", id)
		}
		for os, target := range def.Targets {
			key := [4]string{os, target.File, target.Section, target.Key}
			_, fileErr := safepath.NormalizePortable(target.File)
			valid := false
			switch target.Format {
			case "alsa-device":
				activate := [4]string{os, target.File, target.Section, target.ActivateKey}
				valid = os == PlatformLinux && fileErr == nil && target.RegistryKey == "" && target.ActivateValue != "" && configdoc.ValidateINIValue(target.ActivateValue) == nil && configdoc.ValidateINIAddress(target.Section, target.ActivateKey) == nil && configdoc.ValidateINIAddress(target.Section, target.Key) == nil && !seen[activate]
				seen[activate] = true
			case "url-choice":
				valid = os == PlatformWindows && target.File == "" && target.Section == "" && target.RegistryKey == "" &&
					!strings.ContainsAny(target.Key, "\\/\x00") && !strings.ContainsAny(target.Handler, "\\/\x00")
			case "xdg-default":
				valid = os == PlatformLinux && target.File == "" && target.Section == "" && target.RegistryKey == "" &&
					configdoc.ValidateINIAddress("Default Applications", target.Key) == nil &&
					strings.HasSuffix(target.Handler, ".desktop") && !strings.ContainsAny(target.Handler, ";/\\\r\n\x00")
			case "jsonc":
				valid = fileErr == nil && target.Section == "" && target.RegistryKey == ""
			case "ini":
				valid = fileErr == nil && target.RegistryKey == "" && configdoc.ValidateINISettingAddress(target.Section, target.Key) == nil
			case FormatKConfig:
				valid = fileErr == nil && target.RegistryKey == "" && configdoc.ValidateKConfigAddress(target.Section, target.Key) == nil
			case FormatLibreOffice:
				valid = libreOfficeTarget(os, def.Type, target) && m.PortableSettingsRequireAppClosed
			case "registry-string", "registry-dword":
				key = [4]string{os, strings.ToLower(target.RegistryKey), "", strings.ToLower(target.Key)}
				valid = os == PlatformWindows && target.File == "" && target.Section == "" && strings.HasPrefix(key[1], `hkcu\software\`) && len(key[1]) > len(`hkcu\software\`) && !strings.ContainsAny(target.Key, "\\\x00") && (target.Format == "registry-string" || def.Type == "integer")
			}
			if (target.Format == "alsa-device") != (def.Type == "direct-playback") || target.Format != "alsa-device" && (target.ActivateKey != "" || target.ActivateValue != "") {
				return fmt.Errorf("%s has an invalid device binding", id)
			}
			isHandler := target.Format == "xdg-default" || target.Format == "url-choice"
			// JSONC stores a choice as a quoted string, INI and KConfig as a bare word.
			bare := target.Format == "ini" || target.Format == FormatKConfig
			valid = valid && (def.Type != "choice" || target.Format == "jsonc" || bare && bareWords(def.Values))
			if isHandler != (def.Type == "default-handler") || isHandler != (target.Handler != "") || !valid || !isPlatformOS(os) || strings.TrimSpace(target.Key) == "" || seen[key] {
				return fmt.Errorf("%s has an invalid or duplicate %s target", id, os)
			}
			seen[key] = true
			if m.PortableSettingsRequireAppClosed && !processNames(m.ProcessNames(os)) {
				return fmt.Errorf("%s: portableSettingsRequireAppClosed needs the %s process name in matches.exe", id, os)
			}
		}
	}
	if since := m.PortableSettingsSince; since != "" {
		if _, err := NormalizeNumericVersion(since); err != nil || len(m.PortableSettings) == 0 {
			return fmt.Errorf("portableSettingsSince: %q needs to be a version in numbers and dots, beside portableSettings", since)
		}
	}
	for file, older := range m.PortableSettingsOlderFiles {
		_, err := safepath.NormalizePortable(older.File)
		if err != nil || older.File == file || !m.hasSettingsFile(file) {
			return fmt.Errorf("portableSettingsOlderFiles: %q needs to be a target's file and name another relative path", file)
		}
		if older != (OlderSettingsFile{File: older.File}) && (older.Below <= 0 || configdoc.ValidateINIAddress(older.Section, older.Key) != nil) {
			return fmt.Errorf("portableSettingsOlderFiles: %q needs section, key and below together, or none of them", file)
		}
	}
	return nil
}

// FormatKConfig is the format of KDE's KConfig: INI with nested groups and marks.
const FormatKConfig = "kconfig"

// AppMakesFile reports a file that Endstate makes only where a run with the real
// app has shown that the app takes it. Elsewhere the app's first start makes it.
// Such a run has also shown that a start and close writes a refused file anew.
func (t SettingTarget) AppMakesFile() bool {
	return t.Format == FormatLibreOffice || t.Format == FormatKConfig
}

// FormatLibreOffice is the format of registrymodifications.xcu: Section is the
// path of a group and Key is a property in it.
const FormatLibreOffice = "libreoffice-xcu"

// libreOfficePreferences lists what a module can name in the file, each as the path
// of its group and the name of the property. The list decides, not what a module says
// of itself: the same file holds macro security, trusted places, passwords, accounts
// and paths, and a group of preferences can hold such a property too. A new line needs
// a look at what LibreOffice keeps under that name.
var libreOfficePreferences = map[string]bool{
	"/org.openoffice.Office.Calc/Input/HighlightSelection":                      true,
	"/org.openoffice.Office.Calc/Input/MoveSelection":                           true,
	"/org.openoffice.Office.Calc/Input/MoveSelectionDirection":                  true,
	"/org.openoffice.Office.Calc/Input/SwitchToEditMode":                        true,
	"/org.openoffice.Office.Common/AutoCorrect/CapitalAtStartSentence":          true,
	"/org.openoffice.Office.Common/AutoCorrect/ChangeDash":                      true,
	"/org.openoffice.Office.Common/AutoCorrect/CorrectAccidentalCapsLock":       true,
	"/org.openoffice.Office.Common/AutoCorrect/RemoveDoubleSpaces":              true,
	"/org.openoffice.Office.Common/AutoCorrect/SetInetAttribute":                true,
	"/org.openoffice.Office.Common/AutoCorrect/TwoCapitalsAtStart":              true,
	"/org.openoffice.Office.Common/AutoCorrect/UseReplacementTable":             true,
	"/org.openoffice.Office.Common/Help/ExtendedTip":                            true,
	"/org.openoffice.Office.Common/Misc/ShowTipOfTheDay":                        true,
	"/org.openoffice.Office.Common/Save/Document/CreateBackup":                  true,
	"/org.openoffice.Office.Common/Save/Document/EditProperty":                  true,
	"/org.openoffice.Office.Common/Save/Document/WarnAlienFormat":               true,
	"/org.openoffice.Office.Impress/Misc/NewDoc/AutoPilot":                      true,
	"/org.openoffice.Office.Recovery/AutoSave/Enabled":                          true,
	"/org.openoffice.Office.Recovery/AutoSave/TimeIntervall":                    true,
	"/org.openoffice.Office.Writer/Content/NonprintingCharacter/MetaCharacters": true,
	"/org.openoffice.Office.Writer/Layout/Window/SmoothScroll":                  true,
	"/org.openoffice.Office.Writer/Layout/Window/VerticalRuler":                 true,
}

// libreOfficeProfiles is the normal user profile, below the home directory.
var libreOfficeProfiles = map[string][]string{
	PlatformWindows: {"AppData/Roaming/LibreOffice/4/user/registrymodifications.xcu"},
	PlatformLinux: {
		".config/libreoffice/4/user/registrymodifications.xcu",
		".var/app/org.libreoffice.LibreOffice/config/libreoffice/4/user/registrymodifications.xcu",
	},
}

func libreOfficeTarget(os, kind string, target SettingTarget) bool {
	return (kind == "boolean" || kind == "integer") && target.RegistryKey == "" &&
		slices.Contains(libreOfficeProfiles[os], target.File) &&
		configdoc.ValidateXCUAddress(target.Section, target.Key) == nil &&
		libreOfficePreferences[target.Section+"/"+target.Key]
}

// hasSettingsFile reports whether a preference of the module lives in file.
func (m *Module) hasSettingsFile(file string) bool {
	for _, def := range m.PortableSettings {
		for _, target := range def.Targets {
			if target.File == file && file != "" {
				return true
			}
		}
	}
	return false
}

// ProcessNames lists the names the app's process has on goos: matches.exe for
// Windows, and platforms.<os>.matches.exe elsewhere.
func (m *Module) ProcessNames(goos string) []string {
	if goos == PlatformWindows {
		return m.windowsMatches().Exe
	}
	return m.Platforms[goos].Matches.Exe
}

// processNames reports a list of at least one process pattern.
func processNames(names []string) bool {
	return len(names) > 0 && !slices.ContainsFunc(names, func(n string) bool { return ValidateProcessPattern(n) != nil })
}

// ValidateProcessPattern accepts the basename or basename glob of a process.
func ValidateProcessPattern(pattern string) error {
	if pattern == "" || pattern != strings.TrimSpace(pattern) || strings.ContainsAny(pattern, `/\:`) || strings.ContainsRune(pattern, '\x00') {
		return fmt.Errorf("pattern %q must be a basename glob without path syntax", pattern)
	}
	for _, character := range pattern {
		if character < 0x20 {
			return fmt.Errorf("pattern %q contains a control character", pattern)
		}
	}
	if _, err := path.Match(strings.ToLower(pattern), "process.exe"); err != nil {
		return fmt.Errorf("invalid basename glob %q: %w", pattern, err)
	}
	return nil
}

var bareWord = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// bareWords reports words that Qt and libobs write to an INI file as they are,
// with no quote or escape.
func bareWords(values []string) bool {
	return !slices.ContainsFunc(values, func(v string) bool { return !bareWord.MatchString(v) })
}

// closedList reports a list of distinct words that JSON writes without escapes
// and that are no longer than Accepts allows once quoted. No entry can hold a
// path.
func closedList(values []string) bool {
	seen := map[string]bool{}
	for _, v := range values {
		if v == "" || len(v) > 30 || seen[v] || strings.ContainsFunc(v, func(r rune) bool { return r < ' ' || r > '~' || strings.ContainsRune(`"'\/<>&`, r) }) {
			return false
		}
		seen[v] = true
	}
	return len(values) > 0
}
