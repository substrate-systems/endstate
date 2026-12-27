# Design

## Context

The file declarations used by schema-v1 modules follow `capture.files[].across` and name fixed places. Generation-aware modules already have package evidence, path detectors, portable provenance and target-owned mappings. A versioned profile needs both a name the app uses and evidence of the installation that reads it.

GIMP's official Flatpak grants access to the host XDG configuration tree for `GIMP`. The app creates a folder for the release series and can migrate settings from an older profile during first launch. JetBrains uses product-and-version configuration folders and can also import older settings on first launch. [Flathub manifest](https://github.com/flathub/org.gimp.GIMP/blob/a3cccc4ecfccc68d39c58bd810a38968b678771b/org.gimp.GIMP.json) and [JetBrains directory documentation](https://www.jetbrains.com/help/idea/directories-used-by-the-ide-to-store-settings-caches-plugins-and-logs.html).

## Goals

- Bring named settings and assets from supported Windows generations to the installed Linux counterpart.
- Preserve the original Windows generation identities and explicitly accept compatible released fingerprints when a module acquires platform variants.
- Present the same configuration outcome in preview and apply, with a first-launch instruction for an installed app that still needs to create its profile.

## Decisions

1. Keep schema-v3 target-owned mappings. Build them from the released Windows catalogue history and the current Windows variant. Apply the trusted target file list and its capture entry's `includeGlobs` to mapped directory members during action planning, alongside target secret and restore exclusions. A valid snapshot and payload hash establish integrity. They cannot authorize a member the target excludes. Reuse the existing staging, validation, journal and undo path. A resource set validates its transferred directory with `directory-exists`, so it can carry a palette or a brush with a name chosen by the person. The staging and final checks use the same path rules as the existing file checks. The retired ownCloud `preferences` set stays retired. The Linux ownCloud candidate is the ignore list.
2. Reuse package-version and path-instance evidence for a profile whose directory is versioned by the app. Preserve the resolved package identity through the Linux side lane. For apply, installed-host preview and standalone restore, use one config evidence reader for the selected package. Read the Flatpak app's installed ref, scope, version and effective permissions and environment. Keep competing refs and installations distinct. Use the package's documented default profile when that installation exposes it and the available launcher configuration agrees. A detected redirect such as `GIMP3_DIRECTORY` or `idea.config.path`, an unknown launch configuration, or conflicting package evidence leaves the set ineligible. Apply the same qualification to explicitly chosen targets and repeat it after an install. Start with the GIMP 3.2 host profile of the official Flatpak. Extend to another installation type after proving which profile it reads.
3. GIMP's first slice brings resources whose on-disk format has been checked across the supported source and target versions. Keep machine preferences, plug-in state and code outside that Linux mapping. GIMP rewrites its shortcut file at exit, so the first slice leaves that file outside automatic restore to preserve normal undo after use. The initial IDE slice brings IDE-authored editor settings or assets with a proven counterpart. Keep OS-specific keymap selectors, account data, recent workspaces and caches outside those mappings. Enable the existing app-closure check on generations whose writers overwrite settings at shutdown, with the selected package's actual process names.
4. Exercise each module using a captured fixture, a fresh and a populated destination, and revert. Start the real app and verify it reads the restored setting. Include stale and redirected profiles, an explicit stale target, missing and conflicting version evidence, a running writer, and a released Windows capture where one exists. Build a valid source snapshot and payload manifest with an invented out-of-scope nested member to prove the target filter acts independently of hashes.

## Trade-offs

A directory can outlive the app version that created it. Qualifying the profile against the selected installation prevents a restore that writes an obsolete tree and reports success. If the active profile has yet to be created, the user starts and closes the app, then retries that config set. Missing or conflicting package evidence has a visible outcome so the user can keep the save and choose a supported destination.
