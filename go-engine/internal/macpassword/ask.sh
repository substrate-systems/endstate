#!/bin/sh
# Endstate: sudo starts this when Homebrew needs the password of the Mac. The answer goes to sudo alone.
cd "${0%/*}" || exit 1
[ ! -e no ] || exit 1 # the person skipped the app, and Homebrew asks again for its next step
set -- '' # sudo gives up by itself after three wrong ones
if [ -e last ]; then
	read -r parent < last
	if [ "$parent" = "$PPID" ]; then set -- 'That password was not right.' # the same sudo asks again
	else /bin/cp again text; echo 43200 > "wait"; : > late; fi # Homebrew came further, and a no costs more now
fi
echo "$PPID" > last
/usr/bin/osascript window.applescript "$(/bin/cat text)" "$(/bin/cat without)" "$1" "$(/bin/cat wait)" 2> said && exit 0
# -128 is a no, or nobody answered in time. Anything else means that the window did not work, and is nobody's answer.
case "$(/bin/cat said)" in *'(-128)'*) : > no ;; esac
exit 1
