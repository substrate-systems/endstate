// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package bundle

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/manifest"
	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

// PersonalFiles names the disk that got the documents and photos of the person together with
// this setup. It says how many files were chosen and not that they arrived, and it never holds
// the name of a file.
type PersonalFiles struct {
	Disk   string `json:"disk"`
	Folder string `json:"folder"`
	RunID  string `json:"runId"`
	Files  int64  `json:"files"`
	Bytes  int64  `json:"bytes"`
	Date   string `json:"date"`
}

// ErrSharedSetup says that a setup for other people never names a disk of the sender.
var ErrSharedSetup = errors.New("a shared setup does not hold a record of personal files")

const maxMetadataBytes = 16 << 20

// SetPersonalFiles writes record into the metadata of the setup file at path. It keeps every
// other entry and every field that it does not know, and replaces the file in one step.
func SetPersonalFiles(path string, record *PersonalFiles) (resultErr error) {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("setup file: %w", safepath.ErrLinkUnsupported)
	}
	archive, err := zip.OpenReader(path)
	if err != nil {
		return fmt.Errorf("read the setup file: %w", err)
	}
	defer archive.Close()
	temporary, err := os.CreateTemp(filepath.Dir(path), safepath.TemporaryPrefix+"*")
	if err != nil {
		return err
	}
	defer func() {
		_ = temporary.Close()
		if resultErr != nil {
			_ = os.Remove(temporary.Name())
		}
	}()
	writer := zip.NewWriter(temporary)
	found := false
	for _, entry := range archive.File {
		name, err := manifest.BundleEntryPath(entry.Name)
		if err != nil {
			return err
		}
		if name != "metadata.json" {
			if err := writer.Copy(entry); err != nil {
				return err
			}
			continue
		}
		if found {
			return errors.New("the setup file holds its metadata twice")
		}
		found = true
		data, err := metadataWith(entry, record)
		if err != nil {
			return err
		}
		out, err := writer.CreateHeader(&zip.FileHeader{Name: entry.Name, Method: zip.Deflate, Modified: time.Now()})
		if err != nil {
			return err
		}
		if _, err := out.Write(data); err != nil {
			return err
		}
	}
	if !found {
		return errors.New("the setup file has no metadata")
	}
	if err := errors.Join(writer.Close(), temporary.Chmod(info.Mode().Perm()), checkpoint.Flush(temporary.Name(), temporary.Sync), temporary.Close(), archive.Close()); err != nil {
		return err
	}
	return safepath.AtomicRename(temporary.Name(), path)
}

func metadataWith(entry *zip.File, record *PersonalFiles) ([]byte, error) {
	opened, err := entry.Open()
	if err != nil {
		return nil, err
	}
	defer opened.Close()
	data, err := io.ReadAll(io.LimitReader(opened, maxMetadataBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxMetadataBytes {
		return nil, errors.New("the metadata of the setup file are too large")
	}
	var known BundleMetadata
	fields := map[string]json.RawMessage{}
	if err := errors.Join(json.Unmarshal(data, &known), json.Unmarshal(data, &fields)); err != nil {
		return nil, fmt.Errorf("read the metadata of the setup file: %w", err)
	}
	if known.Share {
		return nil, ErrSharedSetup
	}
	if fields["personalFiles"], err = json.Marshal(record); err != nil {
		return nil, err
	}
	out, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	var indented bytes.Buffer
	if err := json.Indent(&indented, out, "", "  "); err != nil {
		return nil, err
	}
	return indented.Bytes(), nil
}
