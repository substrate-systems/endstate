// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package native defines the effects and trust boundaries for administrator package changes.
package native

import (
	"context"
	"errors"
)

var (
	ErrCatalog     = errors.New("native replay needs an administrator-owned catalogue")
	ErrUnavailable = errors.New("trusted system package resources are unavailable")
	ErrUncertain   = errors.New("native transaction outcome is uncertain")
)

// Retain NEVRA and field order for existing RPM receipts and approvals.
type Effect struct {
	NEVRA          string `json:"nevra,omitempty"`
	Action         string `json:"action"`
	Reason         string `json:"reason"`
	Repository     string `json:"repository"`
	Deb            string `json:"deb,omitempty"`
	SHA256         string `json:"sha256,omitempty"`
	ResidualConfig bool   `json:"residualConfig,omitempty"`
}

type Transaction struct {
	Packages []Effect
	Digest   string
	Commit   func(ctx context.Context, digest string) error
	Verify   func(ctx context.Context, effects []Effect) (map[string]string, error)
	Close    func() error
	// MissingKeys is set by a manager that adds no signing key. file, one of keyFiles, has them all.
	MissingKeys func(ctx context.Context, keyFiles []string) (missing []string, file string, err error)
}
