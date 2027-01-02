// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/durable"
)

// Place is a usual folder of a person.
type Place struct {
	ID     string // documents, pictures and so on
	Folder string // its name on the disk
	Path   string // where the system keeps it; "" when it has none
}

type usualPlace struct{ id, folder, mac string }

// usualPlaces are the folders that every computer has, with the name on the disk and the name
// in the home folder where the system reports none.
var usualPlaces = []usualPlace{
	{"desktop", "Desktop", "Desktop"},
	{"documents", "Documents", "Documents"},
	{"pictures", "Pictures", "Pictures"},
	{"music", "Music", "Music"},
	{"videos", "Videos", "Movies"},
	{"downloads", "Downloads", "Downloads"},
}

// addedID and addedFolder stand for the folders that the person added.
const (
	addedID     = "added"
	addedFolder = "Other folders"
)

// PlaceIDs are the values that select places.
func PlaceIDs() []string {
	ids := make([]string, 0, len(usualPlaces)+1)
	for _, p := range usualPlaces {
		ids = append(ids, p.id)
	}
	return append(ids, addedID)
}

// CloudFolder is a folder that a cloud service keeps the same elsewhere.
type CloudFolder struct{ Service, Path string }

// MailStore is where a mail program keeps its mail.
type MailStore struct {
	Program, Path string
	Step          string // a code for how the program exports its mail
}

// Computer is what the engine knows about the computer that it runs on. A test makes its own,
// so that it never looks at a real folder or disk.
type Computer struct {
	System  string // windows, linux, darwin
	Name    string
	Account string
	Home    string
	Places  []Place
	// SystemFolder is the top of the disk with the system, and SystemOwn the names there that
	// belong to the system.
	SystemFolder string
	SystemOwn    []string
	Shared       string
	Mail         []MailStore
	Clouds       []CloudFolder
	StateDir     string
	Disks        func() ([]Disk, error)
	NotOpen      func() []ClosedDisk // nil where the system does not say it
	// Mounts gives the folders on which the system can mount a volume, and those on which one is
	// mounted now. Nil where a volume that is off leaves no folder behind.
	Mounts func() (known, now []string)

	now func() time.Time
	// readBack opens a file on a disk past the memory of the system, and says whether it could.
	readBack func(path string) (io.ReadCloser, bool, error)
	// canCheck says that such a reading is possible at all below a folder.
	canCheck func(folder string) bool
	// connection names the time since the disk was connected; see connectionOf.
	connection func(folder string) string
	// start names the time since this computer started; see computerStart.
	start   func() string
	cloudy  func(path string, info os.FileInfo) bool // for a test; nil asks the system
	fromWeb func(path string) bool
	markWeb func(path string) error
	// publish and rename give a finished file its name, and never replace another one.
	publish func(temporary, target string) (durable.State, error)
	rename  func(from, to string) error
}

func (c *Computer) giveName(temporary, target string) (durable.State, error) {
	if c.publish != nil {
		return c.publish(temporary, target)
	}
	return durable.PublishNoReplace(temporary, target)
}

func (c *Computer) move(from, to string) error {
	if c.rename != nil {
		return c.rename(from, to)
	}
	return durable.RenameNoReplace(from, to)
}

func (c *Computer) time() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

func (c *Computer) openPastMemory(path string) (io.ReadCloser, bool, error) {
	if c.readBack != nil {
		return c.readBack(path)
	}
	return openPastMemory(path)
}

func (c *Computer) tellsPastMemory(folder string) bool {
	if c.canCheck != nil {
		return c.canCheck(folder)
	}
	return tellsPastMemory(folder)
}

func (c *Computer) connectionOf(folder string) string {
	if c.connection != nil {
		return c.connection(folder)
	}
	return connectionOf(folder)
}

func (c *Computer) startedAs() string {
	if c.start != nil {
		return c.start()
	}
	return computerStart()
}

func (c *Computer) hasInternetMark(path string) bool {
	if c.fromWeb != nil {
		return c.fromWeb(path)
	}
	return hasInternetMark(path)
}

func (c *Computer) setInternetMark(path string) error {
	if c.markWeb != nil {
		return c.markWeb(path)
	}
	return setInternetMark(path)
}

// ThisComputer describes the computer that the engine runs on.
func ThisComputer(stateDir string) (*Computer, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	name, _ := os.Hostname()
	c := &Computer{System: systemName, Name: name, Account: accountName(), Home: home, StateDir: stateDir, Disks: listDisks}
	describe(c)
	if c.Name == "" {
		c.Name = "Computer"
	}
	for _, usual := range usualPlaces {
		c.Places = append(c.Places, Place{ID: usual.id, Folder: usual.folder, Path: c.usualPath(usual.id, usual.folder, usual.mac)})
	}
	return c, nil
}

// usualPath asks the system for a place. A system can point a place that is turned off to the
// home folder; that would make every program setting in it a document.
func (c *Computer) usualPath(id, folder, mac string) string {
	path := reportedPlace(c, id)
	if path == "" || !filepath.IsAbs(path) || within(path, c.Home) {
		if c.System == "darwin" {
			folder = mac
		}
		path = filepath.Join(c.Home, folder)
	}
	return filepath.Clean(path)
}

// userDirs reads the folders in ~/.config/user-dirs.dirs, which desktops on Linux keep.
func userDirs(content, home string) map[string]string {
	names := map[string]string{"XDG_DESKTOP_DIR": "desktop", "XDG_DOCUMENTS_DIR": "documents", "XDG_PICTURES_DIR": "pictures",
		"XDG_MUSIC_DIR": "music", "XDG_VIDEOS_DIR": "videos", "XDG_DOWNLOAD_DIR": "downloads"}
	found := map[string]string{}
	lines := bufio.NewScanner(strings.NewReader(content))
	for lines.Scan() {
		key, value, ok := strings.Cut(strings.TrimSpace(lines.Text()), "=")
		if id := names[key]; ok && id != "" {
			value = strings.Trim(value, `"`)
			if rest, below := strings.CutPrefix(value, "$HOME"); below {
				value = home + rest
			}
			if filepath.IsAbs(value) {
				found[id] = filepath.Clean(strings.ReplaceAll(value, `\"`, `"`))
			}
		}
	}
	return found
}

// dropboxFolders reads the file in which Dropbox says where its folders are.
func dropboxFolders(infoFile string) []CloudFolder {
	file, err := os.Open(infoFile)
	if err != nil {
		return nil
	}
	defer file.Close()
	var accounts map[string]struct {
		Path string `json:"path"`
	}
	if json.NewDecoder(io.LimitReader(file, 1<<20)).Decode(&accounts) != nil {
		return nil
	}
	var folders []CloudFolder
	for _, account := range accounts {
		if filepath.IsAbs(account.Path) {
			folders = append(folders, CloudFolder{Service: "Dropbox", Path: filepath.Clean(account.Path)})
		}
	}
	return folders
}

// cloudService names the service that manages path, or gives "".
func (c *Computer) cloudService(path string) string {
	resolved := resolvedPath(path)
	for _, cloud := range c.Clouds {
		if within(cloud.Path, path) || within(resolvedPath(cloud.Path), resolved) {
			return cloud.Service
		}
	}
	return ""
}

// resolvedPath follows the links in the part of path that exists.
func resolvedPath(path string) string {
	rest := ""
	for current := path; ; {
		if resolved, err := filepath.EvalSymlinks(current); err == nil {
			return filepath.Join(resolved, rest)
		}
		parent := filepath.Dir(current)
		if parent == current {
			return path
		}
		rest = filepath.Join(filepath.Base(current), rest)
		current = parent
	}
}
