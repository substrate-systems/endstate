// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package driver

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Reasons why an installed app has no certain answer about an update.
const (
	// UpdateNotOffered means that no source has the package.
	UpdateNotOffered = "not_offered"
	// UpdateNoVersion means that the installed version is not known.
	UpdateNoVersion = "no_version"
	// UpdateByItself means that the package manager leaves the update to the app.
	UpdateByItself = "updates_itself"
	// UpdateOldList means that the package manager compared with a list that nobody fetched now.
	UpdateOldList = "list_not_refreshed"
	// UpdateRemoteFailed means that the remote of the app gave no answer, and other remotes did.
	UpdateRemoteFailed = "remote_failed"
)

// Reasons why a package manager gave no list of updates. ListUpdates returns exec.ErrNotFound
// when the package manager is not installed, and the error of the context when that ended first.
var (
	ErrUpdatesUnreadable         = errors.New("the answer of the package manager cannot be read")
	ErrUpdatesUnreachable        = errors.New("a source of packages does not answer")
	ErrUpdatesNeedAdministrator  = errors.New("the list of updates needs administrator rights")
	ErrUpdatesNeedPersonalAnswer = errors.New("the list of updates needs an answer of the person")
)

// UpdateLister is an optional interface of a package driver, like BatchDetector. It asks the
// package manager which updates it offers now. It installs nothing, does not update the package
// manager and asks the person nothing. An incomplete list never comes without an error. With
// IncompleteUpdates the rest of the list is certain, and with any other error there is no list.
type UpdateLister interface {
	ListUpdates(ctx context.Context) (UpdateList, error)
}

// IncompleteUpdates says that some remotes of a package manager gave no answer, or that a part of the
// list cannot be read. Err is the first reason.
type IncompleteUpdates struct {
	Remotes []string
	Err     error
}

func (e *IncompleteUpdates) Error() string { return e.Err.Error() }
func (e *IncompleteUpdates) Unwrap() error { return e.Err }

// UpdateList is the answer of one package manager.
type UpdateList struct {
	Updates    []Update
	NotChecked []NotChecked
}

// Update is one installed app for which the package manager offers an update.
type Update struct {
	Ref       string
	Name      string // what a person calls the app, and empty when the package manager does not say
	Version   string // the installed version
	Available string // empty when the package manager does not name it, or names the installed one
	Held      bool   // the person told the package manager to keep the app as it is
	// Listed is the uninstall entry of the app on Windows, as arp.Entry.LocalIdentifier has it.
	Listed string
}

// NotChecked is one installed app about which the package manager gives no certain answer.
type NotChecked struct {
	Ref    string
	Name   string // as in Update
	Reason string
}

// Offer adds an offered update. Without a known installed version nobody can prove the update, so
// the app then counts as not checked.
func (l *UpdateList) Offer(u Update) error {
	u.Name, u.Version, u.Available = readable(u.Name), readable(u.Version), readable(u.Available)
	if u.Version == "" {
		return l.Skip(NotChecked{Ref: u.Ref, Name: u.Name, Reason: UpdateNoVersion})
	}
	if u.Available == u.Version {
		u.Available = ""
	}
	if err := checkRef(u.Ref); err != nil {
		return err
	}
	l.Updates = append(l.Updates, u)
	return nil
}

// Skip adds an app without a certain answer.
func (l *UpdateList) Skip(app NotChecked) error {
	if err := checkRef(app.Ref); err != nil {
		return err
	}
	app.Name = readable(app.Name)
	l.NotChecked = append(l.NotChecked, app)
	return nil
}

// checkRef refuses a name that no package can have. The list is then not what it seems to be.
func checkRef(ref string) error {
	if !plainText(ref) || strings.ContainsRune(ref, ' ') {
		return fmt.Errorf("%w: a row has no usable package name", ErrUpdatesUnreadable)
	}
	return nil
}

// readable returns a name or a version, or nothing when a person could not read it.
func readable(text string) string {
	if text = strings.TrimSpace(text); !plainText(text) {
		return ""
	}
	return text
}

// plainText reports whether text from a package manager is short, complete and printable. An
// ellipsis or a broken character, also one that another program replaced, is the sign of a column that was cut.
func plainText(s string) bool {
	return s != "" && len(s) <= 255 && !strings.ContainsRune(s, utf8.RuneError) &&
		strings.IndexFunc(s, func(r rune) bool { return r == '…' || !unicode.IsPrint(r) }) < 0
}
