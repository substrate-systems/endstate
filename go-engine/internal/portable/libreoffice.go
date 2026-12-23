// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package portable

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"

	"github.com/Artexis10/endstate/go-engine/internal/configdoc"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// The one spelling of a number in LibreOffice's file. LibreOffice also takes
// others from there, but writes this one.
var wholeDecimal = regexp.MustCompile(`^(0|-?[1-9][0-9]*)$`)

// readLibreOffice reads one preference from registrymodifications.xcu, after it
// has looked at all that the module keeps in that file: a value that is not
// understood says that the file is not, so none of the app's preferences is read
// or written then.
func (p placement) readLibreOffice(data []byte, mode os.FileMode, def modules.PortableSettingDef) (*document, error) {
	content := data
	if data == nil {
		content = configdoc.NewXCU()
	}
	doc, err := configdoc.ParseXCU(content)
	if err != nil {
		return nil, err
	}
	for _, other := range p.module.PortableSettings {
		for _, target := range other.Targets {
			if target.Format != modules.FormatLibreOffice {
				continue
			}
			text, found, err := doc.Value(target.Section, target.Key)
			if err != nil {
				return nil, err
			}
			if found && (other.Type == "boolean" && text != "true" && text != "false" || other.Type == "integer" && !wholeDecimal.MatchString(text)) {
				return nil, fmt.Errorf("the settings file holds a value that is not of its type")
			}
		}
	}
	d := &document{data: data, mode: mode, xcu: doc}
	text, found, err := doc.Value(p.target.Section, p.target.Key)
	if err != nil || !found {
		return d, err
	}
	d.value = json.RawMessage(text)
	if def.Type == "choice" {
		if d.value, err = json.Marshal(text); err != nil {
			return nil, err
		}
	}
	if !def.Accepts(d.value) {
		return nil, errUnsupportedValue
	}
	return d, nil
}
