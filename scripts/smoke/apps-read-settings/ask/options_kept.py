#!/usr/bin/env python3
"""Compare a settings file with the invented one, after the app has ended.

    options_kept.py INVENTED_FILE FILE_OF_THE_APP

Every invented option differs from the default of the app. An app that writes its file
anew from what it holds in memory keeps such a value only when it read it.
"""

import configparser
import sys


def options(path):
    """Give {(section, key): value}. Keys before the first section have the section ""."""
    parser = configparser.RawConfigParser(
        strict=False, allow_no_value=True, delimiters=("=",), comment_prefixes=("#", ";"),
        interpolation=None, default_section="\0")
    parser.optionxform = str
    with open(path, encoding="utf-8") as handle:
        parser.read_string("[\1]\n" + handle.read())
    return {("" if section == "\1" else section, key): value
            for section in parser.sections() for key, value in parser.items(section)}


invented, found = options(sys.argv[1]), options(sys.argv[2])
other = [f"{key} is {found.get((section, key), 'gone')} and not {value}"
         for (section, key), value in invented.items() if found.get((section, key)) != value]
added = len(set(found) - set(invented))
print(f"options as in the file: {len(invented) - len(other)}, others: {len(other)}, "
      f"the app wrote more of its own: {'yes' if added else 'no'}")
for line in other:
    print(line)
