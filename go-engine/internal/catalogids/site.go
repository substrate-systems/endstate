// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package catalogids

import (
	"net"
	"net/url"
	"strings"
)

// forges are hosts where each owner has a folder.
var forges = map[string]bool{
	"github.com": true, "gitlab.com": true, "codeberg.org": true, "bitbucket.org": true, "gitlab.gnome.org": true,
	"gitlab.freedesktop.org": true, "invent.kde.org": true, "git.sr.ht": true,
}

// countrySeconds are names in the second place of a domain that belong to the country: "example.co.uk".
// nosemgrep: ep-word-set-hint-go -- labels of a domain name, not free text
var countrySeconds = map[string]bool{"co": true, "com": true, "org": true, "net": true, "ac": true, "gov": true, "or": true, "ne": true}

// site is who an address belongs to: the domain, or the owner on a host with many of them. An address
// without a public name, such as one inside a network, belongs to nobody.
func site(address string) string {
	parsed, err := url.Parse(strings.TrimSpace(address))
	if err != nil || !strings.Contains(parsed.Hostname(), ".") || net.ParseIP(parsed.Hostname()) != nil {
		return ""
	}
	host := strings.TrimPrefix(strings.ToLower(parsed.Hostname()), "www.")
	folders := strings.FieldsFunc(strings.ToLower(parsed.Path), func(r rune) bool { return r == '/' })
	switch host {
	case "raw.githubusercontent.com":
		host = "github.com"
	case "api.github.com":
		host = "github.com"
		if len(folders) > 0 && folders[0] == "repos" {
			folders = folders[1:]
		}
	}
	if forges[host] {
		if len(folders) == 0 {
			return ""
		}
		return host + "/" + strings.TrimPrefix(folders[0], "~")
	}
	if owner, found := strings.CutSuffix(host, ".github.io"); found {
		return "github.com/" + owner
	}
	if owner, found := strings.CutSuffix(host, ".gitlab.io"); found {
		return "gitlab.com/" + owner
	}
	if base, found := strings.CutSuffix(host, ".sourceforge.net"); found || host == "sourceforge.net" {
		if len(folders) > 1 && (folders[0] == "projects" || folders[0] == "project" || folders[0] == "p") {
			return "sourceforge.net/" + folders[1]
		}
		if found && !strings.HasSuffix(base, "dl") && !strings.HasPrefix(base, "downloads") && !strings.HasPrefix(base, "prdownloads") {
			return "sourceforge.net/" + base
		}
		if len(folders) > 0 {
			return "sourceforge.net/" + folders[0]
		}
		return ""
	}
	labels := strings.Split(host, ".")
	keep := 2
	if len(labels) > 2 && len(labels[len(labels)-1]) == 2 && countrySeconds[labels[len(labels)-2]] {
		keep = 3
	}
	return strings.Join(labels[max(0, len(labels)-keep):], ".")
}
