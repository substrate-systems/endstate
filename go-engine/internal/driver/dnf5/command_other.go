//go:build !linux

package dnf5

import (
	"context"
)

func Verify(context.Context, []Package) (map[string]string, error) { return nil, ErrUnavailable }

var rpmkeys = func(context.Context, ...string) (string, error) { return "", ErrUnavailable }

func FromPackage(context.Context, string) bool { return false }

func systemCommand() (runCommand, error) { return nil, ErrUnavailable }
