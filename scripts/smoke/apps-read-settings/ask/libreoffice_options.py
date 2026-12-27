#!/usr/bin/env python3
"""Ask a running LibreOffice for every option of the invented file, and compare."""

import sys
import time
import xml.etree.ElementTree as xml
from pathlib import Path

import uno
from com.sun.star.beans import PropertyValue

FILE = (Path(__file__).resolve().parents[1] / "files/libreoffice-options/config/libreoffice/4/user"
        / "registrymodifications.xcu")
OOR = "{http://openoffice.org/2001/registry}"


def connect():
    here = uno.getComponentContext()
    resolver = here.ServiceManager.createInstanceWithContext(
        "com.sun.star.bridge.UnoUrlResolver", here)
    for _ in range(30):
        try:
            return resolver.resolve(
                "uno:socket,host=127.0.0.1,port=2002;urp;StarOffice.ComponentContext")
        except Exception:  # pylint: disable=broad-except
            time.sleep(1)
    raise SystemExit("LibreOffice does not answer")


def wanted():
    """Give (path, key, value) for each option in the file."""
    for item in xml.parse(FILE).getroot().iter("item"):
        prop = item.find("prop")
        yield item.get(OOR + "path"), prop.get(OOR + "name"), prop.findtext("value") or ""


def main():
    context = connect()
    provider = context.ServiceManager.createInstanceWithContext(
        "com.sun.star.configuration.ConfigurationProvider", context)
    same, other = 0, []
    for path, key, value in wanted():
        try:
            node = provider.createInstanceWithArguments(
                "com.sun.star.configuration.ConfigurationAccess",
                (PropertyValue("nodepath", 0, path, 0),))
            found = getattr(node, key)
            found = str(found).lower() if isinstance(found, bool) else str(found)
        except Exception as error:  # pylint: disable=broad-except
            found = f"no answer, {type(error).__name__}"
        if found == value:
            same += 1
        else:
            other.append(f"{path}/{key} is {found} and not {value}")
    print(f"options as in the file: {same}, others: {len(other)}")
    for line in other:
        print(line)
    return 0


if __name__ == "__main__":
    sys.exit(main())
