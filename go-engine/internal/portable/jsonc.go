// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package portable reads and changes only values selected by the local catalogue.
package portable

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/configdoc"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
	"github.com/tailscale/hujson"
)

var errConflict = errors.New("setting changed after observation")

// IsConflict reports a preference that changed after it was recorded: its value,
// its file (now a link, not a regular file or over the size bound) or its
// catalogue entry. A file that cannot be opened or parsed is not a conflict: it
// says nothing about the value.
func IsConflict(err error) bool { return errors.Is(err, errConflict) }

// replacedFile marks a settings file that someone replaced with a link, a
// non-regular file or an oversized one. Such a change lasts, so undo keeps the
// preference; treating it as a read failure would strand the run.
func replacedFile(err error) error {
	if errors.Is(err, safepath.ErrLinkUnsupported) || errors.Is(err, safepath.ErrUnsafePath) || errors.Is(err, safepath.ErrByteLimit) {
		return fmt.Errorf("%w: %v", errConflict, err)
	}
	return err
}

const fileLimit = 8 << 20

var byteOrderMark = []byte("\xEF\xBB\xBF")

// readRegistry reads one value of the current user's registry. Tests replace it.
var readRegistry = readPreference

// errUnsupportedValue means that the file was read and holds a value that the
// setting does not carry. errNoSettings means that it was read and holds no
// settings at all. Either way an earlier value is no longer the person's.
var (
	errUnsupportedValue = fmt.Errorf("%w: unsupported setting value", errConflict)
	errNoSettings       = fmt.Errorf("%w: the file holds no settings", errConflict)
)

// holdsNoSettings reports a JSONC file that was emptied: zero bytes, comments,
// null or an empty list.
func holdsNoSettings(data []byte) bool {
	tree, err := hujson.Parse(data)
	if err != nil {
		// White space and comments alone parse once a value follows them.
		tree, err = hujson.Parse(append(bytes.Clone(data), "\nnull"...))
	}
	if err != nil {
		return false
	}
	switch value := tree.Value.(type) {
	case hujson.Literal:
		return value.Kind() == 'n'
	case *hujson.Array:
		return len(value.Elements) == 0
	}
	return false
}

type document struct {
	route        *playbackRoute
	ini          *configdoc.INIEntry
	xcu          *configdoc.XCU
	marked       bool // the file starts with a byte order mark
	registryType string
	data         []byte
	mode         os.FileMode
	tree         hujson.Value
	object       *hujson.Object
	index        int
	value        json.RawMessage
	spelling     json.RawMessage // the JSONC literal as the file has it
}

// previous is what undo writes back: the value as the file spelled it, so that
// a 16.0 does not come back as 16.
func (d *document) previous() json.RawMessage {
	if d.spelling != nil {
		return d.spelling
	}
	return d.value
}

// readFile returns the content of a target's file, or nil when there is none.
func readFile(home, file string) ([]byte, os.FileMode, error) {
	base, name, err := locate(home, file)
	if err != nil {
		return nil, 0, err
	}
	path, err := safepath.Resolve(base, name)
	if err != nil {
		return nil, 0, replacedFile(err)
	}
	data, mode, err := safepath.ReadRegularFileBounded(path, fileLimit)
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0600, nil
	}
	return data, mode, replacedFile(err)
}

func (p placement) read(home string, def modules.PortableSettingDef) (*document, error) {
	target := p.target
	if target.Format == "url-choice" {
		return readURLChoice(target)
	}
	if target.Format == "registry-string" || target.Format == "registry-dword" {
		kind := "REG_SZ"
		if target.Format == "registry-dword" {
			kind = "REG_DWORD"
		}
		val, found, _, err := readRegistry(target.RegistryKey, target.Key)
		if err != nil {
			return nil, err
		}
		d := &document{registryType: kind}
		if found {
			if val.Type != kind || !def.Accepts(json.RawMessage(val.Data)) {
				return nil, errUnsupportedValue
			}
			d.value = json.RawMessage(val.Data)
			d.data = d.value
		}
		return d, nil
	}
	data, mode, err := readFile(home, target.File)
	if err != nil {
		return nil, err
	}
	if target.Format == modules.FormatLibreOffice {
		return p.readLibreOffice(data, mode, def)
	}
	if target.Format == "xdg-default" {
		target.Section = defaultApplications
	}
	if target.Format == "alsa-device" {
		r, err := readRoute(data, target)
		if err != nil {
			return nil, err
		}
		return &document{data: data, mode: mode, route: &r, value: r.encode()}, nil
	}
	if target.Format == "ini" || target.Format == modules.FormatKConfig || target.Format == "xdg-default" {
		text, marked, readEntry := data, false, configdoc.ReadINIEntry
		if target.Format == modules.FormatKConfig {
			readEntry = configdoc.ReadKConfigEntry
		}
		if target.Format == "ini" {
			// libobs starts its files with a byte order mark on Windows. The
			// reader takes plain text, so set the mark aside and write it back.
			text, marked = bytes.CutPrefix(data, byteOrderMark)
		}
		entry, err := readEntry(text, target.Section, target.Key)
		if err != nil {
			return nil, err
		}
		// KConfig drops blank space around a value, and an undo record cannot hold
		// it, so such a value is not a plain one either.
		padded := (target.Format == modules.FormatKConfig || target.Section == "") && entry.Value != strings.TrimSpace(entry.Value)
		if entry.Marked || padded {
			return nil, errUnsupportedValue
		}
		d := &document{data: data, mode: mode, ini: &entry, marked: marked}
		if entry.Found {
			if target.Format == "xdg-default" {
				d.value, _ = json.Marshal(entry.Value)
				return d, nil
			}
			d.value = json.RawMessage(strings.Trim(entry.Value, " \t"))
			if def.Type == "choice" {
				// The file holds the bare word.
				d.value = json.RawMessage(`"` + string(d.value) + `"`)
			}
			if !def.Accepts(d.value) {
				return nil, errUnsupportedValue
			}
		}
		return d, nil
	}
	if target.Format != "jsonc" {
		return nil, fmt.Errorf("unsupported document format")
	}
	input, marked := bytes.CutPrefix(data, byteOrderMark)
	if data == nil {
		input = []byte("{\n}\n")
	} else if holdsNoSettings(input) {
		return nil, errNoSettings
	}
	tree, err := hujson.Parse(input)
	if err != nil {
		return nil, fmt.Errorf("cannot parse settings file")
	}
	obj, ok := tree.Value.(*hujson.Object)
	if !ok {
		return nil, fmt.Errorf("expected a settings object")
	}
	d := &document{data: data, mode: mode, marked: marked, tree: tree, object: obj, index: -1}
	for i, m := range obj.Members {
		if m.Name.Value.(hujson.Literal).String() != target.Key {
			continue
		}
		v, ok := m.Value.Value.(hujson.Literal)
		value := json.RawMessage(v)
		if def.Type == "integer" {
			value = wholeNumber(value)
		}
		if d.index >= 0 || !ok || !def.Accepts(value) {
			return nil, errUnsupportedValue
		}
		d.index = i
		d.value = value
		d.spelling = json.RawMessage(v)
	}
	return d, nil
}

// hujson marks a trailing comma by a non-nil AfterExtra on the last value.
// Adding or removing the last key moves that mark, so apply and undo set it
// again to what the file had.
func endsWithComma(obj *hujson.Object) bool {
	return len(obj.Members) > 0 && obj.Members[len(obj.Members)-1].Value.AfterExtra != nil
}

func setEndComma(obj *hujson.Object, comma bool) {
	if len(obj.Members) == 0 {
		return
	}
	last := &obj.Members[len(obj.Members)-1].Value
	if comma && last.AfterExtra == nil {
		last.AfterExtra = hujson.Extra{}
	} else if !comma && last.AfterExtra != nil {
		obj.AfterExtra = append(last.AfterExtra, obj.AfterExtra...)
		last.AfterExtra = nil
	}
}

// lastLineBreak returns the index of the last line break in a JSONC extra that
// does not sit inside a block comment, or -1. Splitting anywhere else would cut
// a comment in two.
func lastLineBreak(extra []byte) int {
	last := -1
	for i := 0; i < len(extra); i++ {
		switch {
		case extra[i] == '\n':
			last = i
		case bytes.HasPrefix(extra[i:], []byte("/*")):
			end := bytes.Index(extra[i+2:], []byte("*/"))
			if end < 0 {
				return last
			}
			i += end + 3
		case bytes.HasPrefix(extra[i:], []byte("//")):
			// Stop just before the line break that ends the comment.
			end := bytes.IndexByte(extra[i:], '\n')
			if end < 0 {
				return last
			}
			i += end - 1
		}
	}
	return last
}

// appendMember adds a key the way the file is laid out: on its own line with the
// file's indentation and line ending, or on the same line in a file written on
// one line. A comment after the last entry stays with that entry when the
// closing brace is on a later line.
func appendMember(obj *hujson.Object, file []byte, key string, value json.RawMessage) {
	member := hujson.ObjectMember{
		Name:  hujson.Value{Value: hujson.String(key)},
		Value: hujson.Value{Value: hujson.Literal(value)},
	}
	comma := endsWithComma(obj)
	if indent, ok := memberIndent(obj); ok {
		var head []byte
		if end := lastLineBreak(obj.AfterExtra); end >= 0 {
			// The closing brace keeps its own line break and indentation.
			head = bytes.Clone(obj.AfterExtra[:end+1])
			if end > 0 && obj.AfterExtra[end-1] == '\r' {
				end--
			}
			obj.AfterExtra = bytes.Clone(obj.AfterExtra[end:])
		} else if bytes.Contains(file, []byte("\r\n")) {
			head = []byte("\r\n")
		} else {
			head = []byte("\n")
		}
		member.Name.BeforeExtra = append(head, indent...)
		member.Value.BeforeExtra = hujson.Extra(" ")
	}
	obj.Members = append(obj.Members, member)
	setEndComma(obj, comma)
}

// memberIndent returns the indentation for a new line in obj, and false for an
// object with entries that is written on one line.
func memberIndent(obj *hujson.Object) (string, bool) {
	for _, m := range obj.Members {
		if end := bytes.LastIndexByte(m.Name.BeforeExtra, '\n'); end >= 0 {
			if indent := m.Name.BeforeExtra[end+1:]; len(bytes.Trim(indent, " \t")) == 0 {
				return string(indent), true
			}
		}
	}
	return "    ", len(obj.Members) == 0 || lastLineBreak(obj.AfterExtra) >= 0
}

// removeMember drops a key and is the inverse of appendMember. The lines before
// the key stay with what follows it, so a comment there survives.
func removeMember(obj *hujson.Object, index int) {
	comma := endsWithComma(obj)
	before := obj.Members[index].Name.BeforeExtra
	head := before[:lastLineBreak(before)+1]
	obj.Members = append(obj.Members[:index], obj.Members[index+1:]...)
	next := &obj.AfterExtra
	if index < len(obj.Members) {
		next = &obj.Members[index].Name.BeforeExtra
	}
	rest, broken := bytes.CutPrefix(*next, []byte("\n"))
	if !broken {
		rest, broken = bytes.CutPrefix(*next, []byte("\r\n"))
	}
	// Blank space alone replaces the next line break. Without one it was only
	// the break that appendMember added, unless it holds a comment.
	if len(head) > 0 && (broken || len(bytes.TrimSpace(head)) > 0) {
		if !broken {
			rest = *next
		}
		*next = append(bytes.Clone(head), rest...)
	}
	setEndComma(obj, comma)
}

// wholeNumber drops a fraction of zeros: an editor that stores a size as a
// float writes 16 as 16.0.
func wholeNumber(raw json.RawMessage) json.RawMessage {
	whole, fraction, found := bytes.Cut(raw, []byte("."))
	if found && len(fraction) > 0 && len(bytes.Trim(fraction, "0")) == 0 {
		return whole
	}
	return raw
}

// bareText is the text of a value in a file that holds a word without quotes, or
// nil for no value.
func bareText(value json.RawMessage) (*string, error) {
	if value == nil {
		return nil, nil
	}
	text := string(value)
	if strings.HasPrefix(text, `"`) {
		if err := json.Unmarshal(value, &text); err != nil {
			return nil, err
		}
	}
	return &text, nil
}

// update writes value, or removes the key when value is nil. undoing is the
// change that an undo takes back, and nil for an apply.
func (d *document) update(home string, target modules.SettingTarget, value json.RawMessage, undoing *Change) error {
	created := undoing != nil && undoing.Created
	// Apply added the header in a file that it created.
	dropSection := created || undoing != nil && undoing.SectionAdded
	openEnd := undoing != nil && undoing.OpenEnd
	if d.registryType != "" {
		return writeRegistry(target, d.registryType, d.value, value)
	}
	base, name, err := locate(home, target.File)
	if err != nil {
		return err
	}
	var data []byte
	if d.route != nil {
		edited, err := replaceRoute(d.data, target, value, dropSection, openEnd)
		if err != nil {
			return err
		}
		data = edited
	} else if d.xcu != nil {
		text, err := bareText(value)
		if err != nil {
			return err
		}
		if data, err = d.xcu.Replace(target.Section, target.Key, text); err != nil {
			return err
		}
	} else if d.ini != nil {
		text, err := bareText(value)
		if err != nil {
			return err
		}
		if text != nil && target.Format == "ini" && d.ini.Found {
			// JSON strips padding from the undo record, so keep it on the line.
			*text = strings.Replace(d.ini.Value, strings.Trim(d.ini.Value, " \t"), *text, 1)
		}
		edited, err := d.ini.Replace(text, dropSection, openEnd)
		if err != nil {
			return err
		}
		data = edited
	} else if value == nil {
		if d.index < 0 {
			return nil
		}
		removeMember(d.object, d.index)
	} else if d.index >= 0 {
		d.object.Members[d.index].Value.Value = hujson.Literal(value)
	} else {
		appendMember(d.object, d.data, target.Key, value)
	}
	if err := safepath.MkdirParent(base, name, 0700); err != nil {
		return err
	}
	path, err := safepath.Resolve(base, name)
	if err != nil {
		return err
	}
	now, _, err := safepath.ReadRegularFileBounded(path, fileLimit)
	if d.data == nil {
		if !errors.Is(err, os.ErrNotExist) {
			return errConflict
		}
	} else if err != nil || !bytes.Equal(d.data, now) {
		return errConflict
	}
	if d.ini == nil && d.route == nil && d.xcu == nil {
		data = d.tree.Pack()
	}
	if d.marked && data != nil {
		data = append(bytes.Clone(byteOrderMark), data...)
	}
	// A file that apply created goes once nothing is left in it: blank lines in
	// an INI file, no item in LibreOffice's, or an empty object in this layout or
	// the one-line layout that earlier releases wrote.
	blank := d.ini != nil || d.route != nil
	blank = blank && len(bytes.TrimSpace(bytes.TrimPrefix(data, byteOrderMark))) == 0
	blank = blank || d.xcu != nil && bytes.Equal(data, configdoc.NewXCU())
	if created && (blank || len(data) == 0 || bytes.Equal(data, []byte("{\n}\n")) || bytes.Equal(data, []byte("{}\n"))) {
		return os.Remove(path)
	}
	if d.data != nil && bytes.Equal(d.data, data) {
		return nil
	}
	return safepath.AtomicWriteFile(path, data, d.mode.Perm())
}
