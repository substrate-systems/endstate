//go:build !linux

package native

import "os"

func CheckExecutable(string) error        { return ErrUnavailable }
func CheckStateDir(string) error          { return ErrUnavailable }
func CheckCatalog(string) error           { return ErrUnavailable }
func OwnedByCurrentUser(os.FileInfo) bool { return false }
