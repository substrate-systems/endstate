#!/usr/bin/env python3
"""Ask a running LibreOffice what it knows, and print one line for each answer."""

import time

import uno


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


def ask(name, question):
    try:
        for answer in question():
            print(f"{name}: {answer}", flush=True)
    except Exception as error:  # pylint: disable=broad-except
        print(f"{name}: no answer, {type(error).__name__} {str(error)[:200]}", flush=True)


CONTEXT = connect()


def service(name):
    return CONTEXT.ServiceManager.createInstanceWithContext(name, CONTEXT)


DESKTOP = service("com.sun.star.frame.Desktop")


def writer():
    parts = DESKTOP.Components.createEnumeration()
    while parts.hasMoreElements():
        part = parts.nextElement()
        if part.supportsService("com.sun.star.text.TextDocument"):
            return part
    raise RuntimeError("no text document is open")


def document():
    yield writer().Text.String.strip()


def autotext():
    groups = service("com.sun.star.text.AutoTextContainer")
    for name in groups.ElementNames:
        yield from groups.getByName(name).Titles


def script(url):
    factory = CONTEXT.getValueByName(
        "/singletons/com.sun.star.script.provider.theMasterScriptProviderFactory")
    provider = factory.createScriptProvider("")
    return provider.getScript(url).invoke((), (), ())[0]


def basic():
    yield script("vnd.sun.star.script:Standard.Invented.Main?language=Basic&location=application")


def python():
    yield script("vnd.sun.star.script:invented.py$main?language=Python&location=user")


def toolbar():
    managers = service("com.sun.star.ui.ModuleUIConfigurationManagerSupplier")
    manager = managers.getUIConfigurationManager("com.sun.star.text.TextDocument")
    toolbars = 3
    for element in manager.getUIElementsInfo(toolbars):
        found = {part.Name: part.Value for part in element}
        if "custom" in found.get("ResourceURL", ""):
            yield found.get("UIName", "")


def colour():
    for name in writer().createInstance("com.sun.star.drawing.ColorTable").ElementNames:
        if "nvented" in name:
            yield name


def dictionary():
    for found in service("com.sun.star.linguistic2.DictionaryList").Dictionaries:
        words = " ".join(entry.DictionaryWord for entry in found.Entries)
        yield f"{found.Name} {words}"[:200]


def template():
    service("com.sun.star.frame.DocumentTemplates").update()
    yield "the list was made again"


for asked in (document, autotext, basic, python, toolbar, colour, dictionary, template):
    ask(asked.__name__, asked)
