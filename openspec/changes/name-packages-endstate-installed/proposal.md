## Why

The profile that Endstate writes names its elements `p0`, `p1` and so on. The
version parser looks for the element name in the store path, so it finds nothing
for an app that Endstate installed. Discovery and capture then report no version,
and in places show `p0` as the name.

## What Changes

- The parser takes the package name from the requested attribute, and otherwise
  from the store path itself, when no store path carries the element name.
- A store path that leaves the version unclear still gives an empty version. The
  parser does not guess.
- Discovery and capture show the app ID instead of the profile's element name.

## Limits

Apply, and the version evidence for restoring settings, still use the parser that
needs the element name. They keep an empty version for these apps until they move
to the new one.

## Impact

Discovery evidence and the `version` field of a captured Nix app. No schema, flag
or contract change.
