// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/configdoc"
)

func TestChoiceSettingNeedsAClosedListOfPlainWords(t *testing.T) {
	target := func(format, section string) map[string]SettingTarget {
		return map[string]SettingTarget{"linux": {File: "settings.json", Format: format, Section: section, Key: "wrap"}}
	}
	choice := func(values ...string) PortableSettingDef {
		return PortableSettingDef{Type: "choice", Values: values, Targets: target("jsonc", "")}
	}
	longest := strings.Repeat("a", 30)
	bound := int64(1)
	bounded := choice("on")
	bounded.Minimum = &bound
	ini := func(values ...string) PortableSettingDef {
		def := choice(values...)
		def.Targets = target("ini", "view")
		return def
	}
	listed := PortableSettingDef{Type: "boolean", Values: []string{"on"}, Targets: target("jsonc", "")}

	for name, tc := range map[string]struct {
		def PortableSettingDef
		ok  bool
	}{
		"closed list":        {choice("off", "on"), true},
		"ini target":         {ini("on", "com.example.Theme-2_x"), true},
		"longest entry":      {choice(longest), true},
		"no list":            {choice(), false},
		"empty list":         {PortableSettingDef{Type: "choice", Values: []string{}, Targets: target("jsonc", "")}, false},
		"empty entry":        {choice(""), false},
		"duplicate":          {choice("on", "on"), false},
		"too long":           {choice(longest + "a"), false},
		"double quote":       {choice(`a"b`), false},
		"single quote":       {choice("a'b"), false},
		"backslash":          {choice(`a\b`), false},
		"slash":              {choice("a/b"), false},
		"control character":  {choice("a\nb"), false},
		"not ASCII":          {choice("é"), false},
		"escaped by encoder": {choice("a<b"), false},
		"numeric bounds":     {bounded, false},
		"ini space":          {ini("a b"), false},
		"ini comma":          {ini("a,b"), false},
		"ini semicolon":      {ini("a;b"), false},
		"ini equals sign":    {ini("a=b"), false},
		"ini at sign":        {ini("@a"), false},
		"list on a boolean":  {listed, false},
	} {
		m := &Module{PortableSettings: map[string]PortableSettingDef{"wrap": tc.def}}
		if err := m.validatePortableSettings(); (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
	}

	def := choice("off", "wordWrapColumn", longest)
	for raw, want := range map[string]bool{
		`"off"`: true, `"wordWrapColumn"`: true, `"` + longest + `"`: true,
		`"on"`: false, `"OFF"`: false, `""`: false, `off`: false, `"o\u0066f"`: false,
		`true`: false, `null`: false, `["off"]`: false, `{"off":1}`: false,
	} {
		if got := def.Accepts(json.RawMessage(raw)); got != want {
			t.Errorf("Accepts(%s) = %v, want %v", raw, got, want)
		}
	}
}

func TestOnlyALinuxTargetIsFixedBelowTheHomeFolder(t *testing.T) {
	for name, c := range map[string]struct {
		os, file string
		ok       bool
	}{
		"follows XDG_CONFIG_HOME":  {"linux", ".config/app/a.json", true},
		"fixed below home":         {"linux", "~/.config/app/a.json", true},
		"fixed on Windows":         {"windows", "~/.config/app/a.json", false},
		"another folder":           {"linux", "~/.app/a.json", false}, // that is .app/a.json
		"the data folder":          {"linux", "~/.local/share/app/a.json", false},
		"out of the configuration": {"linux", "~/.config/../a.json", false},
		"the home folder twice":    {"linux", "~/~/.config/app/a.json", false},
		"the configuration itself": {"linux", "~/.config/", false},
	} {
		m := &Module{PortableSettings: map[string]PortableSettingDef{"theme": {Type: "boolean",
			Targets: map[string]SettingTarget{c.os: {Format: "jsonc", File: c.file, Key: "theme"}}}}}
		if err := m.validatePortableSettings(); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestRunningAppRuleNeedsAProcessNameOnEveryTargetOS(t *testing.T) {
	for name, tc := range map[string]struct {
		windows, linux []string
		ok             bool
	}{
		"both named":    {[]string{"app64.exe"}, []string{"app"}, true},
		"no linux name": {[]string{"app64.exe"}, nil, false},
		"a path":        {[]string{"app64.exe"}, []string{"/usr/bin/app"}, false},
		"empty name":    {[]string{""}, []string{"app"}, false},
		"a padded name": {[]string{"app64.exe"}, []string{"app "}, false},
		"a broken glob": {[]string{"app64.exe"}, []string{"app["}, false},
	} {
		target := SettingTarget{File: "app.ini", Format: "ini", Section: "view", Key: "tray"}
		m := &Module{
			Matches:   MatchCriteria{Exe: tc.windows},
			Platforms: map[string]PlatformVariant{"linux": {Matches: MatchCriteria{Exe: tc.linux}}},
			PortableSettings: map[string]PortableSettingDef{"tray": {
				Type: "boolean", Targets: map[string]SettingTarget{"windows": target, "linux": target},
			}},
			PortableSettingsRequireAppClosed: true,
		}
		if err := m.validatePortableSettings(); (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A preference that needs another one names one of its module, and no chain.
func TestAPreferenceNeedsOnlyAnotherOneOfItsModule(t *testing.T) {
	for with, ok := range map[string]bool{"": true, "theme": true, "none": false, "auto": false, "chained": false} {
		preference := func(key, with string) PortableSettingDef {
			return PortableSettingDef{Type: "boolean", With: with, Targets: map[string]SettingTarget{"linux": {File: "app.ini", Format: "ini", Section: "view", Key: key}}}
		}
		m := &Module{PortableSettings: map[string]PortableSettingDef{"theme": preference("a", ""), "auto": preference("b", with), "chained": preference("c", "theme")}}
		if err := m.validatePortableSettings(); (err == nil) != ok {
			t.Errorf("with %q: %v", with, err)
		}
	}
}

// The older-file rule names a settings file of the module and another file.
func TestOlderSettingsFileRuleNamesATargetAndAnotherFile(t *testing.T) {
	for name, tc := range map[string]struct {
		file  string
		older OlderSettingsFile
		ok    bool
	}{
		"a target's file":       {"app/user.ini", OlderSettingsFile{File: "app/global.ini"}, true},
		"the folder of it":      {"app", OlderSettingsFile{File: "older"}, true},
		"with a former name":    {"app", OlderSettingsFile{File: "older", Former: ".older"}, true},
		"former is the target":  {"app", OlderSettingsFile{File: "older", Former: "app"}, false},
		"former outside":        {"app", OlderSettingsFile{File: "older", Former: "../older"}, false},
		"former and a version":  {"app/user.ini", OlderSettingsFile{File: "app/global.ini", Former: "app/a.ini", Section: "General", Key: "Version", Below: 31}, false},
		"part of a folder name": {"ap", OlderSettingsFile{File: "older"}, false},
		"moved below a version": {"app/user.ini", OlderSettingsFile{File: "app/global.ini", Section: "General", Key: "Version", Below: 31}, true},
		"a version but no key":  {"app/user.ini", OlderSettingsFile{File: "app/global.ini", Section: "General", Below: 31}, false},
		"a key but no version":  {"app/user.ini", OlderSettingsFile{File: "app/global.ini", Section: "General", Key: "Version"}, false},
		"not a target":          {"app/other.ini", OlderSettingsFile{File: "app/global.ini"}, false},
		"the file itself":       {"app/user.ini", OlderSettingsFile{File: "app/user.ini"}, false},
		"no older file":         {"app/user.ini", OlderSettingsFile{}, false},
		"outside of home":       {"app/user.ini", OlderSettingsFile{File: "../global.ini"}, false},
		"an absolute older":     {"app/user.ini", OlderSettingsFile{File: "/etc/global.ini"}, false},
	} {
		m := &Module{
			PortableSettings: map[string]PortableSettingDef{"tray": {
				Type: "boolean", Targets: map[string]SettingTarget{"linux": {File: "app/user.ini", Format: "ini", Section: "view", Key: "tray"}},
			}},
			PortableSettingsOlderFiles: map[string]OlderSettingsFile{tc.file: tc.older},
		}
		if err := m.validatePortableSettings(); (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The first version that reads the settings files is a plain version, and only
// a module with preferences can have one.
func TestFirstVersionWithTheSettingsFilesIsAVersion(t *testing.T) {
	settings := map[string]PortableSettingDef{"tray": {
		Type: "boolean", Targets: map[string]SettingTarget{"linux": {File: "app/user.ini", Format: "ini", Section: "view", Key: "tray"}},
	}}
	for name, tc := range map[string]struct {
		since    string
		settings map[string]PortableSettingDef
		ok       bool
	}{
		"a number":            {"31", settings, true},
		"numbers and dots":    {"31.0.1", settings, true},
		"no version":          {"", settings, true},
		"a word":              {"latest", settings, false},
		"a comparison":        {">=31", settings, false},
		"without preferences": {"31", nil, false},
	} {
		m := &Module{PortableSettings: tc.settings, PortableSettingsSince: tc.since}
		if err := m.validatePortableSettings(); (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A libreoffice-xcu target names a listed preference in the person's
// profile. Macro security, trusted places, authors and passwords have no
// spelling that validation accepts.
func TestLibreOfficeTargetsNameOnlyListedPreferences(t *testing.T) {
	const windows = "AppData/Roaming/LibreOffice/4/user/registrymodifications.xcu"
	const linux = ".config/libreoffice/4/user/registrymodifications.xcu"
	const flatpak = ".var/app/org.libreoffice.LibreOffice/config/libreoffice/4/user/registrymodifications.xcu"
	const office, saving = "/org.openoffice.Office.", "/org.openoffice.Office.Common/Save/Document"
	low, high := int64(0), int64(9)
	yesNo := PortableSettingDef{Type: "boolean"}
	number := PortableSettingDef{Type: "integer", Minimum: &low, Maximum: &high}
	word := func(values ...string) PortableSettingDef { return PortableSettingDef{Type: "choice", Values: values} }
	check := func(def PortableSettingDef, os string, target SettingTarget, closed bool) error {
		target.Format = "libreoffice-xcu"
		def.Targets = map[string]SettingTarget{os: target}
		m := &Module{PortableSettings: map[string]PortableSettingDef{"x": def}, PortableSettingsRequireAppClosed: closed}
		m.Matches.Exe = []string{"soffice.bin"}
		m.Platforms = map[string]PlatformVariant{"linux": {Matches: MatchCriteria{Exe: []string{"soffice.bin"}}}}
		return m.validatePortableSettings()
	}
	for name, tc := range map[string]struct {
		def    PortableSettingDef
		os     string
		target SettingTarget
		open   bool // the module does not ask for a closed app
		ok     bool
	}{
		"windows":            {yesNo, "windows", SettingTarget{File: windows, Section: saving, Key: "CreateBackup"}, false, true},
		"linux":              {number, "linux", SettingTarget{File: linux, Section: office + "Calc/Input", Key: "MoveSelectionDirection"}, false, true},
		"flatpak":            {yesNo, "linux", SettingTarget{File: flatpak, Section: office + "Common/Misc", Key: "ShowTipOfTheDay"}, false, true},
		"macOS":              {yesNo, "darwin", SettingTarget{File: linux, Section: saving, Key: "CreateBackup"}, false, false},
		"app may run":        {yesNo, "linux", SettingTarget{File: linux, Section: saving, Key: "CreateBackup"}, true, false},
		"another file":       {yesNo, "linux", SettingTarget{File: ".config/other/registrymodifications.xcu", Section: saving, Key: "CreateBackup"}, false, false},
		"another profile":    {yesNo, "linux", SettingTarget{File: "Documents/libreoffice/4/user/registrymodifications.xcu", Section: saving, Key: "CreateBackup"}, false, false},
		"windows on linux":   {yesNo, "linux", SettingTarget{File: windows, Section: saving, Key: "CreateBackup"}, false, false},
		"registry key":       {yesNo, "windows", SettingTarget{File: windows, RegistryKey: `HKCU\Software\x`, Section: saving, Key: "CreateBackup"}, false, false},
		"handler":            {yesNo, "windows", SettingTarget{File: windows, Handler: "x", Section: saving, Key: "CreateBackup"}, false, false},
		"no group":           {yesNo, "linux", SettingTarget{File: linux, Key: "CreateBackup"}, false, false},
		"a group not listed": {yesNo, "linux", SettingTarget{File: linux, Section: office + "Common/Load", Key: "UserDefinedSettings"}, false, false},
		"a group below":      {yesNo, "linux", SettingTarget{File: linux, Section: saving + "/More", Key: "CreateBackup"}, false, false},
		"a path in the name": {yesNo, "linux", SettingTarget{File: linux, Section: office + "Common/Misc", Key: "../Security/Scripting/MacroSecurityLevel"}, false, false},
		"a spelled member":   {yesNo, "linux", SettingTarget{File: linux, Section: office + "Common/Save/T['Document']", Key: "CreateBackup"}, false, false},
		"a word":             {word("auto", "colibre"), "linux", SettingTarget{File: linux, Section: office + "Common/Misc", Key: "SymbolStyle"}, false, false},
		"another type":       {PortableSettingDef{Type: "direct-playback"}, "linux", SettingTarget{File: linux, Section: saving, Key: "CreateBackup"}, false, false},
	} {
		if err := check(tc.def, tc.os, tc.target, !tc.open); (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
	}

	for address := range libreOfficePreferences {
		cut := strings.LastIndexByte(address, '/')
		if err := check(yesNo, "linux", SettingTarget{File: linux, Section: address[:cut], Key: address[cut+1:]}, true); err != nil {
			t.Errorf("a listed preference: %v", err)
		}
	}

	// Every property below Security and Passwords in Common.xcs of LibreOffice
	// 24.2, and those elsewhere that switch macros or name a trusted or secret
	// thing, or that the list does not name. A made-up name shows that a later
	// version's stay out too.
	forbidden := map[string][]string{
		"Common/Passwords":                                         {"UseStorage", "StorageVersion", "HasMaster", "MasterInitializationVector", "Master", "AuthenticateUsingSystemCredentials", "TrySystemCredentialsFirst"},
		"Common/Security":                                          {"LoadExoticFileFormats", "EnableExpertConfiguration", "MacroSecurityLevel"},
		"Common/Security/OpenPGP":                                  {"MinimalKeyExport"},
		"Common/Security/Scripting":                                {"SecureURL", "WarnSaveOrSendDoc", "WarnSignDoc", "CertDir", "ManualCertDir", "CertMgrPath", "TSAURLs", "WarnPrintDoc", "WarnCreatePDF", "RemovePersonalInfoOnSaving", "KeepRedlineInfoOnSaving", "KeepDocUserInfoOnSaving", "KeepNoteAuthorDateInfoOnSaving", "KeepDocVersionInfoOnSaving", "RecommendPasswordProtection", "PasswordPolicy", "PasswordPolicyErrorMessage", "HyperlinksWithCtrlClick", "BlockUntrustedRefererLinks", "MacroSecurityLevel", "DisableMacrosExecution", "DisableActiveContent", "CheckDocumentEvents", "AllowedDocumentEventURLs", "TrustedAuthors", "AddedInALaterVersion"},
		"Common/Security/Scripting/WindowsSecurityZone":            {"ZoneLocal", "ZoneIntranet", "ZoneTrusted", "ZoneInternet", "ZoneUntrusted"},
		"Common/Security/Scripting/TrustedAuthors/a0":              {"SubjectName", "SerialNumber", "RawData"},
		"Common/Misc":                                              {"UseLocking", "MacroRecorderMode", "PluginsEnabled", "PreloadJVM", "FilePickerLastService", "CmisServersUrls"},
		"Common/VBA":                                               {"x"},
		"Common/Save/Document":                                     {"UseUserData"},
		"Common/Help":                                              {"HelpRootURL"},
		"Common/BasicIDE":                                          {"x"},
		"Common/ExternalMailer":                                    {"Program"},
		"Common/Misc/MacroSecurityLevel":                           {"x"},
		"Calc/Input":                                               {"TrustedPlace", "macrosAllowed", "PASSWORD"},
		"Calc/Filter/Import/VBA":                                   {"Load", "Executable"},
		"Java/VirtualMachine":                                      {"Security"},
		"Scripting/ScriptDisplaySettings":                          {"x"},
		"Common/Passwords/../Save/Document":                        {"CreateBackup"},
		"Common/security/scripting":                                {"macrosecuritylevel"},
		"DocumentPassword":                                         {"x"},
		"Common/Security/Scripting/Save/Document":                  {"CreateBackup"},
		"Common/Save/Document/org.openoffice.Office.Common/Misc":   {"x"},
		"Common/Save/Document\x00/org.openoffice.Common/Passwords": {"UseStorage"},
	}
	for group, names := range forbidden {
		for _, name := range names {
			for os, file := range map[string]string{"windows": windows, "linux": linux} {
				for _, def := range []PortableSettingDef{yesNo, number, word("a")} {
					err := check(def, os, SettingTarget{File: file, Section: office + group, Key: name}, true)
					if err == nil || !strings.Contains(err.Error(), "x has an invalid") {
						t.Errorf("%s/%s as %s on %s: %v", group, name, def.Type, os, err)
					}
				}
			}
		}
	}
}

// The whole files of LibreOffice wait for the sign of its first start, so the engine has to
// know the profile in each spelling that a restore entry uses.
func TestLibreOfficeOptions(t *testing.T) {
	const flatpak = "~/.var/app/org.libreoffice.LibreOffice/config/libreoffice/4/user"
	for _, c := range []struct{ os, target, file string }{
		{"windows", `%APPDATA%\LibreOffice\4\user\autotext`, `%APPDATA%\LibreOffice\4\user/registrymodifications.xcu`},
		{"windows", `%appdata%\libreoffice\4\user\config\standard.soc`, `%appdata%\libreoffice\4\user/registrymodifications.xcu`},
		{"windows", "${windows.appdata}/LibreOffice/4/user/", "${windows.appdata}/LibreOffice/4/user/registrymodifications.xcu"},
		{"windows", "~/AppData/Roaming/LibreOffice/4/user/registrymodifications.xcu", "~/AppData/Roaming/LibreOffice/4/user/registrymodifications.xcu"},
		{"windows", `%APPDATA%\LibreOffice\4\users\autotext`, ""},
		{"windows", `%APPDATA%\LibreOffice\4`, ""},
		{"windows", `D:\Copy\LibreOffice\4\user\autotext`, ""},
		{"linux", "${xdg.config}/libreoffice/4/user/basic", "${xdg.config}/libreoffice/4/user/registrymodifications.xcu"},
		{"linux", flatpak + "/basic", flatpak + "/registrymodifications.xcu"},
		{"linux", "~/.config/LibreOffice/4/user/basic", ""},
		{"linux", `%APPDATA%\LibreOffice\4\user\autotext`, ""},
		{"darwin", "~/Library/Application Support/LibreOffice/4/user/basic", ""},
	} {
		if file, found := LibreOfficeOptions(c.os, c.target); file != c.file || found != (c.file != "") {
			t.Errorf("%s on %s: %q, %v", c.target, c.os, file, found)
		}
	}
}

// The sign says that LibreOffice was started. So no setup writes it as a preference, and no
// new save brings it.
func TestSignOfTheFirstStartOfLibreOffice(t *testing.T) {
	if libreOfficePreferences[libreOfficeSetup+"/"+libreOfficeStarted] {
		t.Error("the sign is a preference")
	}
	catalog, err := GetCatalog(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	module := catalog["apps.libreoffice"]
	if module == nil || len(module.Restore) == 0 || module.Secrets == nil {
		t.Fatal("the catalogue has no files of LibreOffice")
	}
	for _, entry := range module.Restore {
		file, found := LibreOfficeOptions(PlatformWindows, entry.Target)
		if !found || !slices.ContainsFunc(module.Secrets.Files, func(secret string) bool {
			return SameTargetText(PlatformWindows, RestoreDef{Target: secret}, RestoreDef{Target: file})
		}) {
			t.Errorf("%s does not wait, or a save takes %q", entry.Target, file)
		}
	}
	content, err := LibreOfficeAfterStart()
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		data             string
		started, refused bool
	}{
		"after the start":        {string(content), true, false},
		"the value false":        {strings.Replace(string(content), ">true<", ">false<", 1), false, false},
		"no value":               {string(configdoc.NewXCU()), false, false},
		"a file that breaks off": {string(content[:len(content)/2]), false, true},
		"an empty file":          {"", false, true},
	} {
		if started, err := LibreOfficeStarted([]byte(c.data)); started != c.started || (err != nil) != c.refused {
			t.Errorf("%s: %v, %v", name, started, err)
		}
	}
}

// A key can stand before the first section, and a KConfig target names only what
// KConfig writes without an escape.
func TestINITargetsMayLeaveOutTheSection(t *testing.T) {
	for name, tc := range map[string]struct {
		format, section, key string
		values               []string
		ok                   bool
	}{
		"ini without a section":      {"ini", "", "wrap", nil, true},
		"kconfig without a section":  {"kconfig", "", "KisDlg/wrap", nil, true},
		"kconfig with a section":     {"kconfig", "Main Window", "wrap", nil, true},
		"a blank section":            {"ini", " ", "wrap", nil, false},
		"no key":                     {"ini", "", "", nil, false},
		"a marker in the key":        {"kconfig", "", "wrap[$i]", nil, false},
		"a nested section":           {"kconfig", "a][b", "wrap", nil, false},
		"KConfig's name for no name": {"kconfig", "<default>", "wrap", nil, false},
		"an escape in the key":       {"kconfig", "", `a\sb`, nil, false},
		"kconfig words":              {"kconfig", "", "wrap", []string{"on", "off"}, true},
		"kconfig words with a space": {"kconfig", "", "wrap", []string{"Krita dark"}, false},
	} {
		def := PortableSettingDef{Type: "boolean", Targets: map[string]SettingTarget{"linux": {File: "apprc", Format: tc.format, Section: tc.section, Key: tc.key}}}
		if tc.values != nil {
			def.Type, def.Values = "choice", tc.values
		}
		m := &Module{PortableSettings: map[string]PortableSettingDef{"wrap": def}}
		if err := m.validatePortableSettings(); (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A KConfig target names a file below the home directory and no registry key.
func TestKConfigTargetNamesAFileAndNoRegistryKey(t *testing.T) {
	for name, tc := range map[string]struct {
		file, registryKey string
		ok                bool
	}{
		"a file below the home":  {"apprc", "", true},
		"no file":                {"", "", false},
		"a file outside of it":   {"../apprc", "", false},
		"a full path":            {"/etc/apprc", "", false},
		"a registry key as well": {"apprc", `HKCU\Software\App`, false},
	} {
		target := SettingTarget{Format: FormatKConfig, File: tc.file, RegistryKey: tc.registryKey, Key: "wrap"}
		m := &Module{PortableSettings: map[string]PortableSettingDef{"wrap": {Type: "boolean", Targets: map[string]SettingTarget{"linux": target}}}}
		if err := m.validatePortableSettings(); (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}
