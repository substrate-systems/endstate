// Copyright 2025 Substrate Systems OU
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package safepath

import (
	"errors"
	"os"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

func isLinkOrReparse(info os.FileInfo) bool {
	if info.Mode()&os.ModeSymlink != 0 {
		return true
	}
	data, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return ok && data.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

// linkText gives what the link at path says, or "" when path is no link. It reads the data
// that the file system keeps for the link and opens nothing else.
func linkText(path string) (string, error) {
	name, err := windows.UTF16PtrFromString(literalPath(path))
	if err != nil {
		return "", err
	}
	link, err := windows.CreateFile(name, windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return "", &os.PathError{Op: "readlink", Path: path, Err: err}
	}
	defer windows.CloseHandle(link)
	data, size := make([]byte, windows.MAXIMUM_REPARSE_DATA_BUFFER_SIZE), uint32(0)
	if err := windows.DeviceIoControl(link, windows.FSCTL_GET_REPARSE_POINT, nil, 0, &data[0], uint32(len(data)), &size, nil); errors.Is(err, windows.ERROR_NOT_A_REPARSE_POINT) {
		return "", nil // Windows shows a file that a cloud service keeps as a link, and has no text for it
	} else if err != nil {
		return "", &os.PathError{Op: "readlink", Path: path, Err: err}
	}
	text, err := windowsLinkText(data[:size])
	if err != nil {
		return "", &os.PathError{Op: "readlink", Path: path, Err: err}
	}
	return text, nil
}

// literalPath gives an absolute, clean path in the form in which Windows changes no name of
// it, so that a look finds what a link names and not another file.
func literalPath(path string) string {
	switch {
	case strings.HasPrefix(path, `\\?\`), strings.HasPrefix(path, `\\.\`):
		return path
	case strings.HasPrefix(path, `\\`):
		return `\\?\UNC\` + path[2:]
	}
	return `\\?\` + path
}
