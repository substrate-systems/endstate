// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/commands"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
)

var runFilesFn = commands.RunFiles

const filesUsage = `Usage: endstate files <subcommand> [flags] [--json] [--events jsonl]

Take documents, photos and other files along on a disk to a new computer.

Subcommands:
  places [--path <folder>]
                              List the disks, the copies on them, and the disk that Endstate
                              proposes. With --path, look for a copy in that folder too
  scan [--only <place[,place...]>] [--add <folder>]...
                              List what comes along, what does not, and why. Opens no file
  copy --disk <disk> [--only <place[,place...]>] [--add <folder>]... [--setup <file.endstate>] [--dry-run]
                              Copy the files into the folder Endstate on the disk, then read
                              each one back and compare it with its original
  restore --from <copy> [--to same-folders|own-folder] [--only <place[,place...]>] [--dry-run]
                              Bring the files of a copy into the folders of this computer.
                              Replaces nothing
  undo [--run-id <id>] [--dry-run]
                              Move the files that a restore brought, and that did not change
                              since, into one folder

Places: desktop, documents, pictures, music, videos, downloads, added (the folders of --add).
Without --only, scan and copy take all of them but downloads, and restore takes all.

A run that stopped goes on when the same command runs again. An undo goes on with the --run-id
of its answer; without it, the next undo can take an older restore. The files on the disk are
not locked: anybody who has the disk can read them. Owner, access rights and the tags of a Mac
do not come along.
`

// parseFiles reads a files command. It has a parser of its own because it must refuse each
// option that it does not know, and because --add can stand there more than once.
func parseFiles(p *parsedArgs, args []string) {
	var rest []string
	for i := 0; i < len(args); i++ {
		name, value, joined := strings.Cut(args[i], "=")
		switch {
		case args[i] == "--json":
			p.jsonMode = true
		case args[i] == "--debug-cli":
			p.debugCLI = true
		case args[i] == "--help" || args[i] == "-h":
			p.helpRequested = true
		case name == "--events":
			if !joined && i+1 < len(args) {
				i++
				value = args[i]
			}
			if p.events = value; value != "jsonl" {
				p.filesInvalid = envelope.NewError(envelope.ErrManifestValidationError, "--events takes jsonl. Nothing was changed.")
			}
		default:
			rest = append(rest, args[i])
		}
	}
	if flags, err := commands.ParseFilesFlags(rest); p.filesInvalid == nil {
		p.files, p.filesInvalid = flags, err
	}
}
