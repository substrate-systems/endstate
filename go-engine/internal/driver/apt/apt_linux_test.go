// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package apt

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
)

func TestVerifyForeignArchitecture(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 unavailable")
	}
	// python-apt includes a foreign architecture in Package.name, unlike Package.shortname.
	const fixture = `
import contextlib, os, subprocess, sys
from types import SimpleNamespace as NS
pkg = NS(name="orbit-quill:arch32", fullname="orbit-quill:arch32", shortname="orbit-quill",
         is_installed=True, is_auto_installed=True,
         installed=NS(architecture="arch32", version="4:1~rc-2"))
sys.modules["apt"] = NS(Cache=lambda memonly: contextlib.nullcontext({pkg.name: pkg}))
sys.modules["apt_pkg"] = NS(config=NS(set=lambda *args: None))
subprocess.check_output = lambda *args, **kwargs: "orbit-quill:arch32\torbit-quill:arch32\tii \t4:1~rc-2\n"
os.stat = lambda *args, **kwargs: NS(st_dev=7, st_ino=8, st_ctime_ns=9)
`
	cmd := exec.CommandContext(t.Context(), python, "-I", "-B", "-c", fixture+transaction)
	cmd.Stdin = strings.NewReader(`{"verify":true,"effects":[{"deb":"orbit-quill:arch32=4:1~rc-2","action":"Install"}]}`)
	data, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("verify: %v: %s", err, data)
	}
	var result response
	if err := json.Unmarshal(data, &result); err != nil || result.Instances["orbit-quill:arch32=4:1~rc-2"] != "7:8:9:1" {
		t.Fatalf("verification result = %s, %v", data, err)
	}
}
