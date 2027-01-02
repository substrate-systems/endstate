// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"bytes"
	"encoding/xml"
	"io"
	"strings"
)

// diskutilAnswer reads the plain values of "diskutil info -plist".
func diskutilAnswer(data []byte) map[string]string {
	values := map[string]string{}
	decoder := xml.NewDecoder(io.LimitReader(bytes.NewReader(data), 1<<20))
	key, inKey, text := "", false, ""
	for {
		token, err := decoder.Token()
		if err != nil {
			return values
		}
		switch t := token.(type) {
		case xml.StartElement:
			inKey, text = t.Name.Local == "key", ""
		case xml.CharData:
			text += string(t)
		case xml.EndElement:
			switch name := t.Name.Local; {
			case inKey && name == "key":
				key, inKey = text, false
			case key != "" && (name == "true" || name == "false"):
				values[key], key = name, ""
			case key != "" && (name == "string" || name == "integer"):
				values[key], key = text, ""
			}
		}
	}
}

// macPhysical gives the disk with a volume. A volume of APFS stands on a disk that macOS makes up,
// and the answer names the true one beside it.
func macPhysical(values map[string]string) string {
	if store := values["APFSPhysicalStore"]; strings.HasPrefix(store, "disk") {
		number, _, _ := strings.Cut(strings.TrimPrefix(store, "disk"), "s")
		return "disk" + number
	}
	return values["ParentWholeDisk"]
}

// macConnection tells from the answer of diskutil how a volume is connected.
func macConnection(values map[string]string) string {
	switch bus := strings.ToLower(values["BusProtocol"]); {
	case bus == "disk image":
		return ConnectionUnknown
	case values["Internal"] == "false" || bus == "usb" || bus == "secure digital" || bus == "firewire":
		return ConnectionExternal
	case values["Internal"] == "true":
		return ConnectionInternal
	}
	return ConnectionUnknown
}
