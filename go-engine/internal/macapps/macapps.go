// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package macapps reads which apps lie in a folder of a Mac.
//
// Anybody can have made an app, so its files are input from a stranger. The package starts no
// app and leaves the folder of an app through no link.
package macapps

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
)

const (
	maxPlistBytes = 1 << 20
	maxEntries    = 4096
)

var errEntries = errors.New("the folder holds more than is read")

// App is what an app says about itself. Any app can claim any name and any BundleID.
type App struct {
	Name     string // for a person, never empty
	BundleID string // empty when the app has none of the usual form
	Version  string
	Path     string
	Place    string // Path below the folder of apps for a person, without the end .app
	IconFile string // as written, so it is no safe path
	AppStore bool   // a receipt of the App Store lies in it
	Linked   bool   // Path is a link
}

// systemVolume holds what belongs to macOS itself. The volume with the files of the person is below it as well.
var systemVolume, dataVolume = "/System/", "/System/Volumes/Data/"

// packageFolders are where Nix and Homebrew keep what they install. A link there is the app of a package.
var packageFolders = []string{"/nix/store/", "/Cellar/"}

// Scan gives the apps in a folder and in the folders directly inside it, in the order of their paths, and the
// paths of the apps and folders there that it could not read. A link to an app counts as the app, as it does for
// macOS. A folder that is not there has none. With an error it gives the apps that it found before.
//
// It leaves out what is no app that a person chose: parts of macOS, uninstallers, the web apps of a browser, and
// the links to the apps of a package.
func Scan(folder string) (apps []App, unread []string, failed error) {
	root, err := os.OpenRoot(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()

	left := maxEntries
	places := []string{"."}
	for i := 0; i < len(places) && failed == nil; i++ {
		entries, err := list(root, places[i], left)
		if len(entries) > left {
			entries, failed = entries[:left], errEntries
		} else if err != nil && i == 0 {
			failed = err
		} else if err != nil {
			unread = append(unread, filepath.Join(folder, places[i]))
		}
		left -= len(entries)
		for _, entry := range entries {
			name := filepath.Join(places[i], entry.Name())
			linked := entry.Type()&fs.ModeSymlink != 0
			switch {
			case strings.EqualFold(filepath.Ext(name), ".app") && (entry.IsDir() || linked):
				path := filepath.Join(folder, name)
				if linked && isFile(path) || linked && isOfOthers(path) || isUninstaller(name) {
					continue
				}
				app, err := read(root, name, linked)
				switch {
				case err != nil:
					unread = append(unread, path)
				case !app.web && !strings.EqualFold(app.BundleID, "com.apple.Safari"): // the one part of macOS that can lie here
					app.Path, app.Place = path, firstLine(strings.TrimSuffix(filepath.ToSlash(name), filepath.Ext(name)), app.Name)
					app.Linked = linked
					apps = append(apps, app.App)
				}
			case i == 0 && entry.IsDir():
				places = append(places, name)
			}
		}
	}
	slices.SortFunc(apps, func(a, b App) int { return strings.Compare(a.Path, b.Path) })
	return apps, unread, failed
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// isOfOthers says that a link leads to the volume of macOS itself or to an app of a package.
func isOfOthers(link string) bool {
	target, err := filepath.EvalSymlinks(link)
	return err == nil && (strings.HasPrefix(target, systemVolume) && !strings.HasPrefix(target, dataVolume) ||
		slices.ContainsFunc(packageFolders, func(folder string) bool { return strings.Contains(filepath.ToSlash(target), folder) }))
}

// isUninstaller knows an uninstaller by its file name. At the end of a name the word counts only in the folder
// of a maker: an app that removes others can end with it too.
func isUninstaller(name string) bool {
	folder, file := filepath.Split(name)
	words := strings.Fields(strings.ToLower(strings.TrimSuffix(file, filepath.Ext(file))))
	is := func(word string) bool { return word == "uninstall" || word == "uninstaller" }
	return len(words) > 0 && (words[0] == "uninstall" || is(words[len(words)-1]) && (folder != "" || len(words) == 1))
}

// list gives one entry more than the limit when there are more.
func list(root *os.Root, name string, limit int) ([]fs.DirEntry, error) {
	folder, err := root.OpenFile(name, readFlags, 0)
	if err != nil {
		return nil, err
	}
	defer folder.Close()
	entries, err := folder.ReadDir(limit + 1)
	if err == io.EOF {
		err = nil
	}
	return entries, err
}

// readApp is an app with what only Scan asks about it.
type readApp struct {
	App
	web bool // a browser made it for a web page
}

func read(root *os.Root, name string, linked bool) (app readApp, err error) {
	open := root.OpenRoot
	if linked { // it can lead anywhere, such as to another disk
		open, name = os.OpenRoot, filepath.Join(root.Name(), name)
	}
	inside, err := open(name)
	if err != nil {
		return app, err
	}
	defer inside.Close()
	data, err := readFile(inside, "Contents/Info.plist")
	if errors.Is(err, fs.ErrNotExist) {
		data, err = readPhoneApp(inside)
	}
	if err != nil {
		return app, err
	}
	const (
		displayName, bundleName  = "CFBundleDisplayName", "CFBundleName"
		identifier, icon         = "CFBundleIdentifier", "CFBundleIconFile"
		shortVersion, anyVersion = "CFBundleShortVersionString", "CFBundleVersion"
		webApp                   = "CrAppModeShortcutID" // of every browser that is made from Chromium
	)
	values, err := readPlist(data, displayName, bundleName, identifier, icon, shortVersion, anyVersion, webApp)
	if err != nil {
		return app, err
	}
	base := filepath.Base(name)
	app.App = App{
		Name:     firstLine(values[displayName], values[bundleName], strings.TrimSuffix(base, filepath.Ext(base)), base),
		Version:  firstLine(values[shortVersion], values[anyVersion]),
		IconFile: values[icon],
	}
	if app.Name == "" {
		return app, errPlist
	}
	if id := values[identifier]; plainID(id) {
		app.BundleID = id
	}
	app.web = values[webApp] != "" || strings.HasPrefix(strings.ToLower(app.BundleID), "com.apple.safari.webapp.")
	receipt, err := inside.Stat("Contents/_MASReceipt/receipt")
	app.AppStore = err == nil && receipt.Mode().IsRegular()
	return app, nil
}

// readPhoneApp gives the Info.plist of an app for the iPhone or iPad. macOS keeps such an app as it is in a
// folder of its own inside the one that a person sees.
func readPhoneApp(inside *os.Root) ([]byte, error) {
	entries, err := list(inside, "Wrapper", maxEntries)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if entry.IsDir() && strings.EqualFold(filepath.Ext(entry.Name()), ".app") {
			return readFile(inside, filepath.Join("Wrapper", entry.Name(), "Info.plist"))
		}
	}
	return nil, fs.ErrNotExist
}

func readFile(root *os.Root, name string) ([]byte, error) {
	file, err := root.OpenFile(name, readFlags, 0)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errPlist
	}
	// The size can grow after Stat, so the reading has the limit.
	data, err := io.ReadAll(io.LimitReader(file, maxPlistBytes+1))
	if err == nil && len(data) > maxPlistBytes {
		err = errPlist
	}
	return data, err
}

// firstLine gives the first value that has something to show, as one line. Real names hold marks for the
// direction of writing, which a hostile one can use to look like another, so it leaves them out.
func firstLine(values ...string) string {
	for _, value := range values {
		value = strings.Map(func(r rune) rune {
			switch {
			case unicode.IsSpace(r):
				return ' '
			case !unicode.IsPrint(r) || r == unicode.ReplacementChar:
				return -1
			}
			return r
		}, value)
		if value = strings.Join(strings.Fields(value), " "); value != "" {
			return value
		}
	}
	return ""
}

// plainID reports the form that Apple asks of a bundle identifier, and the underscore that real ones have.
func plainID(id string) bool {
	return id != "" && !strings.ContainsFunc(id, func(r rune) bool {
		return r != '.' && r != '-' && r != '_' && (r > unicode.MaxASCII || !unicode.IsLetter(r) && !unicode.IsDigit(r))
	})
}
