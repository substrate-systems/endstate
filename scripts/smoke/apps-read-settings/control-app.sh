#!/bin/sh
# An invented app for the control of check.py. It reads one file, leaves one alone,
# replaces one with its own defaults, and adds a line to one that it has read. At each
# start it makes a file of its own.
mkdir -p "$HOME/.config/control/made"
cd "$HOME/.config/control" || exit 1
printf 'made by the app\n' > made/own.txt
[ -f read.txt ] || exit 0
cat read.txt
printf 'defaults\n' > replaced.txt
cat kept.txt > /dev/null
printf 'one more line\n' >> kept.txt
