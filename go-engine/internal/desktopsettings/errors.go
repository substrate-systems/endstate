// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package desktopsettings

import "errors"

// Reason says why a desktop adapter refused. Each value appears in error text
// so an operator can act on it; callers branch on the package sentinels.
type Reason string

const (
	ReasonRuntimeUnavailable  Reason = "desktop_runtime_unavailable"
	ReasonSchemaUnavailable   Reason = "desktop_schema_unavailable"
	ReasonProfileUnsupported  Reason = "desktop_profile_unsupported"
	ReasonScopeUnproven       Reason = "desktop_scope_unproven"
	ReasonDatabaseUnavailable Reason = "desktop_database_unavailable"
	ReasonValueUnsupported    Reason = "desktop_value_unsupported"
)

// ErrWrite says that a backend was asked to save a value and failed. It is no
// refusal: the tool or the desktop answered with a failure of its own.
var ErrWrite = errors.New("the write failed")

// ErrNoSession is the cause of a refusal when the desktop that owns the target
// does not run for this user. Such a host has no value to read, which is not a
// failure of an ordinary capture.
var ErrNoSession = errors.New("the desktop session is not running")

// Error is a refusal that never mutated the desktop. It matches ErrUnsupported
// for a stored value outside the contract and ErrUnavailable for every other
// reason. Detail and Remediation name no home or runtime directory, which a result
// shows as written: a file under the home directory is written as "~/...".
type Error struct {
	Reason      Reason
	Detail      string
	Remediation string
	// Alternative is what a person can do instead of Remediation while nothing is
	// restored yet. It ends no pending undo, so an undo leaves it out.
	Alternative string
	Err         error
}

func (e *Error) Error() string {
	text := string(e.Reason) + ": " + e.Detail
	if e.Remediation != "" {
		text += " (" + e.Remediation
		if e.Alternative != "" {
			text += ", or " + e.Alternative
		}
		text += ")"
	}
	return text
}
func (e *Error) Unwrap() error { return e.Err }
func (e *Error) Is(target error) bool {
	if e.Reason == ReasonValueUnsupported {
		return target == ErrUnsupported
	}
	return target == ErrUnavailable
}

// Refuse starts a refusal; Because, Fix and Or attach its underlying cause, the
// operator's remedy and the alternative to it.
func Refuse(reason Reason, detail string) *Error { return &Error{Reason: reason, Detail: detail} }
func (e *Error) Because(err error) *Error {
	e.Err = err
	return e
}

// NoSession marks a refusal whose cause is that the desktop does not run.
func (e *Error) NoSession(err error) *Error { return e.Because(errors.Join(ErrNoSession, err)) }
func (e *Error) Fix(remediation string) *Error {
	e.Remediation = remediation
	return e
}

func (e *Error) Or(alternative string) *Error {
	e.Alternative = alternative
	return e
}
