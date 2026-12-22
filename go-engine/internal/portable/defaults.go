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

	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/registryvalue"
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

// mimeAppsLocation resolves the XDG config root through the engine's one XDG
// resolver, so an absolute XDG_CONFIG_HOME outside HOME works and a relative
// one is ignored, as the XDG Base Directory specification requires.
func mimeAppsLocation(home string) (root, file string, err error) {
	path, err := config.ResolveEnginePath("${xdg.config}/mimeapps.list", xdgEnvironment(home))
	if err != nil {
		return "", "", err
	}
	// Stay relative to HOME when the root lies inside it, so a missing
	// ~/.config is created on write; an outside root is used as it is.
	if rel, err := filepath.Rel(home, path); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return home, filepath.ToSlash(rel), nil
	}
	return filepath.Dir(path), filepath.Base(path), nil
}

func xdgEnvironment(home string) config.PathEnvironment {
	env := map[string]string{}
	for _, name := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME"} {
		env[name] = os.Getenv(name)
	}
	return config.PathEnvironment{GOOS: "linux", Home: home, Env: env}
}

func bindingFor(home string, target modules.SettingTarget) string {
	if target.Format == "xdg-default" {
		root, file, _ := mimeAppsLocation(home)
		target.File = filepath.Join(root, file)
	}
	return binding(target)
}

func installedDesktop(home, handler string) bool {
	data, err := config.ResolveEnginePath("${xdg.data}", xdgEnvironment(home))
	if err != nil {
		return false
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
	if err != nil {
		return nil, fmt.Errorf("cannot verify effective desktop association")
	}
	if strings.TrimSpace(string(actual)) != target.Handler {
		return nil, fmt.Errorf("%w: another handler is in effect", errUnsupportedValue)
	}
	return json.RawMessage("true"), nil
}
