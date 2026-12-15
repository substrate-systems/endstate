// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package settingscodec

import "testing"

func TestTransformRejectsUnknownCodec(t *testing.T) {
	for _, codec := range []string{"wishful-v1", "git-config-safe-v1"} {
		if _, err := Transform(codec, "${home}/.gitconfig", []byte("[user]\nname = Example\n")); err == nil {
			t.Fatalf("codec %q was accepted", codec)
		}
	}
}
