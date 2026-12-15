// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package portable

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/registryvalue"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

const defaultApplications = "Default Applications"

// Windows owns UserChoice. Read just the named ProgId and never write this key.
func readURLChoice(target modules.SettingTarget) (*document, error) {
	key := `HKCU\Software\Microsoft\Windows\Shell\Associations\UrlAssociations\` + target.Key + `\UserChoice`
	v, found, _, err := registryvalue.Read(key, "ProgId")
	if err != nil {
		return nil, err
	}
	d := &document{}
	if found && v.Type == "REG_SZ" && strings.EqualFold(v.Data, target.Handler) {
		d.value = json.RawMessage("true")
	}
	return d, nil
}

func mimeAppsFile(home string) (string, error) {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" || !filepath.IsAbs(dir) {
		dir = filepath.Join(home, ".config")
	}
	rel, err := filepath.Rel(home, filepath.Join(dir, "mimeapps.list"))
	if err != nil {
		return "", err
	}
	return safepath.NormalizePortable(filepath.ToSlash(rel))
}

func bindingFor(home string, target modules.SettingTarget) string {
	if target.Format == "xdg-default" {
		target.File, _ = mimeAppsFile(home)
	}
	return binding(target)
}

func installedDesktop(home, handler string) bool {
	data := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) {
		data = filepath.Join(home, ".local/share")
	}
	dirs := os.Getenv("XDG_DATA_DIRS")
	if dirs == "" {
		dirs = "/usr/local/share:/usr/share"
	}
	for _, base := range append([]string{data}, filepath.SplitList(dirs)...) {
		if !filepath.IsAbs(base) {
			continue
		}
		info, err := os.Stat(filepath.Join(base, "applications", handler))
		if err == nil && info.Mode().IsRegular() {
			return true
		}
	}
	return false
}

// A desktop-specific file can override mimeapps.list. Do not claim ownership
// for an inherited default or export a list of the user's other handlers.
func explicitDefault(d *document, target modules.SettingTarget) (json.RawMessage, error) {
	first, _, _ := strings.Cut(d.ini.Value, ";")
	if first != target.Handler {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	actual, err := exec.CommandContext(ctx, "xdg-mime", "query", "default", target.Key).Output()
	if err != nil || strings.TrimSpace(string(actual)) != target.Handler {
		return nil, fmt.Errorf("cannot verify effective desktop association")
	}
	return json.RawMessage("true"), nil
}
