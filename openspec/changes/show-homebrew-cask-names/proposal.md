## Why

Homebrew lists an installed cask by its token. So on a Mac a person reads `example-viewer` where every other system shows a name such as "Example Viewer".

## What Changes

- The release takes the first name of each cask from Homebrew's public list, which it already downloads for the descriptions, into `catalog/app-descriptions.json`.
- `capture`, `scan`, `plan`, `apply`, `verify`, `updates` and `profile inspect` show a name for each cask, and all take it from one place in one order: the name in the save, the one in Endstate's package catalogue, the one in the list of the release, and the token.
- Where casks share a name, only one has it alone, and each other one has its token behind it, as in "Example Safe (example-safe@7)".
- The warnings of `capture --update` about two apps that can be one, the warning about apps that wait in a save, and the list of apps that a save could not read have the same names.
- A cask of another tap is saved with its tap, as in `cask:example/tools/example-viewer`. Before, the save had the token alone, and a setup installed the cask that Homebrew's own tap has under this token, which can be another app.
- An older save with the token alone still means the installed cask: `scan` and an update show one app, the update adds the tap, and `apply` and `verify` find the cask.
- A reference with a tap means only the package of that tap, in every command. Before, another package under the same token counted as installed.
- `rollback` removes a Homebrew package only when it is the one that the run installed. Before, it removed the package of any tap that had the name. The record of a run now has the tap when Homebrew took a package without a tap in its reference from another tap than its own.
- A package of another tap has a short name: the one that Homebrew itself gives an installed cask, else the last part of its reference, as in `viewer` for `example/tools/viewer`. A capture saves it as `displayName`, so a new computer shows it too. When another app of the save has this name, the whole name of the package stands behind it.
- An update keeps the tap of a cask that Homebrew cannot read for a while. Before, it added a second row with the token alone. An update also takes out such a second row of an earlier engine, once Homebrew can read the cask.
- One cask that Homebrew cannot read hides no other. Homebrew then gives no version of any cask, and before, `verify` called every cask missing. Now one list says what is installed, and names and versions only add to it.
- When Homebrew does not answer, a rollback fails and its run stays open.
- A cask that Homebrew renamed after its install is one app. Before, a new save had it twice, under both names. While Homebrew has a link under the former name, an update gives a row with that name the reference of today, and takes out the second row of an earlier engine. Without a link, `scan` and an update still show two apps, as before.
- The name is for people only. A new save keeps the token as `displayName` for a cask of Homebrew's own tap, and Endstate still finds, leaves out and updates a cask by its token.
- `capture --update` keeps a `displayName` of the save that says more than the token. Before, the token took its place.
- A cask is an app, also when its name ends with a word such as "SDK", and also in a save that names no `driver` for it.

## Alternatives

- `brew info` on the person's computer also knows the casks of other taps, and `capture` takes their names from it, because it asks for the apps of the casks anyway. But `plan` and `apply` need the names of casks that are not installed, on a new computer that may not have Homebrew yet. The installed list says nothing about those.
- A name in the save would also be there for an engine with an older list. But the name of a saved app takes part in some comparisons, so it would change which app is the same one. A package of a tap has its name in the save all the same, because no list has it. So a module that knows an app by its name can now find such a package, as it does by a name that a person wrote.
- The token behind a name only when an answer has both casks would be shorter in most answers. But an event comes before the whole answer is known, and one cask would have two names in two commands. For a package of another tap Endstate does it all the same: no list has the other packages of its name, and its own name stands in the save.

## Capabilities

### New Capabilities

- `homebrew-cask-names`: which name a person reads for a Homebrew cask, and what it never decides.

## Impact

- The list of a release gets longer by one line for each cask. The engine reads the names once, and only when a row has a cask without a better name.
- The lines of the names have six spaces before them. The release workflow counts the lines of the descriptions by their four spaces, and the desktop app counts the entries of `winget` and `brew`, so neither count changes.
- An older engine ignores the names in a newer list. A newer engine shows the token with an older list.
- A cask that is newer than the release keeps its token.
- An earlier engine saved the whole reference of a package of a tap as its name. The answers show the short name for it, also when a person wrote this text. An update replaces the text only in a row that a capture made.
- A capture makes one more call to Homebrew, beside the others, for the taps, and a list of updates makes two. When Homebrew cannot read a cask, one more asks for the versions of the others. They are not known beside a cask of a tap that is not trusted. When Homebrew lists a cask without a name or a version, one more asks for the folder of the casks, to find former names.
- The rows of `capture`, `scan` and `updates` for a cask of another tap have its tap in `ref`.
- A save with the token alone does not say that the cask is from another tap. So on a new Mac `apply` installs the cask that Homebrew's own tap has under this token, which can be another app, and `plan`, `verify` and `profile inspect` show its name. Every engine before did the same. This stays, because nothing in such a save says that the cask is from another tap. The way out is to save again, or to update the save, on the old Mac.
- A save can have both `cask:x` and `cask:tap/x`, with only the second one installed. An update takes out the first one when a capture made its row, on the computer of the save, and nobody gave it a name. Any other such row stays, because a person can have added it. `verify` then passes both, because a token alone means the installed cask from any tap, and `scan` calls the first one not installed.
- A cask that Homebrew cannot read any more has its token alone in a new save, because Homebrew does not name its tap. So the same can happen with it: a new Mac can get another app. An update keeps the reference of the save when exactly one cask in it has this token. The capture says so in a warning, and a save after a repair of the cask or its tap has the tap.
- `plan`, `apply` and `verify` make one more call to Homebrew when a cask is in the save, and one more for each kind, cask or formula, of which the save has a package of a tap.
- `rollback` makes two more calls to Homebrew for each package, and a third when Homebrew's list does not have the name, because it can be an alias or a former name. An install makes two more after it, to see what it brought. Before an install of a cask or of a package of a tap there are three calls instead of one. `plan` and `verify` make one for all such names of a kind, and up to five more when Homebrew does not know one of them. A rollback leaves a package that an earlier engine installed from another tap for a reference without one, because its record does not have the tap. The preview of a rollback does not ask Homebrew, so it can name a package that then stays.
- Two casks can still look alike when a save has one name for both. A name that a capture wrote counts as one that a person gave, so this can happen after an update too. The references tell them apart.
- On another system, `plan`, `apply` and `verify` can still show the token for an app of a Mac's save: the part that looks for a package for it there takes the name from the save. `scan`, `capture --update` and `profile inspect` show the name.
- The lists of kept saves show the name that the save has, which is the token in a new save. Endstate keeps no saves on macOS yet, so only a file from a Mac brings a cask there.
