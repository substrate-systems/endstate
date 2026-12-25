## Why

Apply sends every Nix package to add in one `nix profile add`. When one package
fails to build, or two packages ship the same file, Nix commits nothing. Apply
then reports every package in the set as failed. A profile of many programs
installs none of them because of one, and the result does not say which one.

The reported cause can also be wrong. A failed build matches no error anchor, so
the structural fallback labels it `collision`.

The pinned package revision can contain a package that its own build farm never
built. A person's machine then compiles it from source, and may fail. CI
evaluates each catalogue package but does not check that a built copy exists.

## What Changes

- When the one operation fails for a reason that belongs to a package, apply
  finds the packages that cannot be built and the packages whose files collide,
  reports each of those as failed with its own reason, and adds the others in
  one generation switch.
- The generation switch stays atomic. There is still at most one new generation
  per run, and a package is in it or reported as failed.
- A failure of the whole backend (daemon, permission, network, full disk) still
  fails the set, because a retry without one package cannot help.
- A failed build is reported as `build_failed`, and a package whose file another
  package already provides as `file_conflict`. The item message names the other
  package. Raw Nix text stays in `error.detail`.
- CI requires a prebuilt copy, at the pinned revision, of every package that the
  catalogue advertises and whose licence lets the public cache serve it. An
  exception is listed by name with its reason.

## Alternatives

- **One `nix profile add` per package.** Simple, but it makes one generation per
  package, so undo would no longer be one step.
- **Build every package first, then add.** The same result, but every healthy
  run pays for it. The search runs only after a failure.
- **Keep the rule and only name the culprit.** The person must then edit a
  profile to continue. The tool can do that safely itself.

## Limits

A package that fails to build is attempted twice in a failing run: once in the
set and once alone, to prove which one it is.

## Impact

Apply's partial result for Nix packages and two item reasons, so
`docs/contracts/cli-json-contract.md` and `docs/contracts/event-contract.md`
change together. No schema or flag change.
