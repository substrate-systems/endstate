// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Package settingscodec contains the deliberately small semantic transforms
// used by curated Linux settings adapters. Unknown codecs fail closed.
//
// There is no Git config codec: deciding which Git keys carry secrets or run
// commands needs an allow-list of portable keys, not a deny-list, so Git
// settings stay excluded in the Home Manager registry until one exists.
package settingscodec

import "fmt"

const BoundedRegularFileV1 = "bounded-regular-file-v1"

// Supported reports whether this engine can execute a frozen settings codec.
// Registry review still decides which codec may own each target.
func Supported(codec string) bool {
	switch codec {
	case BoundedRegularFileV1, RipgrepPortableArgumentsV1:
		return true
	default:
		_, typed := Typed(codec)
		return typed
	}
}

// TargetSupported binds semantic codecs to their reviewed live layouts. A
// same-named file elsewhere is not implicitly treated as application config.
func TargetSupported(codec, target string) bool {
	switch codec {
	case BoundedRegularFileV1:
		return true
	case RipgrepPortableArgumentsV1:
		return ripgrepTargetSupported(target)
	default:
		typed, ok := Typed(codec)
		return ok && target == typed.Target()
	}
}

func Transform(codec, target string, data []byte) ([]byte, error) {
	if !TargetSupported(codec, target) {
		return nil, fmt.Errorf("settings codec %q does not own target %q", codec, target)
	}
	if typed, ok := Typed(codec); ok {
		value, err := typed.Decode(data)
		if err != nil {
			return nil, err
		}
		return typed.Encode(value)
	}
	switch codec {
	case BoundedRegularFileV1:
		return append([]byte(nil), data...), nil
	case RipgrepPortableArgumentsV1:
		return portableRipgrepArguments(data)
	}
	return nil, fmt.Errorf("settings codec %q is not implemented", codec)
}
