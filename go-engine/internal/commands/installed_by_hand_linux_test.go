package commands

import (
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
	"github.com/Artexis10/endstate/go-engine/internal/driver"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// A save from Windows can name a program only by its uninstall entry. The package of its module
// then finds the Linux version or the replacements, as for a program with a package.
func TestAnAppInstalledByHandFindsItsWayToLinux(t *testing.T) {
	catalog := readableCatalog(t)
	named := []string{"FileZilla Client 3.60.2", "Zotero 6", "RustDesk", "Equalizer APO", "Keypirinha 2.27", "Example Notes 4"}
	var listed []arp.Entry
	for _, name := range named {
		listed = append(listed, listedAs(name))
	}
	saved := oldComputer(t, catalog, listed)
	saved.CaptureOS = modules.PlatformWindows
	idOf := func(name string) string {
		for _, app := range saved.Apps {
			if app.DisplayName == name {
				return app.ID
			}
		}
		t.Fatalf("the save has no %s: %+v", name, saved.Apps)
		return ""
	}
	onEmptyComputer(t, catalog, func(pc *emptyComputer) {
		plan := pc.plan(PlanFlags{Manifest: pc.write("saved.jsonc", saved), Target: "linux"})
		rows := map[string]handRow{}
		for _, name := range named {
			rows[name] = one(t, plan, idOf(name))
		}
		for name, ref := range map[string]string{"FileZilla Client 3.60.2": "org.filezillaproject.Filezilla", "Zotero 6": "org.zotero.Zotero"} {
			if row := rows[name]; row.Status != "to_install" || row.Driver != "flatpak" || row.Ref != ref {
				t.Errorf("%s: %+v", name, row)
			}
		}
		if row := rows["RustDesk"]; row.Status != driver.StatusSkipped || row.Mapping == nil || row.Mapping.Reason != "consent_required" {
			t.Errorf("RustDesk: %+v", row)
		}
		if row := rows["Equalizer APO"]; row.Status != driver.StatusSkipped || row.Mapping == nil || row.Mapping.SourceID != "chocolatey:equalizerapo" { // its replacements are listed under it
			t.Errorf("Equalizer APO: %+v %+v", row, row.Mapping)
		}
		if row := rows["Example Notes 4"]; row.Status != driver.StatusSkipped || row.Mapping == nil || row.Mapping.Reason != modules.ReasonNoPackageIdentity {
			t.Errorf("an unknown program: %+v", row)
		}

		// What the save leaves out does not come back under its uninstall entry.
		out := saved
		out.LeftOut = []manifest.LeftOutApp{{Source: "winget", Ref: "DigitalScholar.Zotero", Name: "Zotero"}}
		row := one(t, pc.plan(PlanFlags{Manifest: pc.write("left-out.jsonc", out), Target: "linux"}), idOf("Zotero 6"))
		if row.Status != driver.StatusSkipped || row.Mapping == nil || !strings.Contains(row.Mapping.Note, "leaves out") {
			t.Errorf("an app that the save leaves out: %+v %+v", row, row.Mapping)
		}
	})
}

// apply and verify of a Linux computer go the same way, and a person's own manual app stays manual.
func TestTheWayToLinuxNeedsTheWholeCatalogue(t *testing.T) {
	catalog := readableCatalog(t)
	print := func(name string) *manifest.InstallFingerprint { return &manifest.InstallFingerprint{Key: name} }
	for _, test := range []struct {
		from, want string
		app        manifest.App
	}{
		{"windows", "chocolatey:filezilla", manifest.App{ID: "a", DisplayName: "FileZilla", Fingerprint: print("FileZilla Client")}},
		{"windows", "", manifest.App{ID: "a", DisplayName: "FileZilla", Fingerprint: print("FileZilla Client"), Manual: &manifest.ManualApp{VerifyPath: "x"}}},
		{"windows", "", manifest.App{ID: "a", DisplayName: "FileZilla"}},
		{"darwin", "", manifest.App{ID: "a", DisplayName: "FileZilla", Fingerprint: print("FileZilla Client")}},
	} {
		mf := &manifest.Manifest{Version: 1, CaptureOS: test.from, Apps: []manifest.App{test.app}}
		projectTransfer(mf, "linux")
		addModuleRows(mf, catalog, nil, "", "linux")
		if got := mf.Apps[0].OwnPackage; got != test.want {
			t.Errorf("from %s, %+v: %q, want %q", test.from, test.app, got, test.want)
		}
	}
}

// Most modules name no package to install on Windows and recognise their app by one. That package
// is enough on the way to Linux, and changes nothing on Windows.
func TestTheOnlyPackageOfAModuleNamesTheAppOnLinux(t *testing.T) {
	catalog := readableCatalog(t)
	placed := func(from, goos, name string) manifest.App {
		mf := &manifest.Manifest{Version: 1, CaptureOS: from, Apps: []manifest.App{{ID: "example", DisplayName: name, Fingerprint: &manifest.InstallFingerprint{Key: "Example"}}}}
		projectTransfer(mf, goos)
		addModuleRows(mf, catalog, nil, "", goos)
		return mf.Apps[0]
	}
	reached := 0
	for id, m := range catalog {
		if !strings.HasPrefix(id, "apps.") || m.WindowsPackage() == "" {
			continue
		}
		app := placed("windows", "linux", m.DisplayName)
		if app.OwnPackage == "" {
			continue // several modules fit the name
		}
		if app.OwnPackage != m.WindowsPackage() {
			t.Errorf("%s is placed as %s, want %s", m.DisplayName, app.OwnPackage, m.WindowsPackage())
		}
		reached++
		if app := placed("windows", "windows", m.DisplayName); app.OwnPackage != m.OwnWindowsPackage() {
			t.Errorf("%s gets %q on Windows", m.DisplayName, app.OwnPackage)
		}
	}
	if reached < 200 {
		t.Errorf("only %d modules find their app by its name", reached)
	}
	for name, want := range map[string]string{
		"VLC media player": "winget:VideoLAN.VLC", "Krita (x64) 5.2.2": "winget:KDE.Krita",
		"VLC media player skin pack": "", "Firefox Developer Edition": "",
	} {
		if got := placed("windows", "linux", name).OwnPackage; got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}
