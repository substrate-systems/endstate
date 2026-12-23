## ADDED Requirements

### Requirement: The Result Names A Refused Registry File

A `registry-import` entry that fails its check before the first write SHALL be named in the result and in an event, with the cause. A module's settings carry both in the `message` of their resolution, and any other entry in its row of `results[]` or `restoreItems[]`. When such an entry fails, `apply` and `rebuild` SHALL include the config fields also for input without config payloads. This is the one exception to the rule that omits them.

#### Scenario: Registry file with a line that is refused

- **WHEN** `restore`, `apply` or `rebuild`, or a preview of one, meets an entry whose registry file has a line that the engine does not read
- **THEN** the result and an event give the target of the entry and the line
- **AND** the entries of other modules are restored, and the command succeeds
