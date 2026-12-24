// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package portable

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/configdoc"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
)

// ALSA's hw:<card-id>,<device-number> addresses playback PCMs without
// preserving a card index that can change after a reboot.
var alsaID = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// SoundRoot is where the kernel lists sound cards. Tests replace it.
var SoundRoot = "/proc/asound"

func playbackDevices(root string) ([]string, error) {
	if _, err := os.ReadDir(root); os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	paths, err := filepath.Glob(filepath.Join(root, "card[0-9]*", "pcm[0-9]*p"))
	if err != nil {
		return nil, err
	}
	var devices []string
	for _, path := range paths {
		dev, err := strconv.ParseUint(strings.TrimSuffix(strings.TrimPrefix(filepath.Base(path), "pcm"), "p"), 10, 32)
		if err != nil {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(filepath.Dir(path), "id"))
		if err != nil {
			return nil, err
		}
		id := strings.TrimSpace(string(raw))
		if alsaID.MatchString(id) {
			devices = append(devices, fmt.Sprintf("hw:%s,%d", id, dev))
		}
	}
	return devices, nil
}

// These strings stay in the local journal. A transfer carries only true.
type playbackRoute struct {
	Device *string `json:"device,omitempty"`
	Output *string `json:"output,omitempty"`
}

func (r playbackRoute) encode() json.RawMessage {
	b, _ := json.Marshal(r)
	return b
}

func readRoute(data []byte, t modules.SettingTarget) (playbackRoute, error) {
	var route playbackRoute
	for _, pair := range []struct {
		key  string
		dest **string
	}{{t.Key, &route.Device}, {t.ActivateKey, &route.Output}} {
		entry, err := configdoc.ReadINIEntry(data, t.Section, pair.key)
		if err != nil {
			return route, err
		}
		if entry.Found {
			*pair.dest = &entry.Value
		}
	}
	return route, nil
}

func (r playbackRoute) direct(t modules.SettingTarget) bool {
	if r.Output == nil || *r.Output != t.ActivateValue || r.Device == nil {
		return false
	}
	id := *r.Device
	if unquoted, err := strconv.Unquote(id); err == nil {
		id = unquoted
	}
	return strings.HasPrefix(id, "hw:") && len(id) > 3
}

func selectedRoute(t modules.SettingTarget, device string) json.RawMessage {
	// QSettings quotes values containing a comma, which would otherwise be a list.
	value := strconv.Quote(device)
	return playbackRoute{Device: &value, Output: &t.ActivateValue}.encode()
}

func replaceRoute(data []byte, t modules.SettingTarget, value json.RawMessage, dropSection, openEnd bool) ([]byte, error) {
	var route playbackRoute
	if err := json.Unmarshal(value, &route); err != nil {
		return nil, err
	}
	for _, pair := range []struct {
		key   string
		value *string
	}{{t.Key, route.Device}, {t.ActivateKey, route.Output}} {
		entry, err := configdoc.ReadINIEntry(data, t.Section, pair.key)
		if err != nil {
			return nil, err
		}
		data, err = entry.Replace(pair.value, dropSection, openEnd)
		if err != nil {
			return nil, err
		}
	}
	return data, nil
}
