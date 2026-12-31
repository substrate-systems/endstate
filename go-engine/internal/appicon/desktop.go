// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package appicon

import (
	"bufio"
	"io"
	"path"
	"path/filepath"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/config"
)

// dataFolders are the usual folders of a Linux computer that hold the entries and icons of its apps, that
// of the person first.
func dataFolders() (folders []string) {
	if own, err := config.ResolveHostEnginePath("${xdg.data}"); err == nil {
		folders = append(folders, own)
	}
	return append(folders, "/usr/local/share", "/usr/share")
}

// FromDesktopEntry gives the icon of an installed Linux app by the name of its package.
func FromDesktopEntry(name string) ([]byte, error) { return desktopIcon(dataFolders(), name) }

func desktopIcon(folders []string, name string) ([]byte, error) {
	if !plainFileName(name) {
		return nil, errKind
	}
	for _, folder := range folders {
		file := entryNamed(folder, name)
		if file == "" {
			continue
		}
		icon := valueOfEntry(folder, "applications/"+file, "Icon")
		if path.IsAbs(icon) {
			f, err := openLocal(icon)
			if err != nil {
				return nil, err
			}
			defer f.Close()
			return readOpen(f, 0)
		}
		for _, place := range folders { // an entry of the person can use an icon of the system
			if data, err := namedIcon(place, "", icon); err == nil {
				return data, nil
			}
		}
	}
	return nil, errKind
}

// entryNamed is the desktop entry with the name of a package, else the only one whose last part is that
// name, as in org.example.Notes.desktop.
func entryNamed(folder, name string) (found string) {
	for _, file := range namesIn(filepath.Join(folder, "applications")) {
		stem, ok := strings.CutSuffix(file.Name(), ".desktop")
		if !ok {
			continue
		}
		if strings.EqualFold(stem, name) {
			return file.Name()
		}
		if strings.EqualFold(stem[strings.LastIndexByte(stem, '.')+1:], name) {
			if found != "" {
				return ""
			}
			found = file.Name()
		}
	}
	return found
}

// valueOfEntry is the value of key in the main part of a desktop entry.
func valueOfEntry(root, name, key string) string {
	f, err := openInside(root, name)
	if err != nil {
		return ""
	}
	defer f.Close()
	main := false
	for lines := bufio.NewScanner(io.LimitReader(f, maxRead)); lines.Scan(); {
		line := strings.TrimSpace(lines.Text())
		if strings.HasPrefix(line, "[") {
			if main {
				return ""
			}
			main = line == "[Desktop Entry]"
		}
		if found, value, ok := strings.Cut(line, "="); main && ok && strings.TrimSpace(found) == key {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// namedIcon is the picture of an icon name below root, whose data folder is inside.
func namedIcon(root, inside, icon string) ([]byte, error) {
	if !plainFileName(icon) {
		return nil, errKind
	}
	for _, size := range iconSizes {
		if data, err := readInside(root, inside+"icons/hicolor/"+size+"/apps/"+icon+".png"); err == nil {
			return data, nil
		}
	}
	// The icon theme specification has this folder for icons that belong to no theme.
	return readInside(root, inside+"pixmaps/"+icon+".png")
}

func plainFileName(name string) bool {
	return name != "" && !strings.HasPrefix(name, ".") && !strings.ContainsAny(name, "/\\\x00")
}

// FromCatalogue gives the icon of an app that this Linux computer can install, from the lists of apps that
// its package managers keep here. name is the ID or the package name of the app.
func FromCatalogue(name string) ([]byte, error) {
	folders := dataFolders()
	return catalogueIcon([]string{filepath.Join(folders[0], "flatpak"), "/var/lib/flatpak"}, "/usr/share/swcatalog/icons", name)
}

func catalogueIcon(flatpaks []string, catalogue, name string) ([]byte, error) {
	if !plainFileName(name) {
		return nil, errKind
	}
	take := func(root, folder string) ([]byte, error) {
		for _, size := range []string{"128x128", "64x64"} {
			if data, err := readInside(root, folder+"/"+size+"/"+name+".png"); err == nil {
				return data, nil
			}
		}
		return nil, errKind
	}
	for _, root := range flatpaks {
		for _, remote := range namesIn(filepath.Join(root, "appstream")) {
			for _, system := range namesIn(filepath.Join(root, "appstream", remote.Name())) {
				if icon, err := take(root, "appstream/"+remote.Name()+"/"+system.Name()+"/active/icons"); err == nil {
					return icon, nil
				}
			}
		}
	}
	for _, origin := range namesIn(catalogue) {
		if icon, err := take(catalogue, origin.Name()); err == nil {
			return icon, nil
		}
	}
	return nil, errKind
}
