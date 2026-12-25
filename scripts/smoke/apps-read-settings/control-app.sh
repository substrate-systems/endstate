#!/bin/sh
# An invented app for the control of check.py. It reads one file, leaves one alone,
# replaces one with its own defaults, and adds a line to one that it has read.
cd "$HOME/.config/control" 2>/dev/null || exit 0
[ -f read.txt ] || exit 0
cat read.txt
printf 'defaults\n' > replaced.txt
cat kept.txt > /dev/null
printf 'one more line\n' >> kept.txt
