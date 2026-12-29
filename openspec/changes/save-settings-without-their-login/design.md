# Design

## The rule

```jsonc
"secrets": {
  "files": ["%APPDATA%\\Example\\pairs.xml"],
  "withoutLogin": [
    {
      "file": "%APPDATA%\\Example\\pairs.xml", // the same text as in files and in capture.files
      "format": "xml",                         // or json
      "what": "the folder pairs",              // for the sentence
      "setup": "Check both folders of each pair before you start a sync.", // optional, for a setup
      "names": ["Example", "Pair", "Left"],    // each element, attribute or key that may come
      "complete": true,                        // a name that is not listed keeps the file out
      "empty": [{ "name": "Notes", "words": "the notes" }],
      "replace": [{ "match": "\\|pass=[^|]*", "with": "|ask", "words": "the passwords of servers" }],
      "forms": [{ "of": "^ftp:", "is": "^ftp:/*([^:@/]+@)?[^:@]+$" }]
    }
  ]
}
```

A capture reads the file once, parses it, and applies the rule to the parsed values. So another spelling of the same text, an entity or a `\u` escape makes no difference. It then writes the file anew from what it parsed. A comment, a processing instruction, a second document and everything else that is no element, attribute or key does not travel.

| Part | What it does |
|------|--------------|
| `names` | A name that is not listed stays out with all that is in it. With `complete`, it keeps the whole file out. |
| `empty` | Takes out what is in the element, and leaves the element and its attributes. In JSON the key goes. With `unless`, a value or an entry of a list that matches it stays. An entry stays only when each attribute of it stays too. |
| `replace` | Replaces text in each value. `in` limits it to one name. |
| `forms` | A value that matches `of` must match `is`. Else the whole file stays out. |
| `setup` | What a person has to look at in the app before they use the restored file. A setup says it, before the run and after it. |

The engine judges each value that no form is for with the check that it has for addresses. A value with a login that no part of the rule took out keeps the file out.

One more check is for every value, because a rule knows only the addresses that somebody thought of. What still has the form `name:something@place` keeps the file out. Three colons are no part of such a form: the one behind the kind of an address, the one of a drive, and the one before a port, which counts only in a value that a form judged. A variable such as `%REMOTE%` can have the kind of an address, so a colon and an `@` behind it also keep the file out. This refuses a few folders that have no login, such as a shared drive of Google Drive with an `@` in a folder below it (`gdrive:\ann@example.com:Family\@old`). It costs a person the folder pairs in the save, and the save says so. See also *Limits* for an update.

A note, a command and a label have no place in the file. The names of folders and the filters come as the person typed them, because they are the settings. The check for a login looks at them, and knows only addresses. So a password that a person wrote alone into a filter would come too. A name for which the app takes only certain words, like a style, stands in `empty` with these words in `unless`.

The save says each thing that it left out. For a name that the module does not list, it says "settings that Endstate does not know". Only a time that the app writes itself has no words.

At the end, the engine applies the rule to its own result. The result must stay the same, byte for byte, with nothing more to take out. Only then does it write the file. The same question tells, in an update of a save, whether an earlier save has the file in this form.

## Why the file stays in `secrets.files`

Everything that keeps the file out of a save today asks that list: another entry of the module, a link, a second name, an earlier save, an older engine that does not know the new field. The rule is an exception for the one entry of `capture.files` with the same text, and for nothing else.

## FreeFileSync and deleted files

The safe result is a pair that cannot run until the person has signed in, and that never looks like a pair with an empty side.

- An address keeps the server, the folder and the options. Only the password is replaced, by `|pwprompt`. FreeFileSync 12 and later then asks for it. An earlier version ignores the option and cannot sign in.
- FreeFileSync leaves a pair out of a sync when a side could not be reached during the comparison, and when only one side has a folder. It deletes nothing because a source folder is missing.
- `complete` is set for the file with the pairs. An option that Endstate does not know can be one that protects files, such as a filter. FreeFileSync would use its default for it. So the file stays out instead.
- Nothing syncs by itself after a restore. FreeFileSync opens the last session and waits: the person compares the folders and starts the sync. A batch job and a job of RealTimeSync can start alone, and neither is in the save.
- A pair with two good paths can still be wrong on another computer. A sync that mirrors deletes each file that the other folder does not have. So it deletes files when a drive letter is another disk there, and when a source folder is empty or has other files.
- A person can have told FreeFileSync not to ask before a sync, and not to warn when two folders are very different. Both are switched on again in the save. They are a help and no protection: the second question comes only for ten or more changes that are also more than half of all rows.
- So the person has to check both folders of each pair before the first sync. The rule says this in `setup`. A plan gives the sentence as a warning when the save has the pairs, and a run gives it when it writes them. A run that finds the same file on the computer does not repeat it.
- A restore with `copy` replaces the whole file, so a login that the app has on this computer would go with it. When the rule makes the saved file from the file of the computer, the two differ only in what a save never holds. Then the restore writes nothing. Else `setup` names what goes, and the backup has it. A merge of the two files is no way: the parts of a pair without a name have no fixed partner.

## Rejected

- **Take out the element or the pair that has a login.** The person would no longer see where to sign in, and the other side and the options of the pair would be lost.
- **A list of forbidden texts for a file that is otherwise saved as it is.** It knows only the logins that somebody thought of. A free text, such as a command or a note, can hold any login.
- **`portableSettings` for Scoop.** It carries single values of an app that a package manager lists. No package manager lists Scoop.

## Limits

- **An update can take saved folder pairs out.** An update reads a module anew when it takes at least one setting of it from this computer, and what it takes then replaces what the save had (`docs/contracts/cli-json-contract.md`, *When a module counts as read anew*). FreeFileSync has a second settings file, so this is its usual case. When the rule keeps the file of today out, or the file is gone, the save has no folder pairs after the update. `earlier_settings_left_out` names the file, and a copy of the earlier save still has it. When the update takes nothing of the module, as for an app with this one file, the earlier file stays and `earlier_settings_not_found` says so. To keep the proven file in both cases is a later step.
- **The rule is for modules of version 1.** An older engine refuses a module of version 2 or 3 with a field that it does not know, and could not open the save. Nothing checks this yet, so whoever writes such a rule has to.
- Only for a file that `capture.files` names itself, in UTF-8. A folder, a config set and a file that goes to another system have no such rule.
- A validation run writes no file by a rule, since its files hold no settings of an app.
