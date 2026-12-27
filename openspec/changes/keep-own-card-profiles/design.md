## Context

A restore entry for a directory already carries `exclude` into the save. Endstate uses it when it reads that directory during restore.

## Goals / Non-Goals

Keep card profiles in personal saves. Explain the files during capture and setup. Reading clock settings, applying profiles, and sharing card settings are outside this change.

## Decisions

- A legacy module declares a captured directory, a file pattern, and messages in `keptOnly`. Its directory restore excludes the same pattern. Config sets and single-file restores cannot use this declaration.
- Capture applies the person's choice to the named files. Setup reads file names from the save so it can report kept files even when restore is off. When the person leaves the files out, the answer says that the save does not have them, and not the module's text about keeping them.
- The engine holds the rule itself. Before a plan, apply, rebuild, or restore uses the entries of a save, it adds the pattern of the module to the excludes of each entry of that module. So the notice is true for an old save and for one made by hand.
- An update that did not read the module anew keeps the files byte for byte and gives no warning about them. Only the person's choice leaves them out of it. An update that read the module anew follows the ordinary rules: it has the files that it found, and it warns about replaced and missing ones. An earlier save that the person kept still has the earlier files.
- When an update keeps the files of an older save whose entry has no `exclude`, it adds the pattern to that entry. An engine from 2.31.0 on then leaves the files alone too.
- A link in the directory that leads to a kept file does not go into the save, because a restore would write the file under the name of the link.
- The manifest keeps its existing fields. On Linux, Endstate 2.40.0 loaded a new save and honoured its directory exclusions. On Windows, Endstate 2.40.0 left excluded files alone in `apply`, `restore` and `rebuild`. That run used an invented setup and no save of MSI Afterburner (task 2.4).

## Risks / Trade-offs

- Revert restores the directory from before setup. Its backup contains the files it moved aside, including card profiles changed since setup.
- An engine without this rule leaves the files alone only because of the `exclude` line in the save. If that line is missing, as in some saves of early versions or one made by hand, such an engine writes the files.
- Engines before 2.31.0 read the pattern as plain text, so they can write the files of every save.
- The setup text is short. How to read the clock numbers, and that no way to copy the files back is tested, is in the README.
