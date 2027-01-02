// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package safepath

import (
	"slices"
	"testing"
)

func TestAPlaceInWSLIsAlsoTheOneOnTheDrive(t *testing.T) {
	var every []string
	for _, letter := range "ABCDEFGHIJKLMNOPQRSTUVWXYZ" {
		every = append(every, string(letter)+`:\`)
	}
	for place, want := range map[string][]string{
		`\\wsl.localhost\Ubuntu\mnt\c\Users\me\file`:       {`C:\Users\me\file`},
		`\\wsl$\Ubuntu\mnt\c\Users`:                        {`C:\Users`},
		`\\WSL$\Ubuntu\mnt\C\Users`:                        {`C:\Users`},
		`//wsl.localhost/Ubuntu/mnt/d/Data`:                {`D:\Data`},
		`\\?\UNC\wsl.localhost\Ubuntu\mnt\c\Users`:         {`C:\Users`},
		`\\?\GLOBALROOT\Device\P9Rdr\wsl$\Ubuntu\mnt\c\aa`: {`C:\aa`},
		`\\wsl.localhost\Ubuntu\mnt\x\..\c\Users`:          {`C:\Users`},
		`\\wsl.localhost\Ubuntu\mnt\c.\Users`:              {`C:\Users`},
		`\\wsl.localhost\Ubuntu\mnt\c`:                     {`C:\`},
		// another folder than /mnt for the drives, and other ways to them in that Linux
		`\\wsl.localhost\Ubuntu\c\Users`:                       {`C:\Users`},
		`\\wsl.localhost\Ubuntu\drives\of\windows\c\Users`:     {`C:\Users`},
		`\\wsl.localhost\Ubuntu\proc\self\root\mnt\c\Users`:    {`C:\Users`},
		`\\wsl.localhost\docker-desktop\mnt\host\c\Users`:      {`C:\Users`},
		`\\wsl.localhost\Ubuntu\mnt\c\aa\d\file`:               {`C:\aa\d\file`, `D:\file`},
		`\\wsl.localhost\Ubuntu\home\me\c\main.c`:              {`C:\main.c`}, // can be a drive, so it has this name too
		`\\wsl.localhost\Ubuntu\home\me\c`:                     nil,
		`\\wsl.localhost\Ubuntu\home\me\.config\tool\settings`: nil,
		`\\wsl.localhost\Ubuntu\mnt\1\file`:                    nil,
		`\\wsl.localhost\Ubuntu\home`:                          nil,
		`\\wsl.localhost\Ubuntu\home\me\mnt`:                   nil,
		`\\wsl.localhost\Ubuntu\etc`:                           nil,
		// above the drives
		`\\wsl.localhost\Ubuntu\mnt`:                          every,
		`\\wsl.localhost\Ubuntu\mnt\`:                         every,
		`\\wsl$\Ubuntu\MNT.`:                                  every,
		`//wsl.localhost/Ubuntu/mnt`:                          every,
		`\\?\UNC\wsl.localhost\Ubuntu\mnt`:                    every,
		`\\wsl.localhost\Ubuntu\home\..\mnt`:                  every,
		`\\wsl.localhost\docker-desktop\mnt\host`:             every,
		`\\wsl.localhost\docker-desktop\run\desktop\mnt\host`: every,
		`\\wsl.localhost\Ubuntu\mnt\wslg\distro`:              every,
		`\\wsl.localhost\Ubuntu\`:                             every,
		`\\wsl.localhost\Ubuntu`:                              every,
		`\\wsl.localhost`:                                     every,
		`\\server\share\mnt`:                                  nil,
		`\\server\share\mnt\c\Users`:                          nil,
		`C:\mnt\c\Users`:                                      nil,
		`/mnt/c/Users`:                                        nil,
		``:                                                    nil,
	} {
		if got := DrivePlacesInWSL(place); !slices.Equal(got, want) {
			t.Errorf("%s is %q, want %q", place, got, want)
		}
	}
}
