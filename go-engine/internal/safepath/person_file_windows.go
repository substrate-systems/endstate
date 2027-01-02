// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

//go:build windows

package safepath

import (
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows"
)

const (
	// Opening or reading a file with one of these brings its content from elsewhere.
	attributeOffline            = 0x1000
	attributeRecallOnOpen       = 0x40000
	attributeRecallOnDataAccess = 0x400000

	// Reparse tags with this bit stand for another file: IsReparseTagNameSurrogate.
	tagNameSurrogate = 0x20000000
)

func attributes(info os.FileInfo) uint32 {
	if data, ok := info.Sys().(*syscall.Win32FileAttributeData); ok {
		return data.FileAttributes
	}
	return 0
}

func leadsElsewhere(path string, info os.FileInfo) bool {
	if info.Mode()&os.ModeSymlink != 0 {
		return true
	}
	if attributes(info)&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 {
		return false
	}
	tag, err := reparseTag(path)
	return err != nil || tag&tagNameSurrogate != 0
}

// reparseTag asks the folder of path for the tag and does not open path.
func reparseTag(path string) (uint32, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return 0, err
	}
	name, err := windows.UTF16PtrFromString(literalPath(absolute))
	if err != nil {
		return 0, err
	}
	var data windows.Win32finddata
	handle, err := windows.FindFirstFile(name, &data)
	if err != nil {
		return 0, err
	}
	defer windows.FindClose(handle)
	return data.Reserved0, nil
}

func cloudOnly(info os.FileInfo) bool {
	return !info.IsDir() && attributes(info)&(attributeOffline|attributeRecallOnOpen|attributeRecallOnDataAccess) != 0
}

// isFile also takes a file that a cloud service manages. Go calls it irregular.
func isFile(info os.FileInfo) bool {
	kind := info.Mode().Type()
	return kind == 0 || kind == os.ModeIrregular && attributes(info)&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
}
