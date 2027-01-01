// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package modules

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
)

// notInWinget are IDs that modules named and that the index of Winget does not have.
// Most never existed there; the others are gone.
var notInWinget = []string{
	"AlekseyHoffman.Sigma-File-Manager", "Apache.Maven", "Ardour.Ardour", "Bitwig.BitwigStudio", "BorgBase.Vorta", "Codeium.Windsurf",
	"dbgate.dbgate", "dotPDNLLC.paintdotnet", "FreeFileSync.FreeFileSync", "GiuspenSourceforge.CherryTree", "Gradle.Gradle",
	"ImageLine.FLStudio", "Kopia.Kopia", "marktext.marktext", "McNeel.Rhino.8", "McNeel.Rhinoceros.7", "mgba-emu.mgba",
	"Microsoft.AzureDataStudio", "MikroTik.WinBox", "MusicBee.MusicBee", "PBE.QOwnNotes", "Redis.RedisInsight", "Resilio.ResilioSync",
	"RustDesk.RustDesk", "Serato.SeratoDJPro", "Serif.AffinityPhoto2", "Siber.GoodSync", "SimonTatham.PuTTY", "Snipaste.Snipaste",
	"SQLiteStudio.SQLiteStudio", "Stardock.Fences", "staxrip.staxrip", "StrawberryMusicPlayer.Strawberry", "Syncthing.SyncTrayzor",
	"TheCodeBlocksTeam.CodeBlocks", "TimKosse.FileZilla.Client", "Typora.Typora", "VMware.WorkstationPro", "Zotero.Zotero",
}

// inSaves are those that a save or an example setup can have. Their modules still find them.
var inSaves = []string{"AlekseyHoffman.Sigma-File-Manager", "Codeium.Windsurf", "RustDesk.RustDesk", "Zotero.Zotero"}

// A module that names a package for Windows names one to install, or says that there
// is none. It is never an ID that Winget does not have.
func TestCatalogWindowsInstallIsOneRealPackage(t *testing.T) {
	spelling := map[string]string{}
	for _, m := range shippedCatalog(t) {
		matches := m.windowsMatches()
		p := hostPlatform(m, PlatformWindows)
		if len(matches.Winget)+len(matches.Chocolatey) > 0 && (p == nil || p.Install == nil && p.Class != ClassUnsupported) {
			t.Errorf("%s names %v and %v, and not which one to install", m.ID, matches.Winget, matches.Chocolatey)
		}
		if p != nil && p.Install != nil && slices.Contains(notInWinget, p.Install.Ref) {
			t.Errorf("%s installs %s, which Winget does not have", m.ID, p.Install.Ref)
		}
		for _, id := range matches.Winget {
			if slices.Contains(notInWinget, id) && !slices.Contains(inSaves, id) {
				t.Errorf("%s names %s, which Winget does not have", m.ID, id)
			}
			if other, known := spelling[strings.ToLower(id)]; known && other != id {
				t.Errorf("%s and %s are one ID with two spellings", other, id)
			}
			spelling[strings.ToLower(id)] = id
		}
	}
}

func TestNoExampleNamesAPackageThatWingetDoesNotHave(t *testing.T) {
	for _, place := range []string{"manifests/examples/*.jsonc", "bundles/*.jsonc", "sandbox-tests/golden-queue.jsonc"} {
		files, err := filepath.Glob(filepath.Join("../../..", place))
		if err != nil || len(files) == 0 {
			t.Fatalf("%s: %v %v", place, files, err)
		}
		for _, file := range files {
			content, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for _, id := range notInWinget {
				if strings.Contains(string(content), `"`+id+`"`) {
					t.Errorf("%s names %s", file, id)
				}
			}
		}
	}
}

// Other packages have nearly the same name: another player, and builds with changes by others.
func TestCatalogInstallsTheAppThatItNames(t *testing.T) {
	catalog := shippedCatalog(t)
	for id, want := range map[string]string{"apps.mpv": "mpv-player.mpv-CI.MSVC", "apps.ffmpeg": "Gyan.FFmpeg"} {
		if p := hostPlatform(catalog[id], PlatformWindows); p == nil || p.Install == nil || p.Install.Ref != want {
			t.Errorf("%s does not install %s on Windows: %+v", id, want, p)
		}
	}
}

// A save with an ID that Winget no longer has, or that its module no longer installs, still finds its module.
func TestAnEarlierWingetIDFindsItsModule(t *testing.T) {
	catalog := shippedCatalog(t)
	for _, id := range append([]string{"shinchiro.mpv", "mpv.net", "yt-dlp.FFmpeg"}, inSaves...) {
		app := manifest.App{ID: "app", Refs: map[string]string{PlatformWindows: id}}
		if found := MatchModulesForAppsIncludingInstall(catalog, []manifest.App{app}); !slices.ContainsFunc(found, func(m *Module) bool { return m.Owns(app) }) {
			t.Errorf("no module for %s", id)
		}
	}
}

// Plex.Plex is the player. The module of Plex is the server, another program.
func TestThePlayerOfPlexIsNotItsServer(t *testing.T) {
	catalog := shippedCatalog(t)
	owners := func(id string) (owners []string) {
		app := manifest.App{ID: "app", Refs: map[string]string{PlatformWindows: id}}
		for _, m := range MatchModulesForAppsIncludingInstall(catalog, []manifest.App{app}) {
			if m.Owns(app) || m.ID == "apps.plex" {
				owners = append(owners, m.ID)
			}
		}
		return owners
	}
	if got := owners("Plex.Plex"); len(got) != 0 {
		t.Errorf("Plex.Plex finds %q", got)
	}
	if got := owners("Plex.PlexMediaServer"); !slices.Equal(got, []string{"apps.plex"}) {
		t.Errorf("Plex.PlexMediaServer finds %q", got)
	}
}

// An app that no package list names is known by its settings alone, and the settings of
// another program are not a sign of it.
func TestAnAppIsKnownByItsOwnSettings(t *testing.T) {
	for id, places := range map[string]struct{ own, other string }{
		// Programs without an installer
		"apps.antidupl": {own: "LOCALAPPDATA/AntiDupl.NET/user/options.xml"},
		"apps.ghidra":   {own: "APPDATA/ghidra/ghidra_12.2_PUBLIC/preferences", other: "APPDATA/ghidra-helper/ghidra_12.2_PUBLIC/preferences"},
		// The edition of the Microsoft Store
		"apps.snipaste": {own: "LOCALAPPDATA/Packages/45479liulios.17062D84F7C46_p7pnf6hceqser/LocalState/config.ini"},
		// An installation by the JetBrains Toolbox
		"apps.pycharm-professional": {own: "APPDATA/JetBrains/PyCharm2026.1/options/editor.xml", other: "APPDATA/JetBrains/PyCharmCE2025.2/options/editor.xml"},
	} {
		t.Run(id, func(t *testing.T) {
			module := *shippedCatalog(t)[id]
			if runtime.GOOS != "windows" {
				// This system reads neither %NAME% nor a backslash.
				readable := strings.NewReplacer("%LOCALAPPDATA%", "$LOCALAPPDATA", "%APPDATA%", "$APPDATA", `\`, "/")
				module.Matches.PathExists = slices.Clone(module.Matches.PathExists)
				for i, path := range module.Matches.PathExists {
					module.Matches.PathExists[i] = readable.Replace(path)
				}
			}
			home := t.TempDir()
			t.Setenv("APPDATA", filepath.Join(home, "APPDATA"))
			t.Setenv("LOCALAPPDATA", filepath.Join(home, "LOCALAPPDATA"))
			found := func() bool {
				apps := []manifest.App{{ID: "other", Refs: map[string]string{PlatformWindows: "Example.Other"}}}
				matched := len(MatchModulesForApps(map[string]*Module{id: &module}, apps)) == 1
				// A plan and a run look for the same path of an app that is installed by hand.
				setup := manifest.Manifest{ConfigModules: []string{id}}
				SynthesizeAppsFromModules(&setup, map[string]*Module{id: &module})
				if _, exists := FindOnHost(config.ExpandVariables(setup.Apps[0].Manual.VerifyPath)); exists != matched {
					t.Errorf("a plan says %v, the match %v", exists, matched)
				}
				return matched
			}
			write := func(place string) {
				file := filepath.Join(home, filepath.FromSlash(place))
				if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, nil, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if places.other != "" {
				write(places.other)
			}
			if found() {
				t.Error("found on a computer without it")
			}
			write(places.own)
			if !found() {
				t.Error("its settings do not find it")
			}
		})
	}
}

// An app without a package is known by its name in the uninstall list. Another program
// of the same maker is not that app.
func TestUninstallNamesTakeOnlyTheirApp(t *testing.T) {
	catalog := shippedCatalog(t)
	for id, names := range map[string]struct{ own, other []string }{
		"apps.equalizer-apo": {[]string{"Equalizer APO", "Equalizer APO 1.4.2"}, []string{"Peace Equalizer", "Voicemeeter Equalizer APO"}},
		"apps.filezilla":     {[]string{"FileZilla 3.72.1", "FileZilla Client 3.60.2", "FileZilla", "FileZilla 3.60.2 (x64)"}, []string{"FileZilla Server", "FileZilla Server 1.9.4"}},
		"apps.fl-studio":     {[]string{"FL Studio 2024", "FL Studio 21", "FL Studio"}, []string{"FL Studio ASIO"}},
		"apps.keypirinha":    {[]string{"Keypirinha", "Keypirinha 2.27", "Keypirinha 2.27 (64-bit)"}, []string{"Keypirinha PackageControl"}},
		"apps.musescore":     {[]string{"MuseScore 4", "MuseScore Studio 4", "MuseScore Studio 4.0 (x64)", "MuseScore Studio"}, []string{"MuseScore 3", "MuseScore 40", "MuseScore Studio Portable"}},
		"apps.musicbee":      {[]string{"MusicBee 3.6.9202", "MusicBee"}, []string{"MusicBee Remote", "MusicBee Remote (plugin)"}},
		"apps.powertoys":     {[]string{"PowerToys", "PowerToys (Preview)", "PowerToys (Preview) x64", "PowerToys (Preview) 0.90.1 x64"}, []string{"PowerToys Run Plugins"}},
		"apps.rhinoceros":    {[]string{"Rhinoceros 8", "Rhino 8", "Rhinoceros 7.38", "Rhinoceros 8 (64-bit)"}, []string{"RhinoCAM 2025 for Rhino 8", "Rhinoceros 8 Language Pack (en-US)"}},
		"apps.vmware-workstation": {[]string{"VMware Workstation", "VMware Workstation Pro", "VMware Workstation 17.6.4"},
			[]string{"VMware Workstation Player", "VMware Workstation 17 Player"}},
		"apps.dolphin-emulator": {[]string{"Dolphin"}, []string{"Dolphin Anty", "Dolphin EasyReader"}},
		"apps.everything": {[]string{"Everything 1.4.1.1021 (x64)", "Everything (x64 portable)", "Everything 1.4.1.1022 Lite (x86)", "Everything (Beta)"},
			[]string{"EverythingToolbar", "Everything Next"}},
		"apps.geany":           {[]string{"Geany 2.1.0", "Geany"}, []string{"Geany-Plugins 2.1.0", "Geany Portable"}},
		"apps.gimp":            {[]string{"GIMP 3.2.6", "GIMP 2.10.38", "GIMP Nightly"}, []string{"GIMP Help 3.0.0"}},
		"apps.git":             {[]string{"Git", "Git version 2.23.0"}, []string{"Git Extensions", "Git LFS", "Git Credential Manager (User)"}},
		"apps.git-bash":        {[]string{"Git", "Git version 2.23.0"}, []string{"Git Extensions", "Git LFS", "Git Credential Manager (User)"}},
		"apps.helix":           {[]string{"Helix"}, []string{"Helix Visual Merge Tool (P4Merge)"}},
		"apps.jellyfin-server": {[]string{"Jellyfin Server 10.11.11", "Jellyfin Server"}, []string{"Jellyfin Media Player", "Jellyfin MPV Shim"}},
		"apps.kate":            {[]string{"Kate"}, []string{"Katelyn", "Kate Portable"}},
		"apps.keepass":         {[]string{"KeePass Password Safe 2.54", "KeePass 2.55"}, []string{"KeePass Password Safe 1.43", "KeePassXC"}},
		"apps.nextcloud":       {[]string{"Nextcloud", "Nextcloud Desktop"}, []string{"Nextcloud Talk", "Nextcloud Office"}},
		"apps.parsec":          {[]string{"Parsec"}, []string{"Parsec Virtual Display Driver"}},
		"apps.picard":          {[]string{"MusicBrainz Picard"}, []string{"Picard", "MusicBrainz Picard Portable"}},
		"apps.prism-launcher":  {[]string{"Prism Launcher"}, []string{"Prism Launcher Portable"}},
		"apps.prusaslicer":     {[]string{"PrusaSlicer version 2.9.4", "PrusaSlicer"}, []string{"OrcaSlicer", "SuperSlicer"}},
		"apps.signal":          {[]string{"Signal 8.4.1", "Signal Beta 8.9.0-beta.2"}, []string{"SignalRgb", "Signal Checker for DVB-T"}},
		"apps.strawberry":      {[]string{"Strawberry Music Player"}, []string{"Strawberry Perl", "Strawberry Perl (64-bit)"}},
		"apps.texstudio":       {[]string{"TeXstudio - TeXstudio is a fully featured LaTeX editor.", "TeXstudio 4.8.1"}, []string{"TeXstudio Portable"}},
		"apps.transmission":    {[]string{"Transmission 4.1.4 (a6d907d9ea) (x64)", "Transmission 4.0.6 (38c164933e)"}, []string{"Transmission Remote GUI"}},
		"apps.zed":             {[]string{"Zed", "Zed Preview", "Zed (User)"}, []string{"Zed Attack Proxy"}},
	} {
		matches := func(name string) bool {
			return slices.ContainsFunc(catalog[id].Matches.UninstallDisplayName, func(pattern string) bool {
				return regexp.MustCompile(pattern).MatchString(name)
			})
		}
		for _, name := range names.own {
			if !matches(name) {
				t.Errorf("%s does not know %q", id, name)
			}
		}
		for _, name := range names.other {
			if matches(name) {
				t.Errorf("%s takes %q", id, name)
			}
		}
	}
}

func TestWindowsInstallWithoutWinget(t *testing.T) {
	winget := &PlatformInstall{Ref: "Example.New", Driver: "winget"}
	for _, tc := range []struct {
		name     string
		matches  MatchCriteria
		windows  *PlatformVariant
		want     string // the package that Windows gets
		inWinget bool
	}{
		{"one of Winget", MatchCriteria{Winget: []string{"Example.App"}, Chocolatey: []string{"example"}}, nil, "winget:Example.App", true},
		{"one of Chocolatey", MatchCriteria{Chocolatey: []string{"example"}}, nil, "chocolatey:example", false},
		{"two of Chocolatey", MatchCriteria{Chocolatey: []string{"example", "example-beta"}}, nil, "", false},
		{"two of Winget", MatchCriteria{Winget: []string{"Example.New", "Example.Old"}}, nil, "", true},
		{"two and one to install", MatchCriteria{Winget: []string{"Example.New", "Example.Old"}}, &PlatformVariant{Class: ClassExact, Install: winget}, "winget:Example.New", true},
		{"only an ID that is gone", MatchCriteria{Winget: []string{"Example.Old"}}, &PlatformVariant{Class: ClassUnsupported, Note: "Gone."}, "", false},
		{"gone, and in Chocolatey", MatchCriteria{Winget: []string{"Example.Old"}}, &PlatformVariant{Class: ClassExact, Install: &PlatformInstall{Ref: "example", Driver: "chocolatey"}}, "chocolatey:example", false},
		{"by hand", MatchCriteria{UninstallDisplayName: []string{"^Example"}}, nil, "", false},
	} {
		m := &Module{ID: "apps.example", Matches: tc.matches}
		if tc.windows != nil {
			m.Platforms = map[string]PlatformVariant{PlatformWindows: *tc.windows}
		}
		got := ""
		if p := hostPlatform(m, PlatformWindows); p != nil && p.Install != nil {
			got = PackageIdentity(PlatformWindows, p.Install.Driver, p.Install.Ref)
		}
		if got != tc.want || m.InWinget() != tc.inWinget {
			t.Errorf("%s: Windows gets %q and InWinget is %v, want %q and %v", tc.name, got, m.InWinget(), tc.want, tc.inWinget)
		}
	}
}
