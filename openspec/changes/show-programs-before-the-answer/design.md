## A new event type, not an `item`

A client counts `item` events and shows them as the result. The uninstall list names programs otherwise than Winget does, and some of its entries belong to one package or are parts that a save leaves out. An early `item` would count twice. A new type is ignored by every client that does not know it.

## The answer replaces the early list

The engine learns only from the details of Winget which entry belongs to which package. A link from an early program to its later row would thus often be a guess. So every row of the answer replaces what the early list said, and a client counts only these rows.

A client that then took the other programs off the screen would show a person fewer programs than a moment before. It can keep them, apart from the apps and in no count. It keeps a program only when no row of the answer has its name, and no row whose name contains it, or is contained in it, has its version. In doubt it drops the program. A program can still stand there under two names when they have nothing in common. That is a doubled name in a group that is not counted, and nothing is saved or installed from it.

## The save does not rest on the early list

The save reads the uninstall list again after the package managers, as before. Another run can install something while this one waits.

## Order while a run waits

The early events start before the run has the package managers, because reading the list disturbs nobody. So one of them can follow a `waiting` event without an end of the wait.
