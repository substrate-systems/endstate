// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package safepath

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

const maxLinks = 255 // as filepath.EvalSymlinks

// LeadsToShare gives the place on a network share that path leads to, or "" when nothing on
// the way to it is on another computer. path is absolute, below dir, or without dir below
// the working directory, and can be written in any way. A share that dir itself lies on is
// none, because dir was read there. It opens nothing on a share.
//
// A relative path below dir is looked for as filepath.Join gives it. Any other one counts as it is written
// and as the clean path, so the caller can open either. An error says that nobody can tell where one of them leads.
//
// Everything that looks behind a path of a setup without being asked to asks this first.
func LeadsToShare(dir, path string) (string, error) {
	place, own, err := FollowLinks(dir, path)
	if share := NetworkShare(place); err == nil && share != "" && share != own {
		return place, nil
	}
	if runtime.GOOS == "windows" || dir != "" && !filepath.IsAbs(path) || !slices.Contains(pathNames(path), "..") {
		return "", err
	}
	// The path above is the clean one. The system follows a link before it takes the ".." behind it.
	if !filepath.IsAbs(path) {
		folder, wrong := os.Getwd()
		if wrong != nil {
			return "", wrong
		}
		path = folder + "/" + path
	}
	place, wrong := follow("/", pathNames(path), own)
	if share := NetworkShare(place); wrong == nil && share != "" && share != own {
		return place, nil
	}
	if wrong != nil && (err == nil || errors.Is(err, fs.ErrPermission)) {
		err = wrong // a caller can know what no permission means, so the other error comes first
	}
	return "", err
}

// FollowLinks gives the place that path leads to when each link on the way is followed,
// junctions of Windows included, and the share that dir lies on. path is as in LeadsToShare.
//
// It reads only the links. When path or one of them names a share other than own, it stops
// and gives the place there, so it contacts no other server. The answer also names a place
// where nothing is.
func FollowLinks(dir, path string) (place, own string, err error) {
	if rest, ok := strings.CutPrefix(path, `\??\`); ok && runtime.GOOS == "windows" {
		path = `\\?\` + rest // one place for Windows, and only this form can be opened by name below
	}
	if dir == "" && !filepath.IsAbs(path) && NetworkShare(path) == "" {
		if path, err = filepath.Abs(path); err != nil {
			return "", "", err
		}
		dir = "." // as the system reads a path without a folder
	}
	var folder, root string
	if dir != "" {
		if folder, err = filepath.Abs(dir); err != nil {
			return "", "", err
		}
		own = NetworkShare(dir)
		if own == "" {
			own = NetworkShare(folder)
		}
		if root, err = filepath.EvalSymlinks(folder); err != nil {
			root = "" // the walk from the top finds out why
		} else if own == "" {
			own = NetworkShare(root)
		}
	}
	if share := NetworkShare(path); share != "" && share != own {
		return path, own, nil
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(folder, path)
	}
	// From here on the names are those that the system opens. Windows changes what is
	// written: it takes a dot from the end of a name, and knows names of devices.
	if path, err = filepath.Abs(path); err != nil {
		return "", own, err
	}
	if share := NetworkShare(path); share != "" && share != own {
		return path, own, nil
	}
	rest := strings.TrimPrefix(path, filepath.VolumeName(path))
	if below, err := filepath.Rel(folder, path); root != "" && err == nil && filepath.IsLocal(below) {
		rest = below
	} else {
		root = filepath.VolumeName(path) + string(filepath.Separator)
	}
	place, err = follow(root, pathNames(rest), own)
	return place, own, err
}

// follow is FollowLinks for the names rest below place, which has no links.
func follow(place string, rest []string, own string) (string, error) {
	for links := 0; len(rest) > 0; {
		name := rest[0]
		rest = rest[1:]
		if runtime.GOOS == "windows" {
			name, _, _ = strings.Cut(name, ":") // the rest names a stream of the same file
		}
		switch name {
		case "", ".":
			continue
		case "..":
			place = filepath.Dir(place)
			continue
		}
		next := filepath.Join(place, name)
		if share := NetworkShare(next); share != "" && share != own {
			return withNames(next, rest), nil
		}
		info, err := os.Lstat(literalPath(next))
		if errors.Is(err, fs.ErrNotExist) {
			return withNames(next, rest), nil
		}
		if err != nil {
			return "", err
		}
		text := ""
		if IsLinkOrReparse(info) {
			if text, err = linkText(next); err != nil {
				return "", err
			}
		}
		if text == "" {
			if place = next; !info.IsDir() {
				return withNames(place, rest), nil // a file has nothing below it
			}
			continue
		}
		if links++; links > maxLinks {
			return "", fmt.Errorf("too many links on the way to %s", withNames(next, rest))
		}
		if share := NetworkShare(text); share != "" && share != own {
			return withNames(text, rest), nil
		}
		text = filepath.FromSlash(text)
		volume := filepath.VolumeName(text)
		switch {
		case volume != "" && !filepath.IsAbs(text):
			return "", fmt.Errorf("the link %s names no place", next)
		case volume != "" || os.IsPathSeparator(text[0]):
			if volume == "" {
				volume = filepath.VolumeName(place)
			}
			place, text = volume+string(filepath.Separator), text[len(filepath.VolumeName(text)):]
		}
		if runtime.GOOS == "windows" {
			// Windows takes ".." out of the text before it follows a link in it.
			text = filepath.Join(place, text)
			place = filepath.VolumeName(text) + string(filepath.Separator)
			text = text[len(filepath.VolumeName(text)):]
		}
		rest = append(pathNames(text), rest...)
	}
	return place, nil
}

func pathNames(path string) []string { return strings.Split(path, string(filepath.Separator)) }

// withNames appends names to a path as text. It keeps the two separators at the start of a
// network path, which filepath.Join takes away outside Windows.
func withNames(path string, names []string) string {
	if len(names) == 0 {
		return path
	}
	return strings.TrimRight(path, `/\`) + string(filepath.Separator) + filepath.Join(names...)
}
