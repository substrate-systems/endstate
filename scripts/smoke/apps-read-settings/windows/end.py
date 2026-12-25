#!/usr/bin/env python3
"""End a running LibreOffice in the regular way, without a question about its documents."""

import uno

here = uno.getComponentContext()
resolver = here.ServiceManager.createInstanceWithContext(
    "com.sun.star.bridge.UnoUrlResolver", here)
context = resolver.resolve(
    "uno:socket,host=127.0.0.1,port=2002;urp;StarOffice.ComponentContext")
desktop = context.ServiceManager.createInstanceWithContext(
    "com.sun.star.frame.Desktop", context)
parts = desktop.Components.createEnumeration()
while parts.hasMoreElements():
    part = parts.nextElement()
    if hasattr(part, "setModified"):
        part.setModified(False)
try:
    print("end:", desktop.terminate(), flush=True)
except Exception as error:  # pylint: disable=broad-except
    # The connection can close before the answer comes.
    print("end:", type(error).__name__, flush=True)
