// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package commands

import (
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/Artexis10/endstate/go-engine/internal/modules"
	"github.com/Artexis10/endstate/go-engine/internal/terminal"
)

// guideChapter is a program in the guide.
type guideChapter struct {
	program ExtractedProgram
	rows    []guideRow
	at      map[guideKey]int // of rows
}

type guideKey struct {
	extractRow
	message string
}

type guideRow struct {
	guideKey
	files int
}

func (c *guideChapter) add(file extractFile) {
	key := guideKey{file.row, file.message}
	at, known := c.at[key]
	if !known {
		if c.at == nil {
			c.at = map[guideKey]int{}
		}
		at, c.rows = len(c.rows), append(c.rows, guideRow{guideKey: key})
		c.at[key] = at
	}
	c.rows[at].files++
}

var (
	// homeOfWindows and homeOfUnix are the home folders in a place of a save, with the name of the account.
	homeOfWindows = regexp.MustCompile(`(?i)^(?:[a-z]:)?[\\/]+(?:users|documents and settings)[\\/]+[^\\/]+`)
	homeOfUnix    = regexp.MustCompile(`^(?:/var)?/(?:home|Users)/[^/]+|^/root(?:$|/)`)
)

// oldPlace writes a place of the old computer with a variable for what belongs to the person.
func oldPlace(target, system string) string {
	for from, to := range map[string]string{
		"${home}": "~", "${windows.appdata}": "%APPDATA%", "${windows.localappdata}": "%LOCALAPPDATA%", "${xdg.config}": "~/.config", "${xdg.data}": "~/.local/share",
	} {
		if rest, ok := strings.CutPrefix(target, from); ok {
			target = to + rest
		}
	}
	windows := system == modules.PlatformWindows || strings.HasPrefix(target, "%")
	if !windows {
		if found := homeOfUnix.FindString(target); found != "" {
			return "~" + strings.TrimSuffix("/"+strings.TrimLeft(target[len(found):], "/"), "/")
		}
	}
	if found := homeOfWindows.FindString(target); found != "" {
		target, windows = "%USERPROFILE%"+target[len(found):], true
	}
	if windows {
		target = strings.ReplaceAll(target, "/", `\`)
	}
	return target
}

// fileKind says what a file is, when its ending tells.
func fileKind(name string, registry bool) string {
	ending := strings.ToLower(path.Ext(name))
	if registry || ending == ".reg" {
		return "a registry export, a text with the keys and values of Windows"
	}
	if path.Base(name) == registryValuesSaved {
		return "a list of registry values in JSON"
	}
	switch ending {
	case ".json", ".jsonc", ".ini", ".cfg", ".conf", ".toml", ".yaml", ".yml", ".xml", ".plist", ".properties", ".config":
		return "options as text (" + strings.TrimPrefix(ending, ".") + ")"
	case ".ps1", ".sh", ".bat", ".cmd", ".lua", ".py", ".vim", ".ahk", ".js":
		return "a script"
	case ".txt", ".md":
		return "a text"
	case ".preset", ".style", ".theme":
		return "a preset"
	}
	return ""
}

// inCode shows a text of the save as it is, so that nothing in it counts as a mark of the guide.
func inCode(text string) string {
	return "`" + strings.ReplaceAll(terminal.Line(text), "`", "'") + "`"
}

// guideText writes the guide. A reader knows nothing of Endstate.
func guideText(result *ExtractSettingsResult, chapters []guideChapter) string {
	var out strings.Builder
	say := func(format string, args ...any) { fmt.Fprintf(&out, format, args...) }
	from := "another computer"
	if name := systemName(result.SourceOS); name != "" {
		from = "a computer with " + name
	}
	say("# Settings from %s\n\n", from)
	say("Endstate is a program that saves the settings of other programs and restores them on another computer. This folder has settings files from such a save of %s", from)
	if day := captureDay(result.CapturedAt); day != "" {
		say(", made on %s", day)
	}
	say(". It was written on a computer with %s. Each program has one folder. The files are exact copies of those in the save.\n\n", systemName(result.System))
	say("No program reads this folder. To use a setting, open the file, find the setting, and set it by hand in the program that you use now. Do not copy a file over the settings of a program without a copy of the old ones. You can delete this folder when you no longer need it.\n\n")

	say("## Private data\n\nThese files can hold private data, such as names, addresses and the paths of your files. Look at them before you give them to somebody or to an online service.\n")
	var logins []string
	for _, chapter := range chapters {
		if chapter.program.HoldsLogin {
			logins = append(logins, chapter.program.DisplayName)
		}
	}
	if len(logins) > 0 {
		say("\nEndstate found an internet address with a login in the files of: %s.\n", terminal.Line(strings.Join(logins, ", ")))
	}

	for _, chapter := range chapters {
		say("\n## %s\n\nFolder: %s\n", terminal.Line(chapter.program.DisplayName), inCode(chapter.program.Folder))
		for _, reason := range chapter.program.Reasons {
			say("\n%s\n\n", terminal.Line(reason.Message))
			for _, row := range chapter.rows {
				if row.message != reason.Message {
					continue
				}
				say("- %s", inCode(row.name))
				if strings.HasSuffix(row.name, "/") {
					say(", a folder with %s", countOf(row.files, "file"))
				}
				if row.kind != "" {
					say(", %s", row.kind)
				}
				switch {
				case row.place == "":
					say(". The save does not say where this was.")
				case row.kind != "" && strings.HasPrefix(row.name, registryValuesText):
					say(". From %s.", row.place)
				default:
					say(". On the old computer: %s", inCode(row.place))
				}
				say("\n")
			}
		}
	}
	if len(result.NotWritten) > 0 {
		say("\n## Not in this folder\n\nThe save also has these files, but they could not be written here:\n\n")
		for _, left := range result.NotWritten {
			say("- %s of %s. %s\n", inCode(left.Path), terminal.Line(left.DisplayName), left.Message)
		}
	}
	return out.String()
}

func countOf(count int, what string) string {
	if count != 1 {
		what += "s"
	}
	return fmt.Sprintf("%d %s", count, what)
}
