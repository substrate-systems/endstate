#!/bin/sh
# Endstate: sudo starts this when Homebrew needs the password of the Mac. The answer goes to sudo alone.
cd "${0%/*}" || exit 1
[ ! -e no ] || exit 1 # the person skipped the app, and Homebrew asks again for its next step
parent='' tries=0
[ ! -e last ] || read -r parent tries < last
if [ "$parent" = "$PPID" ]; then # the same sudo asks again, so the password before was wrong
	tries=$((tries + 1))
	set -- 'That password was not right.'
elif [ "$tries" -ge 3 ]; then
	exit 1 # sudo gave up after three wrong ones
else
	tries=1
	set -- ''
fi
echo "$PPID $tries" > last
/usr/bin/osascript window.applescript "$(/bin/cat text)" "$(/bin/cat without)" "$1" "$(/bin/cat wait)" 2> said && exit 0
# -128 is a no, or nobody answered in time. Anything else means that the window did not work, and is nobody's answer.
case "$(/bin/cat said)" in *'(-128)'*) : > no ;; esac
exit 1
