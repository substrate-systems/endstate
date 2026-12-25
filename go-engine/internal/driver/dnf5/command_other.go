//go:build !linux

package dnf5

import (
	"context"
)

func Verify(context.Context, []Package) (map[string]string, error) { return nil, ErrUnavailable }

func HasKeys(context.Context) bool { return true }

func systemCommand() (runCommand, error) { return nil, ErrUnavailable }
