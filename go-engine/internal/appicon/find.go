// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package appicon

import (
	"compress/gzip"
	"encoding/xml"
	"errors"
	"io"
	"io/fs"
	"slices"
	"strconv"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/realizer/nix"
)

// maxNames bounds the files in one icon folder of a Nix package, and maxMaker
// the bytes of a maker.
const maxNames, maxMaker = 256, 256

// iconSizes are the usual folders for one size, the best one for an answer of
// maxSide first. Smaller pictures are of no use on a screen.
var iconSizes = []string{"128x128", "192x192", "256x256", "512x512", "1024x1024", "96x96", "64x64", "48x48", "32x32"}

// FromDisplayIcon gives the icon that the value DisplayIcon in the uninstall
// list of Windows names. The value is a path, often in quotes, with variables,
// or with a comma and the number of an icon at its end.
func FromDisplayIcon(value string) ([]byte, error) {
	// No path can hold a quote, so it does not matter where one stands.
	file, index := strings.TrimSpace(strings.ReplaceAll(config.ExpandWindowsEnvVars(value), `"`, "")), 0
	if comma := strings.LastIndexByte(file, ','); comma >= 0 {
		if number, err := strconv.Atoi(strings.TrimSpace(file[comma+1:])); err == nil {
			file, index = strings.TrimSpace(file[:comma]), number
		}
	}
	return read(file, index)
}

// FromFlatpak gives the icon of an installed Flatpak app.
func FromFlatpak(id string) ([]byte, error) { return inFlatpak(id, flatpakIcon) }

// FlatpakMaker gives the developer of an installed Flatpak app.
func FlatpakMaker(id string) (string, error) { return inFlatpak(id, flatpakDeveloper) }

// inFlatpak looks in the installation of the user first, as Flatpak itself does.
func inFlatpak[T any](id string, find func(root, id string) (T, error)) (T, error) {
	if user, err := config.ResolveHostEnginePath("${xdg.data}/flatpak"); err == nil {
		if found, err := find(user, id); err == nil {
			return found, nil
		}
	}
	return find("/var/lib/flatpak", id)
}

func flatpakFolder(id string) string { return "app/" + id + "/current/active/" }

func flatpakIcon(root, id string) ([]byte, error) {
	for _, place := range [][2]string{
		{"files/share/app-info/icons/flatpak/", "/"},
		{"export/share/icons/hicolor/", "/apps/"},
	} {
		for _, size := range iconSizes {
			f, err := openInside(root, flatpakFolder(id)+place[0]+size+place[1]+id+".png")
			if err != nil {
				continue
			}
			defer f.Close()
			return readOpen(f, 0)
		}
	}
	return nil, errKind
}

type appStreamName struct {
	Language string `xml:"http://www.w3.org/XML/1998/namespace lang,attr"`
	Text     string `xml:",chardata"`
}

func flatpakDeveloper(root, id string) (string, error) {
	f, err := openInside(root, flatpakFolder(id)+"files/share/app-info/xmls/"+id+".xml.gz")
	if err != nil {
		return "", err
	}
	defer f.Close()
	unpacked, err := gzip.NewReader(io.LimitReader(f, maxRead))
	if err != nil {
		return "", err
	}
	var data struct {
		Names []appStreamName `xml:"component>developer>name"`
		Older []appStreamName `xml:"component>developer_name"` // until AppStream 1.0
	}
	if err := xml.NewDecoder(io.LimitReader(unpacked, maxRead)).Decode(&data); err != nil {
		return "", err
	}
	for _, name := range append(data.Names, data.Older...) {
		maker := strings.Join(strings.Fields(name.Text), " ")
		if name.Language == "" && maker != "" && len(maker) <= maxMaker {
			return maker, nil
		}
	}
	return "", errKind
}

// FromNix gives the icon of an installed Nix package from its store paths, one
// for each output.
func FromNix(storePaths []string) ([]byte, error) {
	for _, path := range storePaths {
		if icon, err := nixIcon(nix.StoreRoot, path); err == nil {
			return icon, nil
		}
	}
	return nil, errKind
}

// IsNixTool says that an installed Nix package has programs and no app: none of its store paths has a
// desktop entry or a folder with apps of macOS. What cannot be read is no proof.
func IsNixTool(storePaths []string) bool { return isNixTool(nix.StoreRoot, storePaths) }

func isNixTool(store string, storePaths []string) (programs bool) {
	for _, path := range storePaths {
		name, inside := strings.CutPrefix(path, store+"/")
		if !inside {
			return false
		}
		for _, folder := range []string{"/share/applications", "/Applications", "/bin"} {
			f, err := openInside(store, name+folder)
			switch {
			case err == nil:
				f.Close()
				if folder != "/bin" {
					return false
				}
				programs = true
			case !errors.Is(err, fs.ErrNotExist):
				return false
			}
		}
	}
	return programs
}

// nixIcon takes the PNG of a package when all sizes have one name. With more
// names, its only desktop entry says which one is the app.
func nixIcon(store, storePath string) ([]byte, error) {
	name, inside := strings.CutPrefix(storePath, store+"/")
	if !inside {
		return nil, errPlace
	}
	var icon, path string
	for _, size := range iconSizes {
		folder := name + "/share/icons/hicolor/" + size + "/apps"
		f, err := openInside(store, folder)
		if err != nil {
			continue
		}
		files, _ := f.Readdirnames(maxNames + 1)
		f.Close()
		if len(files) > maxNames {
			return nil, errSize
		}
		for _, file := range files {
			switch {
			case !strings.HasSuffix(file, ".png") || file == icon:
			case icon != "":
				return nixEntryIcon(store, name)
			default:
				icon, path = file, folder+"/"+file
			}
		}
	}
	if icon == "" {
		return nixEntryIcon(store, name)
	}
	return readInside(store, path)
}

func nixEntryIcon(store, name string) ([]byte, error) {
	entry := onlyEntry(store, name+"/share/applications")
	if entry == "" {
		return nil, errKind
	}
	icon := valueOfEntry(store, entry, "Icon")
	if inside, ok := strings.CutPrefix(icon, store+"/"); ok {
		return readInside(store, inside)
	}
	return namedIcon(store, name+"/share/", icon)
}

// onlyEntry is the desktop entry in a folder below root when it has one and no more.
func onlyEntry(root, folder string) string {
	f, err := openInside(root, folder)
	if err != nil {
		return ""
	}
	files, _ := f.Readdirnames(maxNames)
	f.Close()
	files = slices.DeleteFunc(files, func(file string) bool { return !strings.HasSuffix(file, ".desktop") })
	if len(files) != 1 {
		return ""
	}
	return folder + "/" + files[0]
}

func readInside(root, name string) ([]byte, error) {
	f, err := openInside(root, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readOpen(f, 0)
}
