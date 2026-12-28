## A new event type, not an `item`

A client counts `item` events and shows them as the result. The uninstall list names programs otherwise than Winget does, and some of its entries belong to one package or are parts that a save leaves out. An early `item` would count twice. A new type is ignored by every client that does not know it.

## The client drops the early list

The engine learns only from the details of Winget which entry belongs to which package. A link from an early program to its later row would thus often be a guess. The client drops the whole early list when the first `item` or the answer comes, so nothing can stay twice.

## The save does not rest on the early list

The save reads the uninstall list again after the package managers, as before. Another run can install something while this one waits.

## Order while a run waits

The early events start before the run has the package managers, because reading the list disturbs nobody. So one of them can follow a `waiting` event without an end of the wait.
