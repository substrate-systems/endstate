## Why

When a Home Manager activation finds a file of the person in the place of one that it
manages, it moves that file to `<file>.endstate-backup` and puts a link there. Endstate
starts the activation but keeps no record of the move. `revert` and `rollback`
report success, the earlier file stays under its new name, and no command names
it. A file that is still there also stops the next activation that has to move
the same file.

## What Changes

This proposal states the gap. The design follows after `undo-every-restore` is
released, and builds on its records. The aim:

- Endstate records each file or folder that an activation will move, before it
  starts the activation.
- `revert` puts it back, or says why it does not. `rollback` names what stays.

## Facts The Design Must Answer

- After `rollback --to` an earlier generation, or after an apply that no longer
  declares the file, Home Manager deletes its link. The target is then missing. It
  is not "still a link".
- Home Manager moves a real folder away too, not only a file.
- A rollback with `--enable-restore` also runs an activation, on three ways: the
  recorded build, the earlier generation, and the flake when the generation is
  gone. So it can move files as well.
- The specification `nix-home-manager-rollback` forbids a configuration rollback
  to read or write the backup folder and the restore journal. The design has to
  change that requirement or stay within it.
- In an apply, the configuration restore releases its lock before the activation
  starts. A record that is written around the activation needs the lock for longer.
- An activation of an earlier version of Endstate has no record. Its moved files
  can only be found by their name.

## Capabilities

### Modified Capabilities

- `nix-home-manager-rollback`: what a rollback says about moved files.
- `apply-restore-envelope`: records and `revert` for the files of an activation.

The specification changes come with the design. `.openspec.yaml` says
`skip_specs: true` until then.
