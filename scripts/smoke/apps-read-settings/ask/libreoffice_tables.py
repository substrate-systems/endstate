#!/usr/bin/env python3
"""Ask the side bar of a running LibreOffice Draw which hatches and pictures it offers.

The side bar is asked through the interface that LibreOffice has for its own tests. That
one knows only the windows that LibreOffice draws itself, so the row sets
SAL_USE_VCLPLUGIN=gen.
"""

import time

import uno
from com.sun.star.awt import Point, Size
from com.sun.star.drawing.FillStyle import BITMAP, HATCH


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


CONTEXT = connect()


def service(name):
    return CONTEXT.ServiceManager.createInstanceWithContext(name, CONTEXT)


DESKTOP = service("com.sun.star.frame.Desktop")
TEST = service("org.libreoffice.uitest.UITest")


def drawing():
    for _ in range(5):
        parts = DESKTOP.Components.createEnumeration()
        while parts.hasMoreElements():
            part = parts.nextElement()
            if part.supportsService("com.sun.star.drawing.DrawingDocument") and part.CurrentController:
                return part
        time.sleep(1)
    return DESKTOP.loadComponentFromURL("private:factory/sdraw", "_blank", 0, ())


def state(part):
    return {pair.Name: pair.Value for pair in part.getState()}


def main():
    document = drawing()
    shown = ""
    for name, style in (("hatch", HATCH), ("picture", BITMAP)):
        shape = document.createInstance("com.sun.star.drawing.RectangleShape")
        shape.Position, shape.Size = Point(3000, 3000), Size(5000, 5000)
        document.DrawPages.getByIndex(0).add(shape)
        shape.FillStyle = style
        document.CurrentController.select(shape)
        before = shown
        for _ in range(20):
            time.sleep(0.5)
            shown = state(TEST.getTopFocusWindow().getChild("fillattrhb"))["DisplayText"]
            if shown not in ("", before):
                break
        print(f"{name}: {shown}", flush=True)
    document.setModified(False)


main()
