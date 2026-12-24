// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
)

// hashPastMemory reads a file from the disk itself. past is false when the system gave what it
// remembered instead.
func (c *Computer) hashPastMemory(ctx context.Context, path string, progress func(int64)) (sum string, size int64, past bool, err error) {
	file, past, err := c.openPastMemory(path)
	if err != nil {
		return "", 0, false, err
	}
	defer file.Close()
	hash := sha256.New()
	buffer := make([]byte, 1<<20)
	for {
		if ctx.Err() != nil {
			return "", 0, false, ctx.Err()
		}
		n, err := file.Read(buffer)
		hash.Write(buffer[:n])
		size += int64(n)
		if progress != nil && n > 0 {
			progress(int64(n))
		}
		if errors.Is(err, io.EOF) {
			return hex.EncodeToString(hash.Sum(nil)), size, past, nil
		}
		if err != nil {
			return "", 0, false, err
		}
	}
}

// checker reads the entries of the newest list up to the end that it had at the start.
type checker struct {
	file  *os.File
	lines *bufio.Reader
	ctx   context.Context
}

func (x *checker) open(ctx context.Context, folder string, number int) error {
	file, size, err := openList(folder, number)
	if err != nil {
		return err
	}
	x.ctx, x.file, x.lines = ctx, file, bufio.NewReaderSize(io.LimitReader(file, size), maxLineBytes)
	_, err = x.lines.ReadSlice('\n') // the header
	return err
}

func (x *checker) close() { _ = x.file.Close() }

// next gives the next file that is on the disk. The entry is nil when a line is damaged.
func (x *checker) next() (*record, string, version, error) {
	for {
		if x.ctx.Err() != nil {
			return nil, "", version{}, x.ctx.Err()
		}
		line, err := x.lines.ReadSlice('\n')
		if err != nil {
			return nil, "", version{}, err
		}
		var r record
		if decodeRecord(bytes.TrimSuffix(line, []byte("\n")), &r) != nil {
			return nil, "", version{}, nil
		}
		if r.Result != resultCopied && r.Result != resultKept {
			continue
		}
		way, v, err := parseVersion(&r, 0)
		if err != nil {
			return nil, "", version{}, nil
		}
		return &r, way, v, nil
	}
}
