// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package personalfiles

import (
	"io"
	"unsafe"
)

const alignment = 4096 // of the largest sector that disks have

// alignedReader reads whole sectors into memory that starts at a whole sector, which is the
// only form in which a system reads past its own memory.
type alignedReader struct {
	source io.ReadCloser
	buffer []byte
	rest   []byte
	err    error
}

func newAlignedReader(source io.ReadCloser) *alignedReader {
	memory := make([]byte, 1<<20+alignment)
	shift := (alignment - int(uintptr(unsafe.Pointer(&memory[0]))%alignment)) % alignment
	return &alignedReader{source: source, buffer: memory[shift : shift+1<<20]}
}

func (r *alignedReader) Read(into []byte) (int, error) {
	if len(r.rest) == 0 {
		if r.err != nil {
			return 0, r.err
		}
		n, err := r.source.Read(r.buffer)
		r.rest, r.err = r.buffer[:n], err
		if err == nil && n%alignment != 0 {
			r.err = io.EOF // only the end of a file gives a part of a sector
		}
		if n == 0 {
			if r.err == nil {
				r.err = io.ErrNoProgress
			}
			return 0, r.err
		}
	}
	n := copy(into, r.rest)
	r.rest = r.rest[n:]
	return n, nil
}

func (r *alignedReader) Close() error { return r.source.Close() }
