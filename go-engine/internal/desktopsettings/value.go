// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package desktopsettings defines the typed, injected desktop boundary. Native
// availability and target authority belong to its callers.
package desktopsettings

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// MaxPayloadBytes is the portable desktop payload limit fixed by the contract.
const MaxPayloadBytes = 1024

var ErrUnavailable = errors.New("desktop settings boundary is unavailable")
var ErrConflict = errors.New("desktop settings ownership conflict")

// ErrUnsupported reports stored state outside the contract's value types. It is
// never absence, so apply and revert refuse it instead of overwriting it.
var ErrUnsupported = errors.New("desktop settings value is unsupported")

// UserDatabaseCoordinate names the dconf user database that backs every GSettings
// target. The backend reads it, and collision checks treat it as claimed by any
// GSettings target.
const UserDatabaseCoordinate = "${xdg.config}/dconf/user"

// ConfigCoordinate is the configuration root that holds every KConfig file.
const ConfigCoordinate = "${xdg.config}"

// Integer values are signed 32-bit, KConfig's own integer width.
const (
	MinInteger = math.MinInt32
	MaxInteger = math.MaxInt32
)

// Target is trusted generation metadata with exactly one family. A GSettings
// target sets Schema and Path (the backing directory); Schema authorizes the
// typed access but does not distinguish owners of the same key. A KConfig
// target sets File (one name under the configuration root) and Group. An
// integer KConfig target also sets Min and Max, the range of a desired value.
// The bounds are pointers because zero is a legal bound and omitempty drops
// only nil, so a lower bound of 0 stays in the encoded target.
type Target struct {
	Schema string `json:"schema,omitempty"`
	Path   string `json:"path,omitempty"`
	File   string `json:"file,omitempty"`
	Group  string `json:"group,omitempty"`
	Key    string `json:"key"`
	Type   string `json:"type"`
	Min    *int64 `json:"min,omitempty"`
	Max    *int64 `json:"max,omitempty"`
}

// Clone returns a target that shares no bound with the original.
func (t Target) Clone() Target {
	t.Min, t.Max = cloneBound(t.Min), cloneBound(t.Max)
	return t
}

// Equal compares every field, bounds by value. Targets are not comparable with
// == once they hold bound pointers.
func (t Target) Equal(other Target) bool {
	left, right := t, other
	left.Min, left.Max, right.Min, right.Max = nil, nil, nil, nil
	return left == right && sameBound(t.Min, other.Min) && sameBound(t.Max, other.Max)
}

func cloneBound(bound *int64) *int64 {
	if bound == nil {
		return nil
	}
	copy := *bound
	return &copy
}

func sameBound(left, right *int64) bool {
	return left == nil && right == nil || left != nil && right != nil && *left == *right
}

func (t Target) Validate() error {
	gsettings, kconfig := t.Schema != "" || t.Path != "", t.File != "" || t.Group != ""
	if gsettings == kconfig {
		return fmt.Errorf("desktop target needs exactly one of a GSettings schema and path or a KConfig file and group")
	}
	if kconfig {
		return t.validateKConfig()
	}
	// GSettings stays boolean-only: no reviewed GSettings key needs more.
	if t.Type != "boolean" || t.Min != nil || t.Max != nil || t.Schema == "" || len(t.Schema) > 255 || t.Path == "/" || !strings.HasPrefix(t.Path, "/") || !strings.HasSuffix(t.Path, "/") || path.Clean(t.Path)+"/" != t.Path || len(t.Path) > 512 || t.Key == "" || len(t.Key) > 255 || strings.ContainsAny(t.Key, "/\\") || path.Clean(t.Key) != t.Key || (t.Key == ".." || t.Key == ".") {
		return fmt.Errorf("invalid boolean GSettings target")
	}
	for _, part := range []string{t.Schema, t.Path, t.Key} {
		for _, r := range part {
			if r <= 0x20 || r == 0x7f {
				return fmt.Errorf("desktop target contains whitespace or control characters")
			}
		}
	}
	return nil
}

// kconfigFilePattern is the closed grammar of a KConfig file name under the
// configuration root. kdeglobals is excluded because the writer tool merges the
// global cascade into that one file and could write a deleted-default marker.
var kconfigFilePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// validateKConfig checks the shape of a KConfig target. The character rules are
// KConfig's own file grammar, so they check format, not meaning: a group or key
// with none of these characters has one canonical spelling.
func (t Target) validateKConfig() error {
	if len(t.File) > 255 || !kconfigFilePattern.MatchString(t.File) || t.File == "kdeglobals" ||
		!validKConfigName(t.Group) || !validKConfigName(t.Key) {
		return fmt.Errorf("invalid KConfig target")
	}
	switch t.Type {
	case "boolean":
		if t.Min == nil && t.Max == nil {
			return nil
		}
		return fmt.Errorf("a boolean KConfig target declares no bounds")
	case "integer":
		if t.Min == nil || t.Max == nil || *t.Min > *t.Max || *t.Min < MinInteger || *t.Max > MaxInteger {
			return fmt.Errorf("an integer KConfig target declares min and max within signed 32 bits, with min not above max")
		}
		return nil
	}
	return fmt.Errorf("invalid KConfig target type %q", t.Type)
}

// RequireType refuses a value of another type than the target's. Stored and
// prior state meets only this check, so revert restores exactly what was there.
func (t Target) RequireType(v Value) error {
	if err := v.Validate(); err != nil {
		return fmt.Errorf("%s: %w", t.Identity(), err)
	}
	if v.Type != t.Type {
		return fmt.Errorf("%s holds %s values, not %s", t.Identity(), t.Type, v.Type)
	}
	return nil
}

// Admits checks a desired value: its type and, for an integer, the declared
// range. Absence holds no number, so every target admits it.
func (t Target) Admits(v Value) error {
	if err := t.RequireType(v); err != nil {
		return err
	}
	if t.Type != "integer" || !v.Present {
		return nil
	}
	if t.Min == nil || t.Max == nil {
		return fmt.Errorf("%s declares no integer bounds", t.Identity())
	}
	if n := *v.Integer; n < *t.Min || n > *t.Max {
		return fmt.Errorf("%s value %d is outside its declared range %d to %d", t.Identity(), n, *t.Min, *t.Max)
	}
	return nil
}

// validKConfigName accepts printable ASCII that the INI grammar reads back
// unchanged: no bracket, equals sign or backslash (header, option and escape
// syntax), no leading comment or option marker, and no edge spaces (trimmed).
func validKConfigName(name string) bool {
	if name == "" || len(name) > 255 || strings.ContainsAny(name, "[]=\\") || strings.HasPrefix(name, "$") || strings.HasPrefix(name, "#") || strings.HasPrefix(name, " ") || strings.HasSuffix(name, " ") {
		return false
	}
	for i := 0; i < len(name); i++ {
		if name[i] < 0x20 || name[i] > 0x7e {
			return false
		}
	}
	return true
}

// Identity is the stable, case-preserving name of the target's value.
func (t Target) Identity() string {
	if t.File != "" {
		return "kconfig:" + t.File + "[" + t.Group + "]" + t.Key
	}
	return "gsettings:" + t.Path + t.Key
}

// Backend names the desktop adapter family that owns the target.
func (t Target) Backend() string {
	if t.File != "" {
		return "kconfig"
	}
	return "gsettings"
}

// Backing is the engine coordinate of the file that stores the value. A
// filesystem restore that equals or contains it replaces state that the
// desktop's own writers rewrite, so it collides with the value.
func (t Target) Backing() string {
	if t.File != "" {
		return ConfigCoordinate + "/" + t.File
	}
	return UserDatabaseCoordinate
}

// ParseInteger reads the one spelling of a signed 32-bit integer that this
// contract accepts: "0" or an optional minus sign and a first digit from 1 to 9.
// The payload and the KConfig classifier share it, so a stored "0300", "+5",
// "5.0" or a number past 32 bits is unsupported and never normalized.
func ParseInteger(text string) (int64, bool) {
	if text == "0" {
		return 0, true
	}
	digits := strings.TrimPrefix(text, "-")
	if digits == "" || digits[0] < '1' || digits[0] > '9' || len(digits) > 10 {
		return 0, false
	}
	for i := 1; i < len(digits); i++ {
		if digits[i] < '0' || digits[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseInt(text, 10, 32)
	return n, err == nil
}

// Value preserves the explicit user override, including absence and false. A
// boolean holds Value and an integer holds Integer; neither is set for absence.
type Value struct {
	Type    string
	Present bool
	Value   *bool
	Integer *int64
}

// valueWire fixes the encoding: type, present, then value when there is one.
// Boolean output must stay byte-identical, because journal digests hash it.
type valueWire struct {
	Type    string `json:"type"`
	Present bool   `json:"present"`
	Value   any    `json:"value,omitempty"`
}

func (v Value) MarshalJSON() ([]byte, error) {
	wire := valueWire{Type: v.Type, Present: v.Present}
	switch {
	case v.Value != nil && v.Integer != nil:
		return nil, fmt.Errorf("desktop state holds two values")
	case v.Value != nil:
		wire.Value = *v.Value
	case v.Integer != nil:
		wire.Value = *v.Integer
	}
	return json.Marshal(wire)
}

func (v *Value) UnmarshalJSON(data []byte) error {
	var wire struct {
		Type    string          `json:"type"`
		Present bool            `json:"present"`
		Value   json.RawMessage `json:"value"`
	}
	// The caller's strictness does not reach a custom decoder, so repeat it here.
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&wire); err != nil {
		return err
	}
	decoded := Value{Type: wire.Type, Present: wire.Present}
	if len(wire.Value) != 0 {
		switch text := string(wire.Value); wire.Type {
		case "boolean":
			if text != "true" && text != "false" {
				return fmt.Errorf("desktop boolean value is not true or false")
			}
			b := text == "true"
			decoded.Value = &b
		case "integer":
			n, ok := ParseInteger(text)
			if !ok {
				return fmt.Errorf("desktop integer value is not a canonical signed 32-bit decimal")
			}
			decoded.Integer = &n
		default:
			return fmt.Errorf("desktop value type %q is unsupported", wire.Type)
		}
	}
	*v = decoded
	return nil
}

func (v Value) Validate() error {
	switch {
	case v.Value != nil && v.Integer != nil:
	case v.Type == "boolean" && v.Integer == nil && v.Present == (v.Value != nil):
		return nil
	case v.Type == "integer" && v.Value == nil && v.Present == (v.Integer != nil) && (v.Integer == nil || *v.Integer >= MinInteger && *v.Integer <= MaxInteger):
		return nil
	}
	return fmt.Errorf("desktop state requires a boolean or integer type and a value of that type exactly when present")
}
func (v Value) Clone() Value {
	if v.Value != nil {
		b := *v.Value
		v.Value = &b
	}
	v.Integer = cloneBound(v.Integer)
	return v
}
func (v Value) Equal(other Value) bool {
	return v.Type == other.Type && v.Present == other.Present &&
		(v.Value == nil && other.Value == nil || v.Value != nil && other.Value != nil && *v.Value == *other.Value) &&
		sameBound(v.Integer, other.Integer)
}
func Encode(v Value) ([]byte, error) {
	if err := v.Validate(); err != nil {
		return nil, err
	}
	data, err := json.Marshal(v)
	return append(data, '\n'), err
}
func Decode(data []byte) (Value, error) {
	if len(data) > MaxPayloadBytes {
		return Value{}, fmt.Errorf("desktop payload exceeds %d bytes", MaxPayloadBytes)
	}
	// Requiring canonical JSON also rejects duplicate fields and explicit nulls.
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var v Value
	if err := decoder.Decode(&v); err != nil {
		return Value{}, err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return Value{}, fmt.Errorf("desktop payload has trailing data")
	}
	canonical, err := Encode(v)
	if err != nil {
		return Value{}, err
	}
	if !bytes.Equal(data, canonical) {
		return Value{}, fmt.Errorf("desktop payload is not canonical")
	}
	return v, nil
}

// Observation separates effective defaults from exact user state. Scope names
// the stable resolved user backend/profile namespace; it is never portable.
type Observation struct {
	User      Value
	Effective *bool
	Scope     string
	// Version is the desktop release the session reports, or empty when the
	// adapter has no version evidence. It feeds generation selection only.
	Version string
}

func (o Observation) Validate() error {
	if err := o.User.Validate(); err != nil {
		return err
	}
	if o.Scope == "" || len(o.Scope) > 4096 || strings.TrimSpace(o.Scope) != o.Scope {
		return fmt.Errorf("desktop runtime scope is missing or invalid")
	}
	for _, r := range o.Scope {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("desktop scope contains a control character")
		}
	}
	if len(o.Version) > 64 || strings.TrimSpace(o.Version) != o.Version || strings.ContainsFunc(o.Version, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return fmt.Errorf("desktop version is invalid")
	}
	return nil
}

type Reader interface {
	Read(context.Context, Target) (Observation, error)
}

// Write completes and synchronizes one override mutation; an absent value resets
// only that override. The mutator must prove the expected scope before writing.
// The transaction verifies every write with a fresh read.
type Mutator interface {
	Reader
	Write(context.Context, Target, string, Value) error
}

func Read(ctx context.Context, reader Reader, target Target) (Observation, error) {
	if err := target.Validate(); err != nil {
		return Observation{}, err
	}
	if reader == nil {
		return Observation{}, ErrUnavailable
	}
	if ctx == nil {
		return Observation{}, fmt.Errorf("desktop read context is nil")
	}
	if err := ctx.Err(); err != nil {
		return Observation{}, err
	}
	observed, err := reader.Read(ctx, target)
	if err != nil {
		return Observation{}, err
	}
	if err := observed.Validate(); err != nil {
		return Observation{}, err
	}
	if err := target.RequireType(observed.User); err != nil {
		return Observation{}, err
	}
	observed.User = observed.User.Clone()
	return observed, nil
}

type backendKey struct{}

func WithBackend(ctx context.Context, backend Mutator) context.Context {
	if backend == nil {
		return ctx
	}
	return context.WithValue(ctx, backendKey{}, backend)
}
func Backend(ctx context.Context) Mutator {
	if ctx == nil {
		return nil
	}
	backend, _ := ctx.Value(backendKey{}).(Mutator)
	return backend
}
