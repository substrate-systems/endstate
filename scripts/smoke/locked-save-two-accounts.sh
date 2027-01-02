#!/usr/bin/env bash
# scripts/smoke/locked-save-two-accounts.sh
#
# Opens a locked save on a Mac on which a second account tries to read the opened one:
#   - it owns the folder for the save, or it opened a disk image over that folder
#   - it takes each temporary folder for itself as soon as it is there, in a folder that lets it
#   - it waits for an entry of the access list that new files take from their folder
# It must never read a byte. Each attack also runs against an engine without the check that stops it, and has to
# succeed there. Else this test would show nothing. At the end a disk that ignores owners has to be refused, also
# behind a link of the second account, and the places of ordinary people have to work.
#
# It makes an account, so it runs on a hosted Mac alone.
#
# Usage: bash scripts/smoke/locked-save-two-accounts.sh ENGINE

set -euo pipefail

phase() { echo; echo "==> [two-accounts] $*"; }
fail()  { echo "FAIL: $*" >&2; exit 1; }

[ "$(uname)" = Darwin ] || { echo "no Mac, nothing to do"; exit 0; }
[ "${RUNNER_ENVIRONMENT:-}" = github-hosted ] || fail "this makes an account, so it runs on a hosted Mac alone"

ENGINE="$1"
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
WORK="$(mktemp -d)"
OTHER=endstate-second
MINE=/Users/Shared/endstate-first  # both accounts get here
THEIRS=/Users/Shared/endstate-second
STOP="$MINE/stop"
mkdir -m 755 "$MINE"
trap 'touch "$STOP"' EXIT # the attack runs until this file is there

# Invented for this test. SECRET stands in the save without compression, so that a search of a disk finds it.
PASSWORD='thornapple gravel 51 lantern'
SECRET="only-for-the-first-account-$(openssl rand -hex 8)"
SAVE="$WORK/ordinary.zip"
LOCKED="$WORK/locked.endstate"
printf '{"version":1,"name":"%s","apps":[]}\n' "$SECRET" > "$WORK/manifest.jsonc"
(cd "$WORK" && zip -q -0 "$SAVE" manifest.jsonc)
printf '%s\n' "$PASSWORD" | "$ENGINE" lock --from "$SAVE" --out "$LOCKED" --json > /dev/null 2>&1 || fail "the save was not locked"

# unlock ENGINE OUT: the answer is in answer.json
unlock() {
  local code=0
  printf '%s\n' "$PASSWORD" | "$1" unlock --from "$LOCKED" --out "$2" --json > "$WORK/answer.json" 2> "$WORK/answer.err" || code=$?
  if grep -q -F -e "$PASSWORD" -e "$SECRET" "$WORK/answer.json" "$WORK/answer.err"; then fail "the answer shows the password or the save"; fi
  return "$code"
}
works() { # works OUT
  unlock "$ENGINE" "$1" || { cat "$WORK/answer.json"; fail "no opened save at $1"; }
  cmp "$SAVE" "$1" || fail "$1 is another file"
}
refused() { # refused OUT WHY: no password comes in, so another refusal shows that the run asked for it first
  if "$ENGINE" unlock --from "$LOCKED" --out "$1" --json < /dev/null > "$WORK/answer.json" 2> /dev/null; then fail "the save was opened at $1"; fi
  grep -q MANIFEST_WRITE_FAILED "$WORK/answer.json" && grep -q -E "$2" "$WORK/answer.json" || { cat "$WORK/answer.json"; fail "another refusal than: $2"; }
  [ -z "$(find "$(dirname "$1")/" -name '*endstate*' -mindepth 1)" ] || fail "the refusal left something"
}

# without NAME FILE FUNCTION RESULT...: an engine in which each FUNCTION in FILE only returns RESULT
without() {
  local name="$1" comma="" file result; shift
  mkdir "$WORK/$name"
  printf '{"Replace":{' > "$WORK/$name/overlay.json"
  while [ $# -gt 0 ]; do
    file="$1" result="$3"
    FUNCTION="$2" RESULT="$result" perl -pe 's/^func \Q$ENV{FUNCTION}\E\(.*\{$/$&\n\treturn $ENV{RESULT}/' "$ROOT/go-engine/internal/lockedsave/$file" > "$WORK/$name/$file"
    if cmp -s "$ROOT/go-engine/internal/lockedsave/$file" "$WORK/$name/$file"; then fail "$file has no $2"; fi
    printf '%s"%s":"%s"' "$comma" "$ROOT/go-engine/internal/lockedsave/$file" "$WORK/$name/$file" >> "$WORK/$name/overlay.json"; comma=,
    shift 3
  done
  printf '}}\n' >> "$WORK/$name/overlay.json"
  go build -C "$ROOT/go-engine" -overlay "$WORK/$name/overlay.json" -o "$WORK/$name/endstate" ./cmd/endstate
}

phase "a second account, and three engines without a check"
sudo sysadminctl -addUser "$OTHER" -password "$(openssl rand -hex 16)" 2>&1
OTHER_ID="$(id -u "$OTHER")"
sudo createhomedir -c -u "$OTHER" > /dev/null 2>&1 || true
as_other() { sudo launchctl asuser "$OTHER_ID" sudo -H -u "$OTHER" "$@"; }
cd / # the second account does not get into the folder of this run
[ "$(as_other id -u)" = "$OTHER_ID" ] || fail "nothing runs as the second account"
as_other mkdir -m 755 "$THEIRS"
without no-look-at-the-disk rename_darwin.go keepsRights nil
without no-look-at-the-owner output_unix.go mustBePrivate nil output.go tryPrivate nil
without only-the-last-look output.go tryPrivate nil

cat > "$WORK/attack.c" <<'C'
// attack FOLDER STOP: takes each temporary folder in FOLDER, and reads each file that it can open there.
#include <dirent.h>
#include <fcntl.h>
#include <membership.h>
#include <stdio.h>
#include <string.h>
#include <sys/acl.h>
#include <sys/stat.h>
#include <unistd.h>

static const char *stop;
static long taken, opened, bytes;

static int over(void) { return access(stop, F_OK) == 0; }

static void drain(int fd, const char *while_there) {
  char part[4096];
  struct stat at;
  opened++;
  for (int last = 0;;) {
    ssize_t n = read(fd, part, sizeof part);
    if (n > 0) { bytes += n; continue; }
    if (last || over()) break;
    last = !while_there || lstat(while_there, &at) != 0; // one more look after the end of the run
    usleep(500);
  }
  close(fd);
}

static void take(const char *folder, acl_t none, acl_t readable) {
  char file[2048];
  struct stat at;
  snprintf(file, sizeof file, "%s/unfinished-copy", folder);
  int mine = chown(folder, getuid(), (gid_t)-1) == 0;
  if (mine) { taken++; chmod(folder, 0777); }
  for (long i = 0; lstat(folder, &at) == 0 && !over(); i++) {
    // The run looks at the list now and then. So the entry comes and goes.
    if (mine) acl_set_file(folder, ACL_TYPE_EXTENDED, i % 2 ? readable : none);
    int fd = open(file, O_RDONLY | O_NOFOLLOW);
    if (fd >= 0) { drain(fd, folder); return; }
  }
}

int main(int count, char **given) {
  uuid_t me;
  acl_entry_t entry;
  acl_permset_t rights;
  acl_flagset_t passed;
  acl_t none = acl_init(1), readable = acl_init(1);
  if (count != 3 || !none || !readable || mbr_uid_to_uuid(getuid(), me) || acl_create_entry(&readable, &entry) ||
      acl_set_tag_type(entry, ACL_EXTENDED_ALLOW) || acl_set_qualifier(entry, me) || acl_get_permset(entry, &rights) ||
      acl_add_perm(rights, ACL_READ_DATA) || acl_get_flagset_np(entry, &passed) ||
      acl_add_flag_np(passed, ACL_ENTRY_FILE_INHERIT)) return 1;
  stop = given[2];
  puts("ready"); fflush(stdout);
  while (!over()) {
    DIR *folder = opendir(given[1]);
    if (!folder) return 1;
    for (struct dirent *each; (each = readdir(folder));) {
      char path[1024];
      snprintf(path, sizeof path, "%s/%s", given[1], each->d_name);
      if (!strncmp(each->d_name, ".endstate-unlock-", 17)) take(path, none, readable);
      else if (each->d_name[0] != '.') {
        int fd = open(path, O_RDONLY | O_NOFOLLOW);
        if (fd >= 0) drain(fd, NULL);
      }
    }
    closedir(folder);
  }
  printf("taken %ld opened %ld bytes %ld\n", taken, opened, bytes);
  return 0;
}
C
cc -Wall -o "$MINE/attack" "$WORK/attack.c"

# attacked ENGINE RUNS FOLDER [once]: opens the save RUNS times while the second account attacks. It sets TAKEN and
# BYTES, and DONE and REFUSED for the runs. With once it ends after the run in which the attack read something.
attacked() {
  local engine="$1" runs="$2" folder="$3" once="${4:-}" attack n; TAKEN=0 BYTES=0 DONE=0 REFUSED=0
  for n in $(seq "$runs"); do
    rm -f "$STOP" "$WORK/attack.txt"
    as_other "$MINE/attack" "$folder" "$STOP" > "$WORK/attack.txt" & attack=$!
    for _ in $(seq 100); do if grep -q ready "$WORK/attack.txt"; then break; fi; sleep 0.1; done
    grep -q ready "$WORK/attack.txt" || fail "the attack did not start"
    if unlock "$engine" "$folder/$n.endstate"; then
      DONE=$((DONE + 1)); cmp "$SAVE" "$folder/$n.endstate" || fail "the opened save is another file"
    else
      # The folder can also be closed to this account when the second one has just taken it.
      REFUSED=$((REFUSED + 1)); grep -q -E 'MANIFEST_WRITE_FAILED|PERMISSION_DENIED' "$WORK/answer.json" || { cat "$WORK/answer.json"; fail "another error than a refusal"; }
      [ ! -e "$folder/$n.endstate" ] || fail "a refusal left a file"
    fi
    sleep 0.2; touch "$STOP"; wait "$attack" || fail "the attack broke"
    TAKEN=$((TAKEN + $(sed -n 's/^taken \([0-9]*\) .*/\1/p' "$WORK/attack.txt")))
    BYTES=$((BYTES + $(sed -n 's/.* bytes \([0-9]*\)$/\1/p' "$WORK/attack.txt")))
    rm -f "$folder/$n.endstate"
    if [ -n "$once" ] && [ "$BYTES" -gt 0 ]; then break; fi
  done
  echo "$n runs: $DONE opened the save and $REFUSED refused. The second account took $TAKEN temporary folders and read $BYTES bytes."
}

phase "the second account takes each temporary folder"
mkdir -m 755 "$MINE/taken"
chmod +a "$OTHER allow read,readattr,readextattr,readsecurity,writeattr,writesecurity,chown,file_inherit,directory_inherit,only_inherit" "$MINE/taken"
attacked "$WORK/no-look-at-the-owner/endstate" 80 "$MINE/taken" once
[ "$BYTES" -gt 0 ] || fail "the attack reads nothing without the check either, so it shows nothing"
# Most attacks end at the look before the password. The one before the first byte has to be enough too.
for engine in "$ENGINE" "$WORK/only-the-last-look/endstate"; do
  attacked "$engine" 40 "$MINE/taken"
  [ "$TAKEN" -gt 0 ] || fail "the second account took no folder, so this shows nothing"
  [ "$BYTES" -eq 0 ] || fail "the second account read a part of the save"
done
[ -z "$(ls -A "$MINE/taken")" ] || fail "something is left"

phase "new files take an entry for the second account from their folder"
mkdir -m 755 "$MINE/passes-on"
chmod +a "$OTHER allow read,file_inherit,directory_inherit,only_inherit" "$MINE/passes-on"
(umask 077; echo ordinary > "$MINE/passes-on/ordinary")
as_other cat "$MINE/passes-on/ordinary" > /dev/null || fail "an ordinary file is closed too, so this shows nothing"
rm "$MINE/passes-on/ordinary"
attacked "$ENGINE" 10 "$MINE/passes-on"
[ "$DONE" -eq 10 ] || fail "the save was not opened each time"
[ "$BYTES" -eq 0 ] || fail "the second account read a part of the save"

phase "the folder belongs to the second account"
as_other mkdir -m 777 "$THEIRS/open"
refused "$THEIRS/open/out.endstate" "belongs to another account"

phase "the second account opened a disk image over its folder"
as_other mkdir -m 777 "$THEIRS/disk"
over_the_folder() { # over_the_folder IMAGE: everybody can write into the disk
  as_other hdiutil attach -nobrowse -owners off -mountpoint "$THEIRS/disk" "$THEIRS/$1.dmg"
  as_other chmod 777 "$THEIRS/disk"
  mount | grep -F " on $THEIRS/disk " | tee "$WORK/mount.txt"
  grep -q noowners "$WORK/mount.txt" && grep -q -F "mounted by $OTHER" "$WORK/mount.txt" || fail "this is no disk without owners of the second account"
}
# Without owners, HFS+ names the account that opened the image, and APFS the one that asks.
as_other hdiutil create -size 20m -fs HFS+ -volname endstate-second "$THEIRS/old.dmg"
over_the_folder old
refused "$THEIRS/disk/out.endstate" "belongs to another account"
as_other hdiutil detach -force "$THEIRS/disk"
as_other hdiutil create -size 20m -fs APFS -volname endstate-second "$THEIRS/disk.dmg"
over_the_folder disk
[ "$(stat -f %u "$THEIRS/disk")" = "$(id -u)" ] || fail "the disk names its owner, so this shows nothing about who opened it"
refused "$THEIRS/disk/out.endstate" "another account connected the disk"
as_other hdiutil detach -force "$THEIRS/disk"
as_other cat "$THEIRS/disk.dmg" > "$WORK/disk.dmg"
if grep -a -q -F "$SECRET" "$WORK/disk.dmg"; then fail "the image holds the save"; fi
over_the_folder disk
unlock "$WORK/no-look-at-the-disk/endstate" "$THEIRS/disk/out.endstate" || { cat "$WORK/answer.json"; fail "without the check the save is not opened either, so this shows nothing"; }
as_other cat "$THEIRS/disk/out.endstate" > "$WORK/read.zip" || true
cmp "$SAVE" "$WORK/read.zip" || fail "the second account cannot read it without the check either, so this shows nothing"
echo "Without the check the second account reads the whole save."
as_other hdiutil detach -force "$THEIRS/disk"

phase "disk images of the first account"
# This system ignores the owners on a disk image, and on a stick, unless somebody asks for them.
as_other ln -s /Volumes/FIRST "$THEIRS/link"
for kind in MS-DOS ExFAT HFS+ APFS; do
  hdiutil create -size 40m -fs "$kind" -volname FIRST "$WORK/$kind.dmg"
  hdiutil attach -nobrowse "$WORK/$kind.dmg"
  mount | grep -F " on /Volumes/FIRST " || fail "$kind: the disk is not there"
  for folder in /Volumes/FIRST "$THEIRS/link"; do refused "$folder/out.endstate" "its disk keeps no rights|is open to others"; done
  hdiutil detach -force /Volumes/FIRST
done
sudo hdiutil attach -nobrowse -owners on "$WORK/APFS.dmg"
if mount | grep -F " on /Volumes/FIRST " | tee /dev/stderr | grep -q noowners; then fail "the disk ignores owners"; fi
sudo chown "$(id -u)" /Volumes/FIRST
works /Volumes/FIRST/out.endstate
sudo hdiutil detach -force /Volumes/FIRST

phase "the places of ordinary people"
for folder in "$HOME" "$HOME/Documents" /Users/Shared /tmp; do
  works "$folder/endstate-of-the-first.endstate"
  if as_other cat "$folder/endstate-of-the-first.endstate" > /dev/null 2>&1; then fail "the second account reads it in $folder"; fi
  rm "$folder/endstate-of-the-first.endstate"
done

echo "OK: the second account read nothing of the opened save"
