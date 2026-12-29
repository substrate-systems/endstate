// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/Artexis10/endstate/go-engine/internal/addresses"
	"github.com/Artexis10/endstate/go-engine/internal/configdoc"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// errPossibleLogin is the failure to show that a file is free of a login. It names no content.
var errPossibleLogin = errors.New("the file can hold a login that the rule does not take out")

// unlistedWords stand for what the module does not name.
const unlistedWords = "settings that Endstate does not know"

// savedWithout gives the content of a new file for the save from that of a settings file, and what it
// leaves out, in words. Every error means that the file stays out whole. The proof is the rule itself:
// applied to its own result, it must change nothing. So the result is also what an update of the save
// recognises (see isSavedWithout).
func savedWithout(rule *modules.FileWithoutLogin, content []byte) (saved []byte, words []string, err error) {
	if saved, words, err = applyWithoutLogin(rule, content); err != nil {
		return nil, nil, err
	}
	if !isSavedWithout(rule, saved) {
		return nil, nil, errPossibleLogin
	}
	return saved, words, nil
}

// isSavedWithout reports whether savedWithout made this content.
func isSavedWithout(rule *modules.FileWithoutLogin, content []byte) bool {
	again, _, err := applyWithoutLogin(rule, content)
	return err == nil && bytes.Equal(again, content)
}

// AsSaved gives what a save holds of a file with a content, for a restore that compares the two.
func AsSaved(rule *modules.FileWithoutLogin) func(content []byte) ([]byte, error) {
	return func(content []byte) ([]byte, error) {
		saved, _, err := applyWithoutLogin(rule, content)
		return saved, err
	}
}

func applyWithoutLogin(rule *modules.FileWithoutLogin, content []byte) ([]byte, []string, error) {
	r, err := readWithoutLogin(rule)
	if err != nil {
		return nil, nil, err
	}
	content = bytes.TrimPrefix(content, []byte("\xef\xbb\xbf"))
	limit, clean := configdoc.SavedLines, r.xml
	if rule.Format == modules.FormatJSON {
		limit, clean = configdoc.SavedJSON, r.json
	}
	if !utf8.Valid(content) {
		return nil, nil, errPossibleLogin
	}
	if err := limit.Check(rule.What, content); err != nil {
		return nil, nil, err
	}
	saved, err := clean(content)
	if err != nil {
		return nil, nil, err
	}
	return saved, r.said(), nil
}

// withoutLogin is one use of a rule.
type withoutLogin struct {
	rule     *modules.FileWithoutLogin
	names    map[string]bool // in small letters, also those of empty
	empty    map[string]int  // the index in rule.Empty
	unless   []*regexp.Regexp
	match    []*regexp.Regexp
	of, is   []*regexp.Regexp
	used     map[string]bool // the words for what it took out
	unlisted bool
}

func readWithoutLogin(rule *modules.FileWithoutLogin) (*withoutLogin, error) {
	r := &withoutLogin{rule: rule, names: map[string]bool{}, empty: map[string]int{}, used: map[string]bool{}}
	var failed error
	compile := func(pattern string) *regexp.Regexp {
		if pattern == "" {
			return nil
		}
		compiled, err := regexp.Compile(pattern)
		failed = errors.Join(failed, err)
		return compiled
	}
	for _, name := range rule.Names {
		r.names[strings.ToLower(name)] = true
	}
	for i, empty := range rule.Empty {
		r.names[strings.ToLower(empty.Name)] = true
		r.empty[strings.ToLower(empty.Name)] = i
		r.unless = append(r.unless, compile(empty.Unless))
	}
	for _, replace := range rule.Replace {
		r.match = append(r.match, compile(replace.Match))
	}
	for _, form := range rule.Forms {
		r.of, r.is = append(r.of, compile(form.Of)), append(r.is, compile(form.Is))
	}
	return r, failed
}

// said gives the words for what was taken out, in the order of the rule.
func (r *withoutLogin) said() (words []string) {
	add := func(one string) {
		if r.used[one] {
			words = append(words, one)
			delete(r.used, one)
		}
	}
	for _, replace := range r.rule.Replace {
		add(replace.Words)
	}
	for _, empty := range r.rule.Empty {
		add(empty.Words)
	}
	if r.unlisted {
		words = append(words, unlistedWords)
	}
	return words
}

func (r *withoutLogin) use(words string) {
	if words != "" {
		r.used[words] = true
	}
}

// listed reports whether a name may come. One that may not is an error when the rule names all of them.
func (r *withoutLogin) listed(name string) (bool, error) {
	if r.names[name] {
		return true, nil
	}
	if r.rule.Complete {
		return false, errPossibleLogin
	}
	r.unlisted = true
	return false, nil
}

// value gives a value that may come. below are the names that it is in, in small letters.
func (r *withoutLogin) value(below []string, text string) (string, error) {
	for i, replace := range r.rule.Replace {
		if replace.In != "" && !holdsName(below, replace.In) {
			continue
		}
		if changed := r.match[i].ReplaceAllString(text, replace.With); changed != text {
			text = changed
			r.use(replace.Words)
		}
	}
	judged := false
	for i, of := range r.of {
		if !of.MatchString(text) {
			continue
		}
		if judged = true; !r.is[i].MatchString(text) {
			return "", errPossibleLogin
		}
	}
	if !judged && addresses.HoldsLogin(text) || namesPassword(text, judged) {
		return "", errPossibleLogin
	}
	return text, nil
}

var (
	// variableBefore is the name of a variable with a colon and an @ behind it. The variable can have
	// the kind of the address, so no part of a rule recognises the rest.
	variableBefore = regexp.MustCompile(`(?s)%[^%]+%(?:.*:.*@|.*@.*:)`)
	// kindOrDrive are the colons of a kind of address and of a drive. No user name goes before them.
	kindOrDrive = regexp.MustCompile(`(?i)^\s*[a-z][a-z0-9+.-]+:(?://|\\\\)|(^|[\s;|=,"'\\])[a-z]:[\\/]`)
	// kindOrPort are those in a value that a form judged, which says where the kind and the server are.
	kindOrPort = regexp.MustCompile(`(?i)^\s*[a-z][a-z0-9+.-]+:|(@[^:@|\\/]*):\d+(?:[\\/|]|$)`)
)

// namesPassword reports whether a value still has the form name:something@place, whatever the rule says
// of it.
func namesPassword(text string, judged bool) bool {
	if judged {
		text = kindOrPort.ReplaceAllString(text, "$1/")
	} else if variableBefore.MatchString(text) {
		return true
	}
	text = kindOrDrive.ReplaceAllString(text, "$1/")
	colon := strings.Index(text, ":")
	return colon >= 0 && strings.Contains(text[colon:], "@")
}

func holdsName(below []string, name string) bool {
	for _, one := range below {
		if strings.EqualFold(one, name) {
			return true
		}
	}
	return false
}

// maxElements is the depth of an XML file. The files of an app are far from it.
const maxElements = 100

// element is an element of an XML file that has attributes and either a text or other elements.
type element struct {
	name       string
	attributes []xml.Attr
	pieces     strings.Builder // of text, while the file is read
	text       string
	inside     []*element
}

func (r *withoutLogin) xml(content []byte) ([]byte, error) {
	root, err := parseElements(content)
	if err != nil {
		return nil, err
	}
	if comes, err := r.element(nil, root); err != nil || !comes {
		return nil, errPossibleLogin
	}
	out := bytes.NewBufferString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	root.write(out, "")
	return out.Bytes(), nil
}

// parseElements reads what an app can keep in elements, attributes and texts. It refuses the rest that
// XML has, except for comments and instructions, which it skips.
func parseElements(content []byte) (root *element, err error) {
	decoder := xml.NewDecoder(bytes.NewReader(content))
	var open []*element
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		} else if err != nil {
			return nil, errPossibleLogin // its text can quote the file
		}
		switch token := token.(type) {
		case xml.StartElement:
			one := &element{name: token.Name.Local, attributes: token.Copy().Attr}
			if token.Name.Space != "" || len(open) >= maxElements || len(open) == 0 && root != nil {
				return nil, errPossibleLogin
			}
			if len(open) == 0 {
				root = one
			} else {
				open[len(open)-1].inside = append(open[len(open)-1].inside, one)
			}
			open = append(open, one)
		case xml.EndElement:
			last := open[len(open)-1]
			if open = open[:len(open)-1]; len(last.inside) == 0 {
				last.text = last.pieces.String()
			} else if strings.TrimSpace(last.pieces.String()) != "" {
				return nil, errPossibleLogin
			}
		case xml.CharData:
			if len(open) > 0 {
				open[len(open)-1].pieces.Write(token)
			} else if len(bytes.TrimSpace(token)) > 0 {
				return nil, errPossibleLogin
			}
		case xml.Directive:
			return nil, errPossibleLogin
		}
	}
	if root == nil || len(open) > 0 {
		return nil, errPossibleLogin
	}
	return root, nil
}

// element cleans one element and what is in it, and reports whether it comes.
func (r *withoutLogin) element(below []string, e *element) (comes bool, err error) {
	name := strings.ToLower(e.name)
	if comes, err := r.listed(name); err != nil || !comes {
		return false, err
	}
	below = append(below[:len(below):len(below)], name)
	attributes := e.attributes[:0]
	for _, attribute := range e.attributes {
		own := strings.ToLower(attribute.Name.Local)
		if attribute.Name.Space != "" {
			return false, errPossibleLogin
		}
		if comes, err := r.listed(own); err != nil {
			return false, err
		} else if !comes {
			continue
		}
		if i, empty := r.empty[own]; empty {
			attribute.Value = r.emptied(i, attribute.Value)
		}
		if attribute.Value, err = r.value(append(below[:len(below):len(below)], own), attribute.Value); err != nil {
			return false, err
		}
		attributes = append(attributes, attribute)
	}
	e.attributes = attributes
	if i, empty := r.empty[name]; empty {
		e.text = r.emptied(i, e.text)
		e.inside = r.entries(i, e.inside)
	}
	if len(e.inside) == 0 {
		e.text, err = r.value(below, e.text)
		return err == nil, err
	}
	inside := e.inside[:0]
	for _, one := range e.inside {
		comes, err := r.element(below, one)
		if err != nil {
			return false, err
		}
		if comes {
			inside = append(inside, one)
		}
	}
	e.inside = inside
	return true, nil
}

// stays reports whether a value with the name rule.Empty[i] comes as it is.
func (r *withoutLogin) stays(i int, text string) bool {
	return strings.TrimSpace(text) == "" || r.unless[i] != nil && r.unless[i].MatchString(text)
}

// empties reports whether nothing of the value of an attribute would come.
func (r *withoutLogin) empties(attribute xml.Attr) bool {
	i, empty := r.empty[strings.ToLower(attribute.Name.Local)]
	return empty && !r.stays(i, attribute.Value)
}

// emptied gives what stays of a value with the name rule.Empty[i].
func (r *withoutLogin) emptied(i int, text string) string {
	if r.stays(i, text) {
		return text
	}
	r.use(r.rule.Empty[i].Words)
	return ""
}

// entries gives the elements that stay in one with the name rule.Empty[i]. One stays as it is or not at
// all, so it goes when an attribute of it would be emptied.
func (r *withoutLogin) entries(i int, inside []*element) (stay []*element) {
	for _, one := range inside {
		if len(one.inside) == 0 && r.unless[i] != nil && r.unless[i].MatchString(one.text) && !slices.ContainsFunc(one.attributes, r.empties) {
			stay = append(stay, one)
		} else {
			r.use(r.rule.Empty[i].Words)
		}
	}
	return stay
}

func (e *element) write(out *bytes.Buffer, indent string) {
	fmt.Fprintf(out, "%s<%s", indent, e.name)
	for _, attribute := range e.attributes {
		fmt.Fprintf(out, ` %s="%s"`, attribute.Name.Local, escapeXML(attribute.Value))
	}
	switch {
	case len(e.inside) > 0:
		out.WriteString(">\n")
		for _, one := range e.inside {
			one.write(out, indent+"    ")
		}
		fmt.Fprintf(out, "%s</%s>\n", indent, e.name)
	case e.text != "":
		fmt.Fprintf(out, ">%s</%s>\n", escapeXML(e.text), e.name)
	default:
		out.WriteString("/>\n")
	}
}

// escapeXML writes only what a small reader of an app knows too: the five named signs, and a control
// character as two hexadecimal digits. xml.EscapeText writes decimal numbers.
func escapeXML(text string) string {
	var out strings.Builder
	for _, sign := range text {
		switch {
		case sign == '&':
			out.WriteString("&amp;")
		case sign == '<':
			out.WriteString("&lt;")
		case sign == '>':
			out.WriteString("&gt;")
		case sign == '"':
			out.WriteString("&quot;")
		case sign == '\'':
			out.WriteString("&apos;")
		case sign < ' ' || sign == 0x7f:
			fmt.Fprintf(&out, "&#x%02X;", sign)
		default:
			out.WriteRune(sign)
		}
	}
	return out.String()
}

func (r *withoutLogin) json(content []byte) ([]byte, error) {
	document, err := configdoc.ParseJSON(content)
	if err != nil {
		return nil, errPossibleLogin // its text can quote the file
	}
	root, isObject := document.(map[string]any)
	if !isObject {
		return nil, errPossibleLogin
	}
	if _, err := r.key(nil, root); err != nil {
		return nil, err
	}
	return configdoc.EncodeJSON(root)
}

// key cleans a value of JSON and what is in it.
func (r *withoutLogin) key(below []string, value any) (any, error) {
	switch value := value.(type) {
	case string:
		return r.value(below, value)
	case []any:
		for i := range value {
			one, err := r.key(below, value[i])
			if err != nil {
				return nil, err
			}
			value[i] = one
		}
	case map[string]any:
		for authored, one := range value {
			name := strings.ToLower(authored)
			comes, err := r.listed(name)
			if err != nil {
				return nil, err
			}
			if i, empty := r.empty[name]; empty {
				text, isText := one.(string)
				comes = isText && r.unless[i] != nil && r.unless[i].MatchString(text)
				if !comes && one != nil && one != "" && one != false {
					r.use(r.rule.Empty[i].Words)
				}
			}
			if !comes {
				delete(value, authored)
				continue
			}
			if value[authored], err = r.key(append(below[:len(below):len(below)], name), one); err != nil {
				return nil, err
			}
		}
	}
	return value, nil
}

// takeWithoutLogin saves the file at source to dest without its login, and tells the person what is
// missing. When it takes nothing, the file is withheld as one without a rule. An error is one of the save.
func (l *linkedSettings) takeWithoutLogin(rule *modules.FileWithoutLogin, source, dest string) (taken bool, err error) {
	content, err := readWithheld(source)
	var words []string
	if err == nil {
		content, words, err = savedWithout(rule, content)
	}
	switch {
	case isGone(source):
		return false, nil
	case errors.Is(err, errPossibleLogin):
		l.leave(filepath.Base(source), whyPossibleLogin)
		return false, nil
	case configdoc.TooLargeText(err) != "":
		l.leave(filepath.Base(source), whyTooLarge)
		return false, nil
	case err != nil:
		l.leave(filepath.Base(source), whyNot(source, err))
		return false, nil
	case rule.Format == modules.FormatJSON && string(content) == "{}\n":
		return false, nil // the login was all of it, or there was nothing
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return false, fmt.Errorf("failed to create directory %s: %w", filepath.Dir(dest), err)
	}
	if err := copySettings(bytes.NewReader(content), dest); err != nil {
		return false, err
	}
	if len(words) > 0 && l.left != nil {
		*l.left = append(*l.left, leftOut{name: rule.What, why: whySavedWithout, without: inWords(words)})
	}
	return true, nil
}

// readWithheld reads a withheld file once, for its rule. The rule judges the content, so it does not
// matter to which file a link leads. For every other entry the file stays withheld.
func readWithheld(source string) ([]byte, error) {
	if runtime.GOOS != "windows" {
		names := linkNames(source) // openSettingsFile takes no link there
		source = names[len(names)-1]
	}
	file, err := openSettingsFile(source)
	if errors.Is(err, syscall.ENXIO) {
		return nil, errConnection
	} else if err != nil {
		return nil, err
	}
	defer file.Close()
	if info, err := file.Stat(); err != nil {
		return nil, err
	} else if info.IsDir() {
		return nil, errLinkedFolder
	} else if info.Mode()&noFile != 0 {
		return nil, errConnection
	}
	return io.ReadAll(io.LimitReader(file, configdoc.SavedLines.Bytes+1))
}

// inWords joins the names of a sentence.
func inWords(words []string) string {
	last := len(words) - 1
	if last == 0 {
		return words[0]
	}
	return strings.Join(words[:last], ", ") + " and " + words[last]
}
