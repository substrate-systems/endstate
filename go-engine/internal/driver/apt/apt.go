// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package apt uses the system's python3-apt bindings to keep approval tied to
// libapt's actual choices. A separate apt-get simulation cannot guarantee this.
package apt

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/driver/native"
)

//go:embed transaction.py
var transaction string

type Installation struct {
	Effects   []native.Effect   `json:"effects"`
	Instances map[string]string `json:"instances"`
}

type request struct {
	Names    []string        `json:"names,omitempty"`
	Previous *Installation   `json:"previous,omitempty"`
	Effects  []native.Effect `json:"effects,omitempty"`
	Verify   bool            `json:"verify,omitempty"`
	Commit   bool            `json:"commit,omitempty"`
}

type response struct {
	Installation
	Error       string              `json:"error,omitempty"`
	UpdateFirst *native.UpdateFirst `json:"updateFirst,omitempty"`
	NotFound    *native.NotFound    `json:"notFound,omitempty"`
}

func run(ctx context.Context, req request) (response, error) {
	var out response
	python, err := filepath.EvalSymlinks("/usr/bin/python3")
	if err != nil || native.CheckExecutable(python) != nil {
		return out, errors.New("native APT requires the distribution's Python 3 and python3-apt packages")
	}
	data, err := json.Marshal(req)
	if err != nil {
		return out, err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, "-I", "-B", "-c", transaction)
	cmd.Dir = "/"
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C", "DEBIAN_FRONTEND=noninteractive"}
	cmd.Stdin = bytes.NewReader(data)
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 5 * time.Second
	result, err := cmd.Output()
	return read(req, result, err)
}

// read is the answer of the script to req.
func read(req request, result []byte, runErr error) (out response, err error) {
	decodeErr := json.Unmarshal(result, &out)
	if decodeErr == nil && out.UpdateFirst != nil {
		return out, out.UpdateFirst
	}
	if decodeErr == nil && out.NotFound != nil {
		return out, out.NotFound
	}
	if decodeErr == nil && out.Error != "" {
		return out, errors.New(out.Error)
	}
	if runErr != nil || decodeErr != nil {
		failed := errors.New("cannot inspect the system APT cache or package database")
		if req.Commit {
			failed = native.ErrUncertain
		}
		var exit *exec.ExitError
		if errors.As(runErr, &exit) {
			failed = native.Said("APT", failed, exit.Stderr)
		}
		return out, failed
	}
	return out, nil
}

func verify(ctx context.Context, effects []native.Effect) (map[string]string, error) {
	result, err := run(ctx, request{Verify: true, Effects: effects})
	if err == nil && result.Instances == nil {
		err = errors.New("APT returned no verification result")
	}
	return result.Instances, err
}

func Prepare(ctx context.Context, names []string, previous *Installation) (*native.Transaction, error) {
	req := request{Names: slices.Clone(names), Previous: previous}
	preview, err := run(ctx, req)
	if err != nil {
		return nil, err
	}
	if len(preview.Effects) == 0 {
		return nil, errors.New("no changes selected by APT")
	}
	req.Effects = preview.Effects
	raw, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(raw))
	return &native.Transaction{Packages: slices.Clone(req.Effects), Digest: digest, Verify: verify,
		Commit: func(ctx context.Context, approved string) error {
			if approved != digest {
				return errors.New("APT approval does not match the preview")
			}
			locked := req
			locked.Commit = true
			result, err := run(ctx, locked)
			if err == nil && !slices.Equal(result.Effects, req.Effects) {
				return native.ErrUncertain
			}
			return err
		}}, nil
}
