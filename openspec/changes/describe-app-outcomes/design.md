## Decisions

### 1. One code per app, computed by the engine

The first line that fits decides:

| `outcome` | When |
|---|---|
| `same_app` | the class is `exact`, or the suggestion is marked `sameApp` (the chosen one; before a choice, any) |
| `stand_in` | another suggestion is chosen |
| `partial` | the class is `lossy` |
| `elsewhere` | the catalogue states it for this system |
| `stand_in` | there are suggestions |
| `not_needed`, `no_match` | the catalogue states it for this system |
| `unknown` | nothing explains the app, not even a note |

- **Something to accept:** `reason` says it, such as licence consent. New reason codes would break clients that compare the present ones.
- **No code:** where only a note explains the app, the app shows the note. A native package that Endstate cannot install here has no code either, because there is nothing to accept.
- **`elsewhere`** means the same app from its maker. A note that names another program is no reason for it.
- **`no_match`** says that somebody checked. **`unknown`** says that nobody did, and the app words it as "Endstate does not know yet". No code says that no version exists.
- **Get it yourself, or take another app:** both can be true. The code is then `elsewhere`, `mapping.facts.do` says where to get the app, and `mapping.suggestions[]` in the same row lists the others. A screen shows the suggestions whatever the code. After a choice, `mapping.facts` keeps only `what`.

### 2. One new file in the catalogue

- The revision of a module is a hash of its whole file, and its `validation.jsonc` pins it. Each text in a module would change both.
- One wrong field in `alternatives.json` makes the file unreadable, and the command fails. A text must not have that power.
- A reviewer reads one file. A translation can later be a second file with the same keys.

The cost: whoever changes a note must also check the facts of that app.

```json
{
  "version": 1,
  "apps": [
    { "from": ["winget:Example.Viewer"], "name": "Example Viewer", "what": "Image viewer",
      "on": { "linux": {
        "outcome": "elsewhere",
        "do": "Download it from the maker's site.",
        "sources": { "outcome": "https://viewer.example/linux", "do": "https://viewer.example/linux" } } } }
  ],
  "suggestions": [
    { "platform": "linux", "id": "example-paint", "from": ["winget:Example.Viewer"], "what": "Image editor",
      "lose": "Your saved albums stay behind.",
      "sources": { "lose": "https://paint.example/import" } }
  ]
}
```

An app with a module uses `moduleId` instead of `from` and `name`. The file can state only `elsewhere`, `not_needed` and `no_match`. The result holds no sources.

A loss belongs to a pair of apps. Strawberry replaces a music library for foobar2000 and a streaming service for Qobuz. So a suggestion can have an entry for each app, with `from`. An entry without `from` must be true for every app that the suggestion serves.

### 3. Rules for the texts

- **Who writes:** anyone, through a reviewed pull request. The engine never takes a text from a saved file.
- **Length:** `what` has at most three words, the others one sentence.
- **True:** each claim names the page of the maker or of the package. A claim about the package that Endstate installs rests on that package at its pinned revision or release (its package file, its README), not on a guide for another build of it. For `no_match`, it names the page that was checked. A second person opens the page. Without a source, the claim is left out.
- **Same app:** `sameApp` needs the same program from the same project, whoever built the package.

A missing or damaged text leaves the name and the full note. An untrue text can mislead, but the note is one step away, and nothing installs because of it.

### 4. "Already here"

`plan` looks for suggestions as it looks for planned apps. `installed` appears only when the answer is yes, because "not found" is no proof. With `plan --target` it is absent.

A Flatpak suggestion can also be here as a distribution package. So a suggestion can list its `equivalents`, as a module does.

Endstate itself is stated `not_needed`. The desktop app can count itself as here. The engine must not report it `present`.

### 5. When two rows are one app

Two versions of an app can have one package on one system and two on another. So the package on the target decides, not the module. Where Endstate has no package, both keep their rows. A distribution package that becomes a package already in the plan gets no row, as today.

### 6. Two modules that are not `lossy`

A person reads `partial` as "only part of the app". That is true for 7-Zip, the ID card software and WinRAR. Mullvad Browser and npm arrive whole, so their class becomes `exact`:

- Mullvad Browser then installs without a question. A saved `allowLossy` for it stays valid and does nothing. Its note stays in `mapping.note`, but no longer in the events.
- For npm no plan changes: `nodejs` claims the same packages, comes first and is `exact`.
- Both revisions change, also in `validation.jsonc`. No test names their class.

## Risks

- **Texts go out of date.** The source makes a check quick, and an install always wins over a statement.
- **Windows and macOS have almost no entries.** Their apps show `unknown` until someone writes them. That needs no new code.
