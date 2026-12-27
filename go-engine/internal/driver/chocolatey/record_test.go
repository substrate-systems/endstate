// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package chocolatey

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Artexis10/endstate/go-engine/internal/arp"
)

// snapshotOf is the text that Chocolatey writes: a byte order mark, attributes and
// CDATA that this reader does not need, and one key element for each entry.
func snapshotOf(entries ...[2]string) string {
	text := "\ufeff" + `<?xml version="1.0" encoding="utf-8"?>
<registrySnapshot xmlns:xsd="http://www.w3.org/2001/XMLSchema">
  <user>S-1-5-21-1</user>
  <keys>`
	for _, entry := range entries {
		text += `
    <key installerType="Msi" displayName="Example &amp; Co" displayVersion="1.2">
      <RegistryView>` + entry[0] + `</RegistryView>
      <KeyPath>` + entry[1] + `</KeyPath>
      <UninstallString><![CDATA["C:\Example\uninstall.exe" /S]]></UninstallString>
    </key>`
	}
	return text + "\n  </keys>\n</registrySnapshot>"
}

const uninstall = `\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\`

func TestEnumerateInstalledReadsTheUninstallEntriesOfAPackage(t *testing.T) {
	native := func(key string) string { return arp.LocalIdentifier(false, false, key) }
	for _, c := range []struct {
		name    string
		listed  string // of `choco list`
		folder  string // below .chocolatey, "" when there is no record
		files   map[string]string
		known   bool
		entries []string
	}{
		{"an entry", "example|1.2.0", "example.1.2.0",
			map[string]string{".registry": snapshotOf([2]string{"Registry64", "HKEY_LOCAL_MACHINE" + uninstall + "Example_is1"})}, true, []string{native("Example_is1")}},
		{"a 32-bit entry", "example|1.2.0", "example.1.2.0",
			map[string]string{".registry": snapshotOf([2]string{"Registry32", "HKEY_LOCAL_MACHINE" + uninstall + "Example"})}, true, []string{`ARP\Machine\X86\Example`}},
		{"a 32-bit entry with its full path", "example|1.2.0", "example.1.2.0",
			map[string]string{".registry": snapshotOf([2]string{"Registry64", `HKEY_LOCAL_MACHINE\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\Example`})}, true, []string{`ARP\Machine\X86\Example`}},
		{"a user entry", "example|1.2.0", "example.1.2.0",
			map[string]string{".registry": snapshotOf([2]string{"Registry32", "HKEY_CURRENT_USER" + uninstall + "Example"})}, true, []string{arp.LocalIdentifier(true, false, "Example")}},
		{"two entries", "example|1.2.0", "example.1.2.0",
			map[string]string{".registry": snapshotOf([2]string{"Registry64", "HKEY_LOCAL_MACHINE" + uninstall + "{A}"}, [2]string{"Registry64", "HKEY_LOCAL_MACHINE" + uninstall + "{B}"})}, true, []string{native("{A}"), native("{B}")}},
		{"duplicate entries", "example|1.2.0", "example.1.2.0",
			map[string]string{".registry": snapshotOf(
				[2]string{"Registry32", "HKEY_LOCAL_MACHINE" + uninstall + "Example"},
				[2]string{"Registry64", `HKEY_LOCAL_MACHINE\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\example`},
			)}, true, []string{`ARP\Machine\X86\Example`}},
		{"a lowercase 32-bit view", "example|1.2.0", "example.1.2.0",
			map[string]string{".registry": snapshotOf([2]string{"registry32", "HKEY_LOCAL_MACHINE" + uninstall + "Example"})}, true, []string{`ARP\Machine\X86\Example`}},
		{"a key that is no uninstall entry", "example|1.2.0", "example.1.2.0",
			map[string]string{".registry": snapshotOf([2]string{"Registry64", `HKEY_LOCAL_MACHINE\SOFTWARE\Example`}, [2]string{"Registry64", "HKEY_LOCAL_MACHINE" + uninstall + `Example\Part`})}, true, nil},
		{"a tool without an entry", "example|1.2.0", "example.1.2.0", map[string]string{".files": "<fileSnapshot />"}, true, nil},
		{"the record of an older Chocolatey", "Example|1.2.0", "example.1.2", map[string]string{}, true, nil},
		{"the record with a fourth part", "example|1.2.0-beta1", "example.1.2.0.0-beta1", map[string]string{}, true, nil},

		{"no record", "example|1.2.0", "", nil, false, nil},
		{"an empty version", "example|", "example.0.0.0", map[string]string{".registry": snapshotOf([2]string{"Registry64", "HKEY_LOCAL_MACHINE" + uninstall + "Example"})}, false, nil},
		{"a folder with no version", "example|0.0", "example.", map[string]string{".registry": snapshotOf([2]string{"Registry64", "HKEY_LOCAL_MACHINE" + uninstall + "Example"})}, false, nil},
		{"the record of another version", "example|1.2.0", "example.1.3.0", map[string]string{}, false, nil},
		{"the record of another build", "example|1.2.0", "example.1.2.0-beta1", map[string]string{}, false, nil},
		{"the record of another package", "example|1.2.0", "example.tool.1.2.0", map[string]string{}, false, nil},
		{"a broken file", "example|1.2.0", "example.1.2.0", map[string]string{".registry": strings.TrimSuffix(snapshotOf([2]string{"Registry64", "HKEY_LOCAL_MACHINE" + uninstall + "Example"}), "</registrySnapshot>")}, false, nil},
		{"an empty file", "example|1.2.0", "example.1.2.0", map[string]string{".registry": ""}, false, nil},
		{"another file", "example|1.2.0", "example.1.2.0", map[string]string{".registry": "<fileSnapshot />"}, false, nil},
		{"a file that Chocolatey could not read", "example|1.2.0", "example.1.2.0", map[string]string{".registry.bad": "x"}, false, nil},

		{"Chocolatey itself without a record", "chocolatey|2.4.1", "", nil, true, nil},
		{"Chocolatey itself with one", "chocolatey|2.4.1", "chocolatey.2.4.1", map[string]string{".registry": "x"}, true, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			folder := t.TempDir()
			if err := os.Mkdir(filepath.Join(folder, ".chocolatey"), 0o755); err != nil {
				t.Fatal(err)
			}
			for name, text := range c.files {
				record := filepath.Join(folder, ".chocolatey", c.folder)
				if err := os.MkdirAll(record, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(record, name), []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if c.folder != "" {
				if err := os.MkdirAll(filepath.Join(folder, ".chocolatey", c.folder), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			d := &ChocolateyDriver{Folder: folder, ExecCommand: scriptedCommand(map[string]scriptedResponse{
				"--version":           {stdout: "2.4.1\n"},
				"list --limit-output": {stdout: c.listed + "\n"},
			}, nil)}
			packages, err := d.EnumerateInstalled()
			if err != nil || len(packages) != 1 {
				t.Fatalf("EnumerateInstalled = %+v, %v", packages, err)
			}
			if got := packages[0]; got.InventoryRelationshipKnown != c.known || !reflect.DeepEqual(got.InventoryLocalIdentifiers, c.entries) {
				t.Fatalf("known %v with %q, want %v with %q", got.InventoryRelationshipKnown, got.InventoryLocalIdentifiers, c.known, c.entries)
			}
		})
	}
}

func TestTheFolderOfChocolatey(t *testing.T) {
	bin := filepath.Join("root", "chocolatey", "bin", "choco.exe")
	for _, c := range []struct{ variable, program, want string }{
		{"elsewhere", bin, "elsewhere"},
		{"", bin, filepath.Join("root", "chocolatey")},
		{"", filepath.Join("root", "chocolatey", "choco.exe"), filepath.Join("root", "chocolatey")},
		{"", "", ""},
	} {
		if got := chocolateyFolder(c.variable, c.program); got != c.want {
			t.Errorf("chocolateyFolder(%q, %q) = %q, want %q", c.variable, c.program, got, c.want)
		}
	}
}

func TestEnumerateInstalledReadsOneOfTwoRecordFolders(t *testing.T) {
	folder := t.TempDir()
	for _, name := range []string{"example.1.2", "example.1.2.0"} {
		record := filepath.Join(folder, ".chocolatey", name)
		if err := os.MkdirAll(record, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(record, ".registry"), []byte(snapshotOf([2]string{"Registry64", "HKEY_LOCAL_MACHINE" + uninstall + "Example"})), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	d := &ChocolateyDriver{Folder: folder, ExecCommand: scriptedCommand(map[string]scriptedResponse{
		"--version":           {stdout: "2.4.1\n"},
		"list --limit-output": {stdout: "example|1.2.0\n"},
	}, nil)}
	packages, err := d.EnumerateInstalled()
	if err != nil || len(packages) != 1 {
		t.Fatalf("EnumerateInstalled = %+v, %v", packages, err)
	}
	want := []string{arp.LocalIdentifier(false, false, "Example")}
	if got := packages[0]; !got.InventoryRelationshipKnown || !reflect.DeepEqual(got.InventoryLocalIdentifiers, want) {
		t.Fatalf("known %v with %q, want true with %q", got.InventoryRelationshipKnown, got.InventoryLocalIdentifiers, want)
	}
}
