## ADDED Requirements

### Requirement: Module schema v3 declares explicit platform variants
The module loader SHALL accept `moduleSchemaVersion: 3` modules with a `platforms` object keyed by supported host operating systems. Portable module identity and shared presentation metadata SHALL remain common, while each platform variant SHALL own its executable match, detection, capture, generation, restore, verification, secret, path, and realization declarations. Schema-v3 modules SHALL NOT mix platform variants with legacy flat executable declarations.

#### Scenario: One app declares Windows and Linux variants
- **WHEN** a schema-v3 module declares `platforms.windows` and `platforms.linux`
- **THEN** the engine SHALL expose one portable module ID with two explicit platform variants
- **AND** each host SHALL load only the executable declaration for its own platform

#### Scenario: Unsupported platform is inert
- **WHEN** a schema-v3 module has no variant for the host platform
- **THEN** the module SHALL perform no detection, capture, restore, or verification on that host

#### Scenario: Mixed flat and platform declarations are rejected
- **WHEN** a schema-v3 module declares both `platforms` and a legacy top-level matcher, capture, restore, verify, secrets, or config block
- **THEN** catalog validation SHALL reject the module with a structured schema error

### Requirement: Existing flat modules remain valid and Windows-scoped
Existing schema-v1 and schema-v2 modules SHALL continue to load without modification and SHALL be interpreted as Windows variants only. They SHALL NOT run on Linux or Darwin unless migrated to schema v3 with an explicit variant.

#### Scenario: Existing Windows catalog loads unchanged
- **WHEN** the engine loads an existing flat schema-v1 or schema-v2 module on Windows
- **THEN** its matching, capture, restore, verification, secret, and generation behavior SHALL remain unchanged

#### Scenario: Windows path does not accidentally match on Linux
- **WHEN** a flat legacy module contains a path that happens to exist or expand on a Linux host
- **THEN** the module SHALL remain inert because its implicit platform is Windows

### Requirement: Platform qualifies configuration generation identity and provenance
For a schema-v3 module, generation identity SHALL be `<moduleId>/<platform>/<configSetId>/<generationId>`. The engine SHALL include the platform variant's canonical definition in generation fingerprints and module provenance, and SHALL require non-empty source-platform evidence for every schema-v3 capture.

#### Scenario: Same generation names on two platforms are distinct
- **WHEN** Windows and Linux variants both declare config set `preferences` generation `g1`
- **THEN** the engine SHALL treat the generations as distinct platform-qualified identities
- **AND** their fingerprints SHALL be computed from their own variant definitions

#### Scenario: Missing source platform is invalid
- **WHEN** a schema-v3 config capture omits its source platform or variant evidence
- **THEN** manifest/provenance validation SHALL reject the capture
- **AND** it SHALL NOT reinterpret it as a legacy unverified capture

### Requirement: Platform paths use engine-owned coordinates
Schema-v3 module paths SHALL use documented engine-owned coordinates for the user home, XDG config/data/state/cache roots, and other supported platform roots. The engine SHALL supply documented XDG defaults when an environment variable is absent, canonicalize the result, and apply traversal, containment, symlink, and secret validation after expansion. Authored shell evaluation SHALL NOT be supported.

#### Scenario: XDG config default is used
- **WHEN** a Linux module references the XDG config coordinate and `XDG_CONFIG_HOME` is unset
- **THEN** the engine SHALL resolve it beneath `$HOME/.config`
- **AND** the module author SHALL NOT need to embed shell fallback syntax

#### Scenario: Custom XDG root is honored
- **WHEN** `XDG_CONFIG_HOME` is set to an absolute user-owned directory
- **THEN** the engine SHALL resolve the coordinate to that directory
- **AND** it SHALL apply the same host-path safety checks as the default

#### Scenario: Shell expression is rejected
- **WHEN** a schema-v3 path contains command substitution or unsupported shell fallback syntax
- **THEN** catalog validation SHALL reject it rather than executing or partially expanding it

### Requirement: Live settings capture does not require prior Endstate or Home Manager history
An explicit Linux platform variant SHALL be able to detect and capture its supported live configuration from the ordinary user environment even when Endstate did not install the application, create the files, activate Home Manager, or record a Provisioning Generation. Capture SHALL use the platform variant's current trusted rules and SHALL preserve the required source-generation/platform provenance.

#### Scenario: Existing dotfile is captured on a fresh Endstate install
- **WHEN** a supported Linux application config exists at a declared coordinate and no Endstate history exists
- **THEN** the module SHALL be offered as a settings candidate
- **AND** selected capture SHALL collect the allowed payload with platform-qualified provenance

#### Scenario: Home Manager history remains useful but not required
- **WHEN** prior Endstate Home Manager history identifies typed settings and live module capture also finds supported opaque config
- **THEN** capture SHALL reconcile both without requiring either one to replace the other
- **AND** it SHALL not duplicate ownership of the same declared target

### Requirement: Every platform variant declares its settings realization strategy
Each executable platform variant SHALL explicitly declare either `home-manager` or `endstate-restore` as its strategy. The engine SHALL NOT infer the strategy from file extension or host state. `home-manager` SHALL compile typed settings or captured file placements into an inspectable Home Manager module that Endstate generates. `endstate-restore` SHALL use the existing restore path with explicit consent, backup, validation, journalling, and revert.

#### Scenario: Home Manager variant activates declaratively
- **WHEN** a selected Linux variant declares `home-manager`, configuration changes are enabled, and Endstate owns or may safely create the generated Home Manager activation
- **THEN** apply SHALL stage the declared settings into the inspectable generated configuration
- **AND** it SHALL record the resulting Home Manager generation

#### Scenario: Opaque config uses safe restore
- **WHEN** a selected Linux variant declares `endstate-restore`
- **THEN** apply SHALL require the existing restore consent
- **AND** it SHALL back up prior targets, validate the staged result, record the journal, verify, and support explicit revert

#### Scenario: Strategy is not inferred
- **WHEN** a platform variant omits its realization strategy
- **THEN** catalog validation SHALL reject the executable settings lane

#### Scenario: Captured Home Manager files use their declared writer
- **WHEN** apply selects a compatible trusted `home-manager` generation with supported file placements
- **THEN** shared staging SHALL validate its captured payload before the generated Home Manager input consumes it
- **AND** direct restore SHALL NOT copy those targets or create their direct transaction
- **AND** successful result rows SHALL require the actual activation and target-content outcome

#### Scenario: Capture preserves generation authority for either writer
- **WHEN** a selected bound Linux adapter captures settings for either declared strategy
- **THEN** capture SHALL preserve its generation payload, source platform, and immutable module snapshot
- **AND** it SHALL NOT create duplicate ownership through a second serialized file declaration

#### Scenario: Unsupported placement does not infer another strategy
- **WHEN** a captured Home Manager generation contains an operation that its placement bridge cannot represent
- **THEN** that set SHALL report `settings_strategy_unavailable` without direct mutation
- **AND** independent supported settings and package work SHALL remain eligible

#### Scenario: Captured typed settings use their program option
- **WHEN** apply selects a trusted `home-manager` generation bound to a `typed-roundtrip` adapter
- **THEN** the generated typed module SHALL set the program's settings option from the staged canonical payload instead of placing the payload file
- **AND** if the explicit configuration also defines that program, the engine SHALL remove only that typed set before the combined activation's collision check
- **AND** the removed set SHALL report failed with `target_collision` and the explicit activation SHALL continue

#### Scenario: Built activation does not reproduce captured typed values
- **WHEN** the built target of a captured typed setting does not decode to the captured value
- **THEN** apply SHALL withhold the captured activation with `settings_strategy_unavailable` before any settings writer runs
- **AND** every captured Home Manager set in that activation SHALL report skipped while the explicit activation, direct restores, and package outcomes continue

#### Scenario: Explicit flake does not inherit captured module ownership
- **WHEN** captured placements or typed settings require composition into an explicitly declared Home Manager flake
- **THEN** their result rows SHALL report skipped with `home_manager_import_required` and a stable module reference in remediation
- **AND** a set whose live files hold the captured content, in apply after the explicit activation, SHALL report skipped with `already_up_to_date` instead
- **AND** the engine SHALL NOT edit the flake or label its owner external without observed evidence
- **AND** an independent explicit activation SHALL NOT make those captured rows successful

#### Scenario: Standalone restore cannot substitute a direct writer
- **WHEN** standalone restore selects a captured Home Manager set without an activation backend
- **THEN** it SHALL skip that set with remediation to use apply or rebuild
- **AND** independent direct restore sets SHALL continue normally

### Requirement: Selected settings writers reject known Home Manager target collisions
The engine SHALL include the selected Home Manager activation's targets in its existing concrete-claim collision check alongside direct restore owners. Known exact and parent/child overlaps SHALL prevent both conflicting settings owners from mutating their targets. A blocked Home Manager target SHALL suppress the whole selected activation while preserving unrelated direct restore and package outcomes.

#### Scenario: Home Manager preparation projects targets
- **WHEN** the engine prepares a selected Home Manager configuration
- **THEN** it SHALL keep target evidence ephemeral and separate from persisted provenance and expected file contents
- **AND** native projection SHALL use enabled, nonrecursive declarations and evaluated target paths from the selected configuration
- **AND** it SHALL use the frozen lock graph and a matching activation derivation
- **AND** preview SHALL use the same target interpretation without building
- **AND** recursive declarations SHALL NOT grant ownership of the entire directory

#### Scenario: A selected GNOME value overlaps Home Manager dconf settings
- **WHEN** a selected GNOME value and the evaluated `dconf.settings` of a selected Home Manager input set the same key
- **THEN** both owners SHALL report `target_collision` before any settings writer runs
- **AND** a Home Manager key in the same directory with another name SHALL NOT block the value

#### Scenario: Apply checks the built activation
- **WHEN** a real apply checks Home Manager claims, including recursive declarations and activation-only inputs
- **THEN** the exact leaves of the built activation package's `home-files` tree SHALL replace the evaluated targets
- **AND** each leaf SHALL map to the same relative path under the home directory that activation inherits
- **AND** a link leaf SHALL claim one placement and SHALL NOT claim its referent

#### Scenario: Direct restore overlaps a selected Home Manager target
- **WHEN** direct restore and a selected Home Manager activation have known overlapping flat targets
- **THEN** neither conflicting settings owner SHALL mutate those targets
- **AND** the command SHALL report `target_collision`
- **AND** unrelated direct restores and committed package outcomes SHALL remain available

#### Scenario: Preview uses the evaluated Home Manager placement
- **WHEN** preview compares a direct target with a selected Home Manager flat target
- **THEN** it SHALL use the evaluated Home Manager directory rather than process XDG variables
- **AND** it SHALL show the same collision without building or presenting that activation as eligible

#### Scenario: Direct restore overlaps a recursive Home Manager leaf
- **WHEN** a real apply selects a Home Manager activation whose recursive declaration places a file that a direct restore also targets
- **THEN** the built activation's leaves SHALL include that file before any settings writer runs
- **AND** neither conflicting owner SHALL mutate it, and the command SHALL report `target_collision`

#### Scenario: Captured placement inside an explicit recursive root
- **WHEN** a real apply composes a captured placement with an explicit configuration whose recursive declaration places the same target
- **THEN** the captured rows SHALL report `target_collision` and the composed activation SHALL NOT run

#### Scenario: Activation-only input in apply
- **WHEN** a real apply selects a Home Manager input without parent configuration metadata, and a direct restore targets a file that its built activation places
- **THEN** neither owner SHALL mutate that file, and the command SHALL report `target_collision`

#### Scenario: Built tree cannot be read
- **WHEN** another selected owner has a file or desktop claim
- **AND** the engine cannot read the built tree or the tree exceeds its entry bound
- **THEN** the activation SHALL fail with `target_detection_failed` before any settings writer runs
- **AND** direct restores and package outcomes SHALL continue

#### Scenario: Preview cannot see recursive leaves
- **WHEN** preview evaluates the Home Manager input that Endstate generates, and it has recursive declarations or no parent configuration metadata
- **THEN** it SHALL report the evaluated flat claims and add the `home_manager_collision_check_incomplete` warning
- **AND** it SHALL NOT build, claim a complete inventory, or refuse the activation for that reason

#### Scenario: A legitimate Home Manager leaf is a symlink
- **WHEN** an existing Home Manager symlink leaf has no conflicting selected direct writer
- **THEN** its filesystem identity SHALL NOT prevent the Home Manager activation
- **AND** direct-restore safety validation SHALL remain unchanged

#### Scenario: An unrelated direct collision does not select Home Manager
- **WHEN** two direct owners collide and a selected Home Manager activation has disjoint known targets
- **THEN** their collision SHALL NOT suppress that Home Manager activation

#### Scenario: External import contributes no active writer
- **WHEN** Home Manager preparation returns an import action
- **THEN** an import-only action SHALL contribute no Home Manager writer and SHALL NOT block independent direct restores

#### Scenario: Unavailable advanced projection preserves existing behavior
- **WHEN** preview cannot obtain optional parent configuration metadata
- **THEN** unavailable projection SHALL NOT add a refusal or claim a complete target inventory

### Requirement: User-owned Home Manager authority is not silently replaced
The engine SHALL classify a live Home Manager activation as externally owned when it exists without matching Endstate provisioning provenance. It SHALL NOT edit, compose into, or replace that configuration automatically. For an externally owned target, a `home-manager` variant SHALL produce an inspectable importable artifact or use only an explicitly declared safe `endstate-restore` fallback after consent.

#### Scenario: External Home Manager activation exists
- **WHEN** apply targets a user with a live Home Manager activation that Endstate history does not own
- **THEN** Endstate SHALL NOT run a generated Home Manager switch that replaces it
- **AND** it SHALL return an ownership action with the generated importable artifact or supported fallback

#### Scenario: Endstate-owned activation can advance
- **WHEN** the active Home Manager generation is linked to Endstate provisioning provenance
- **THEN** apply MAY advance the Endstate-generated configuration after normal plan/consent checks
- **AND** it SHALL record the new generation and effective input revisions

### Requirement: Cross-platform restore requires authored compatibility
A capture SHALL default to restoration through the same platform variant. Restoring to a different platform SHALL require an authored target mapping or migration that names the source and target variants, defines how the payload is interpreted, and validates the target result. Similar filenames, config-set IDs, or generation IDs SHALL NOT imply portability.

#### Scenario: The target variant declares a one-step mapping
- **WHEN** a target variant accepts a source generation
- **THEN** it SHALL own a one-step mapping that explicitly accepts the verified source fingerprint
- **AND** the mapping's `from` and `to` endpoints SHALL each name the platform, config set, and generation
- **AND** the mapping SHALL end at the selected target generation without route search
- **AND** its `operations` array SHALL reuse existing migration operations or explicitly declare an empty array for an unchanged payload representation

#### Scenario: The engine validates transferred state
- **WHEN** the engine applies a mapping
- **THEN** nonempty `validate` declarations SHALL check staging and committed target state through target restore paths
- **AND** each validation SHALL identify exactly one transferred restore path that exclusions permit
- **AND** a pre-existing target SHALL NOT substitute for transferred state
- **AND** before mutation, the engine SHALL apply target secret declarations, scoped capture exclusions, and restore exclusions
- **AND** successful source capture SHALL NOT establish target safety

#### Scenario: The plan resolves both identities
- **WHEN** the engine plans a cross-platform restore
- **THEN** it SHALL pin the mapping and target set from the current catalogue
- **AND** an explicit target instance SHALL NOT supply mapping authority
- **AND** `configSetId` SHALL retain source identity and the additive `targetConfigSetId` SHALL identify a renamed target set
- **AND** collision checks SHALL use target identity
- **AND** reports, events, and journals SHALL retain both platform identities and the mapping identity
- **AND** the engine SHALL preserve the interpretation of old journals

#### Scenario: The engine records inbound mappings
- **WHEN** a variant declares inbound mappings
- **THEN** canonical snapshots and module revisions SHALL include them
- **AND** generation fingerprints SHALL NOT depend on them

#### Scenario: A mapping accepts a legacy schema-v2 capture
- **WHEN** the engine checks a mapping from a legacy schema-v2 capture
- **THEN** it SHALL require an exact source snapshot match for the module, set, generation, and recomputed fingerprint
- **AND** the source SHALL remain implicitly Windows-scoped
- **AND** the engine SHALL NOT impose this stronger precondition on existing same-platform legacy reads

#### Scenario: Same-platform restore resolves normally
- **WHEN** a Linux capture is applied to a compatible Linux target variant
- **THEN** normal generation and provenance resolution SHALL apply

#### Scenario: Cross-platform mapping is absent
- **WHEN** a Linux capture is applied on Windows or Darwin and no authored cross-platform mapping exists
- **THEN** the config set SHALL be skipped with reason `platform_mapping_missing`
- **AND** no target configuration SHALL be written

#### Scenario: Authored cross-platform mapping validates
- **WHEN** a module declares and validates a Linux-to-Darwin mapping for a portable config set
- **THEN** the engine MAY materialize the target variant through that mapping
- **AND** it SHALL report both source and target variant identities

#### Scenario: Equal local generation names still use the mapping
- **WHEN** source and target variants both call their generation `g1`
- **AND** the current target variant accepts the source through an authored mapping
- **THEN** the engine SHALL execute and record that mapping
- **AND** it SHALL NOT treat equal local IDs as same-platform direct restore

#### Scenario: A mapping introduces a target-forbidden member
- **WHEN** valid source payload or a mapping operation creates a member forbidden by target path policy
- **THEN** the engine SHALL fail the mapped set before backups or target writes
- **AND** a capture exclusion SHALL retain its declared source-root scope

#### Scenario: A target excludes a complete capture root
- **WHEN** a target capture exclusion matches its declared source basename
- **THEN** the mapping SHALL treat every transferred member under that source as forbidden
- **AND** the exclusion SHALL NOT apply to a sibling source

#### Scenario: A secret pattern combines recursive and filename wildcards
- **WHEN** target policy forbids a resolved pattern ending in `app/**/token*.json`
- **AND** a mapped member targets `app/nested/token1.json`
- **THEN** the engine SHALL reject that mapped set before mutation
- **AND** it SHALL NOT treat the filename wildcard as literal text

### Requirement: Platform variants retain the full secret and safety boundary
Platform-specific secret exclusions SHALL be validated and applied before payload publication or restore. A shared portable module SHALL NOT weaken a stricter variant's exclusions. Credentials, keys, keyrings, authentication stores, histories, caches, databases, and machine-bound state SHALL be excluded unless a separate governed capability explicitly authorizes them.

#### Scenario: Linux credential file shares a config directory
- **WHEN** a supported app stores ordinary settings and an authentication file under the same XDG directory
- **THEN** capture SHALL exclude the authentication file before bundle publication
- **AND** the settings payload SHALL retain a warning when review remains necessary

#### Scenario: Windows and Linux exclusions differ
- **WHEN** two variants store secrets in different locations
- **THEN** each variant's exclusion set SHALL apply independently
- **AND** the common module identity SHALL NOT cause exclusions to be copied or omitted implicitly

### Requirement: Linux application settings coverage has an applicable-Windows parity floor
The Linux release SHALL classify every existing Endstate Windows application module in a deterministic matrix backed by persistent, reviewed applicability decisions. Each module with a Linux counterpart SHALL have a verified Linux variant with equivalent supported settings portability. Only a reviewed platform or safety exclusion that explains why equivalent capture is meaningless or indefensible SHALL exempt a module.

#### Scenario: A Windows module supports safe restore
- **WHEN** a Windows variant supports safe restore and the Linux counterpart lacks classification, is silently omitted, or supports only capture
- **THEN** release validation SHALL block a parity claim

#### Scenario: The release checks live settings coverage
- **WHEN** release validation checks the supported live state of the required applications
- **THEN** it SHALL require verified variants for Git, Bash, Zsh, SSH configuration excluding keys, tmux, direnv, Starship, fzf, zoxide, bat, eza, ripgrep, and fd
- **AND** it SHALL require verified variants for Neovim, Helix, WezTerm, Kitty, Alacritty, GitHub CLI excluding authentication, lazygit, Jujutsu, Atuin excluding account/session material, and Yazi
- **AND** each advertised lane SHALL pass the tests for capture, restore or declared capture-only behaviour, verification, secret boundaries, and revert or rollback appropriate to its strategy

#### Scenario: Applicable Windows module has no Linux disposition
- **WHEN** an existing Windows settings module represents an application available on Linux and the matrix has no supported Linux variant or reviewed exclusion
- **THEN** the Linux settings-parity release gate SHALL fail
- **AND** the module SHALL remain visible in the coverage report rather than being omitted from the denominator

#### Scenario: Readiness is not requested manually
- **WHEN** required release validation runs
- **THEN** it SHALL invoke the readiness gate for the Linux applicability matrix and require zero blockers without an optional operator flag
- **AND** a report-only successful exit SHALL NOT satisfy the release gate

#### Scenario: Home Manager-only program is safely reversible
- **WHEN** the pinned Home Manager corpus contains a program with a reviewed safe Linux capture disposition and no Windows module
- **THEN** it MAY ship and SHALL count as additive Linux settings coverage if supported
- **AND** it SHALL pass the same discovery, round-trip, secret-boundary, and provenance gates as parity modules

#### Scenario: Advertised module lacks live capture evidence
- **WHEN** a corpus module has only a Home Manager emission test or a Windows path test
- **THEN** it SHALL NOT count as Linux live-settings coverage

#### Scenario: Capture-only limitation is visible
- **WHEN** a corpus module can safely capture but cannot yet safely restore
- **THEN** discovery SHALL label the supported action as capture-only
- **AND** the GUI/CLI SHALL NOT offer automatic restore for it

### Requirement: Release-pinned Home Manager metadata is harvested into a frozen adapter registry
The release process SHALL derive candidate Linux adapter metadata from the exact immutable Home Manager input that realises the configuration. The release SHALL bundle a deterministic, reviewed registry. Runtime discovery SHALL use it without requiring Nix or Home Manager. Runtime SHALL NOT infer capture strategy from a file extension or option name alone.

#### Scenario: The release derives adapter metadata
- **WHEN** the release process generates the registry
- **THEN** it SHALL include machine-readable option metadata, source declarations, and source hashes
- **AND** it SHALL use pure probes to evaluate program-managed home-file targets relative to engine-owned coordinates
- **AND** each adapter SHALL declare exactly one reviewed disposition from `typed-roundtrip`, `file-roundtrip`, `curated-codec`, or `excluded`

#### Scenario: A reviewed disposition needs a trusted binding
- **WHEN** the registry assigns a disposition other than `excluded`
- **THEN** it SHALL remain candidate metadata until a trusted schema-v3 Linux variant binds the adapter
- **AND** that binding SHALL cover package/module identity, targets, realisation strategy, actions, secret boundaries, and lifecycle tests

#### Scenario: Ordinary machine has no Nix installation
- **WHEN** runtime discovery finds a live config target described by the frozen adapter registry on a machine without Nix or Home Manager
- **THEN** it SHALL offer only the actions jointly authorized by the registry and trusted Linux platform variant using engine-owned path coordinates
- **AND** it SHALL NOT fetch or evaluate Home Manager during capture

#### Scenario: Release-time target evaluation stalls or is cancelled
- **WHEN** a pure target probe exceeds its configured positive deadline or its caller cancels the refresh
- **THEN** the harvester SHALL interrupt the evaluation and return a timeout or cancellation failure
- **AND** the refresh SHALL NOT publish updated registry bytes or accept a late successful result

#### Scenario: Registry facts change before explicit review acceptance
- **WHEN** a release check observes changed inputs, docs, programs, tracked options, types, declarations, source hashes, or managed targets
- **THEN** it SHALL report deterministic typed changes with explicit before/after presence and retain the previous review fingerprints
- **AND** only explicit write acceptance of a complete candidate SHALL calculate new fingerprints, validate, and publish it
- **AND** refresh SHALL preserve existing target-derivation rules, curated aliases, dispositions, probe assignments, and independent module bindings

#### Scenario: Refresh stops after confirmed changes
- **WHEN** a tracked option is absent or a required source read or target probe fails
- **THEN** the report SHALL retain confirmed changes and identify the stop location and incomplete observation state
- **AND** confirmed absence SHALL appear as removal while failed reads SHALL remain unavailable, never fabricated empty observations
- **AND** refresh SHALL preserve its input registry and return no publishable candidate

#### Scenario: Registry review output exceeds display bounds
- **WHEN** observed registry changes exceed 128 rows or a displayed metadata value exceeds 256 bytes
- **THEN** comparison SHALL use full values while the rendered report explicitly counts omitted rows and marks shortened values
- **AND** incomplete counts SHALL describe observed changes, without claiming that unread adapters were checked

#### Scenario: Direct settings mapping has a proven codec
- **WHEN** a Home Manager program renders one reviewed target from one structured settings option and every fixture of its typed codec builds through the runtime generator to a target that decodes to the fixture value
- **THEN** the adapter MAY use `typed-roundtrip` to decode live state and re-emit that settings option
- **AND** the captured payload SHALL contain only the canonical encoding of the reviewed portable values

#### Scenario: Typed codec cannot represent live content
- **WHEN** a live typed target contains a key, type, datetime, non-finite number, or syntax outside its codec schema
- **THEN** capture SHALL withhold that file and report `settings_content_unsupported`
- **AND** it SHALL NOT drop the content and report equivalent settings

#### Scenario: Registry names typed round-trip without a bound codec
- **WHEN** an entry declares `typed-roundtrip` without a typed codec whose option is one of the entry's options and whose target is the entry's single target
- **THEN** registry validation SHALL reject the entry

#### Scenario: Typed codec lacks fixtures
- **WHEN** a schema leaf of a production typed entry has no codec fixture
- **THEN** the production registry test SHALL fail

#### Scenario: Generator is not reliably invertible
- **WHEN** a Home Manager module combines defaults, scripts, fragments, migrations, or multiple sources such that typed inversion is not proven
- **THEN** the adapter SHALL use reviewed bounded `file-roundtrip`, a `curated-codec`, or `excluded`
- **AND** it SHALL NOT manufacture typed Home Manager option values from the live file

#### Scenario: File can contain commands or secrets
- **WHEN** a managed target can carry executable commands, environment values, credentials, account identifiers, machine paths, or remote-service state
- **THEN** a generic byte-preserving file adapter SHALL NOT qualify as a reviewed safety boundary
- **AND** the target SHALL require a semantic curated codec, a narrower value adapter, capture-only treatment, or `excluded`

#### Scenario: Pinned module target changes
- **WHEN** an adapter's source declaration, declaration hash, source hash, option type, or managed target changes
- **THEN** registry validation SHALL fail the previous review disposition
- **AND** release SHALL emit a bounded deterministic diff and require its acceptance, an explicit reviewed update, and the affected round-trip tests

### Requirement: First-class Linux adapters have joint execution authority and content verification
A Linux settings adapter SHALL count as release-supported only when a trusted schema-v3 Linux variant and its reviewed registry entry agree on portable identity, package/module association, targets, realization strategy, supported actions, and exclusions. Registry presence, a legacy Windows-only module, a bounded file size, or a successful Home Manager generation SHALL NOT independently authorize support.

#### Scenario: A restorable adapter activates or reverts settings
- **WHEN** an advertised restorable adapter activates settings
- **THEN** verification SHALL compare the expected portable values or bytes with the live managed targets after activation
- **AND** a matching generation number alone SHALL NOT satisfy target verification
- **AND** revert SHALL restore and verify the prior values, absence, or file state

#### Scenario: Legacy Windows module has a registry adapter
- **WHEN** an application has a legacy Windows-only module and a non-excluded Home Manager registry entry but no schema-v3 Linux variant
- **THEN** the applicability matrix SHALL NOT classify it as supported
- **AND** runtime SHALL NOT infer Linux execution authority from registry presence

#### Scenario: Registry and module claim different targets or strategies
- **WHEN** the registry target/placement conflicts with the schema-v3 Linux variant target or realization strategy
- **THEN** validation SHALL withhold that adapter's execution and fail its release-readiness check
- **AND** neither declaration SHALL win by load order or prevent independent valid runtime discovery and capture

#### Scenario: Managed target drifts within the same Home Manager generation
- **WHEN** the active Home Manager generation still matches Endstate history but a managed target's live content differs from the expected portable content
- **THEN** verification SHALL report settings drift
- **AND** it SHALL NOT report the adapter verified solely from generation identity

#### Scenario: Additive Home Manager-only program is promoted
- **WHEN** a Home Manager program has no Windows module but is proposed as additive Linux coverage
- **THEN** it SHALL receive the same explicit schema-v3 Linux settings authority and lifecycle proof as a parity module
- **AND** additive status SHALL NOT weaken its safety or verification gates

#### Scenario: Reviewed registry entry has no explicit module binding
- **WHEN** discovery observes a registry target without a matching Linux variant binding
- **THEN** it SHALL retain the candidate evidence without capture, restore, verify, or revert actions
- **AND** it SHALL NOT create a private collection plan or count the entry as release-supported
- **AND** presence observation SHALL NOT open, hash, transform, or collect its payload

#### Scenario: One adapter binding becomes stale
- **WHEN** a binding's reviewed fingerprint or named generation no longer matches current authority
- **THEN** the engine SHALL report a bounded diagnostic and withhold that adapter's execution
- **AND** independent valid adapters SHALL remain usable

#### Scenario: Native restore variant supplies captured files
- **WHEN** a bound Linux variant declares `endstate-restore` and the user selects its observed settings
- **THEN** capture SHALL preserve the selected source-generation provenance through `ConfigCaptures`
- **AND** it SHALL NOT also assign those targets to `homeManager.settings.files`

#### Scenario: Captured ripgrep arguments exceed the reviewed portable subset
- **WHEN** a ripgrep configuration contains an unsupported, positional, command-capable, or path-bearing argument
- **THEN** automatic capture and restore SHALL withhold that file and report its unsupported content
- **AND** the engine SHALL NOT silently remove the argument and report equivalent configuration

#### Scenario: Generated Home Manager file source changes after activation
- **WHEN** a source file changes after Endstate stages and activates a generated Home Manager configuration
- **THEN** verification SHALL compare live targets with expectations from the bytes used for activation
- **AND** it SHALL NOT treat the changed source file or generation identity alone as expected content

#### Scenario: Incoming settings violate the trusted generation policy
- **WHEN** a trusted generation declares a rejecting settings codec for a transferred file
- **THEN** restore SHALL validate the staged bytes before host mutation and retain that codec in committed validation
- **AND** a missing optional source SHALL NOT adopt or validate an unrelated pre-existing host file
- **AND** every transferred file SHALL require committed validation

#### Scenario: A semantic content policy replaces an earlier byte-copy generation
- **WHEN** a Linux adapter introduces a narrower semantic policy with a new generation identity
- **THEN** old capture history SHALL remain readable without gaining automatic execution authority
- **AND** restore SHALL require reviewed migration or semantic revalidation before accepting the old payload

### Requirement: Desktop values use the durable configuration transaction model
Before advertising either desktop adapter, the engine SHALL extend the shared durable configuration transaction to GNOME and KDE values. It SHALL assign stable typed target identities, snapshot prior values or absence before mutation, persist intent and journal state atomically, and verify commits. It SHALL classify partial failures, recover interrupted work, and support explicit revert. Desktop command wrappers SHALL NOT bypass this model.

#### Scenario: The engine accepts a desktop declaration
- **WHEN** a module declares desktop values
- **THEN** its instance detector SHALL use `desktop` with a `desktop` target
- **AND** `capture.desktopValues` entries SHALL specify `target` and `dest`
- **AND** `desktop-value` restores SHALL specify `source` and `desktop`
- **AND** trusted generation declarations alone SHALL supply target authority

#### Scenario: The first transaction handles the GNOME date preference
- **WHEN** the engine first extends the existing transaction to desktop values
- **THEN** it SHALL support the boolean preference `org.gnome.desktop.interface/clock-show-date` at `/org/gnome/desktop/interface/clock-show-date`

#### Scenario: A GNOME declaration identifies a single value
- **WHEN** a module declares a GNOME target
- **THEN** it SHALL specify `schema`, an absolute backing directory `path` ending in `/`, `key`, and `type: "boolean"`

#### Scenario: A KDE declaration identifies a single value
- **WHEN** a module declares a KDE target
- **THEN** it SHALL specify `file`, `group`, `key`, and `type`, where `type` is `boolean`, `integer` or `string`, and MAY specify `subgroups`
- **AND** `file` SHALL contain one file name under `${xdg.config}`, and `kdeglobals` SHALL be allowed only for reviewed keys that follow the write policy of the scenario "A kdeglobals state would strand rollback"
- **AND** its identity SHALL be `kconfig:<file>[<group>]<key>`, extended with one `[<subgroup>]` per subgroup in order

#### Scenario: A desktop payload records desired state
- **WHEN** the engine encodes or validates a desktop payload
- **THEN** the canonical payload SHALL contain `type`, `present`, and a `value` exactly when present, in that order
- **AND** `value` SHALL be a JSON boolean, a canonical decimal JSON number or a JSON string according to `type`, and bounds and formats SHALL stay in the target and never appear in the payload
- **AND** it SHALL end with one newline and fit within 1024 bytes
- **AND** it SHALL supply only desired state without target or scope authority
- **AND** the engine SHALL reject unsupported or contradictory state and distinguish explicit absence from `false`
- **AND** it SHALL keep effective defaults separate from user overrides
- **AND** it SHALL NOT interpret an unavailable read or a wrong type that the schema filters out as absence

#### Scenario: The journal records a desktop mutation
- **WHEN** a transaction includes desktop values
- **THEN** its journal SHALL use a new format version
- **AND** the private desktop snapshot SHALL bind the resolved backend/profile namespace and preserve case-sensitive target identity
- **AND** recovery SHALL refuse to overwrite an unrelated third value or a target whose runtime scope changed
- **AND** existing filesystem and registry journal encodings, digests, readers, and offline inspection SHALL remain compatible without rewriting history

#### Scenario: Prior value is inherited rather than user-set
- **WHEN** a GNOME key has an effective default but no user override before apply
- **THEN** the transaction snapshot SHALL record prior absence distinctly from the effective value
- **AND** revert SHALL reset the user override rather than writing the inherited default as a new override

#### Scenario: KDE key is absent beside co-resident values
- **WHEN** a KDE file/group lacks the selected key but contains other values
- **THEN** apply SHALL journal prior absence and merge only the selected key
- **AND** revert SHALL remove only that key while preserving the co-resident values

#### Scenario: Process stops after value mutation
- **WHEN** a desktop value was written but terminal journal state was not persisted
- **THEN** recovery SHALL identify the in-progress typed target and reconcile or revert it deterministically
- **AND** unrelated desktop settings SHALL remain untouched

#### Scenario: Explicit false differs from inheritance
- **WHEN** the selected preference has an explicit user value of `false`
- **THEN** capture and verification SHALL retain that explicit value
- **AND** they SHALL NOT replace it with absence or the effective default

#### Scenario: Another owner changes the pending target
- **WHEN** a pending desktop transaction finds a value that matches neither its prior nor desired state
- **THEN** recovery SHALL keep that value, report it as kept and undo the rest, as `apply-restore-envelope` states for a revert
- **AND** offline inspection SHALL retain the recorded prior and desired states

#### Scenario: A historical filesystem journal is inspected
- **WHEN** a new engine reads a version-1 filesystem or registry journal
- **THEN** it SHALL verify the existing canonical representation and digest unchanged
- **AND** desktop support SHALL NOT require a desktop session to inspect that journal

### Requirement: GNOME and KDE settings are value-scoped and reversible
Linux desktop modules SHALL operate only on reviewed individual GNOME schema/key or KDE file/group/key values through durable typed-value transactions. Each write SHALL preserve the prior value or absence, verify the desired typed value, and support explicit revert. The engine SHALL withhold each capability until its exact allowlist, supported value types, version ranges, and current real-session checks pass.

#### Scenario: Desktop capture and restore stay within reviewed keys
- **WHEN** a desktop module captures or restores settings
- **THEN** it SHALL exclude whole dconf databases, whole KDE configuration directories, account and keyring data, histories, recent items, device topology, and session/window state

#### Scenario: The engine loads a desktop runtime
- **WHEN** the engine checks desktop runtime dependencies
- **THEN** missing dependencies SHALL affect only desktop availability
- **AND** an unresolved pending desktop mutation SHALL hold back only changes of its own targets
- **AND** the engine SHALL load desktop runtimes lazily for unrelated reads and historical journals

#### Scenario: The engine checks GNOME support
- **WHEN** the engine assesses a GNOME session
- **THEN** it SHALL explicitly probe the commands, session bus, writer, profile, schema, type, and path
- **AND** a memory or keyfile backend SHALL NOT establish evidence for GNOME/dconf promotion
- **AND** native support SHALL require either the dconf fallback `user-db:user` or a regular, readable system profile that names `user-db:user` first and then only `system-db:<name>` databases
- **AND** every other profile candidate SHALL be absent
- **AND** the private identity SHALL bind the user ID and the `dconf/user` namespace under the configuration directory that GLib resolves
- **AND** custom or service profiles SHALL remain unavailable until the engine implements and verifies their actual namespace resolution

#### Scenario: The engine proves the running desktop
- **WHEN** the engine reads or writes a desktop value for anything but an undo
- **THEN** it SHALL require the running desktop on the session bus, GNOME Shell for a GNOME value and the reader of the file for a KDE value, before it starts the dconf writer or any command
- **AND** a session bus without that desktop SHALL report unavailable and change nothing
- **AND** no session bus, or a socket on which nothing listens, SHALL count as no session, while a bus that exists but denies access or does not answer is an error with its cause
- **AND** the version evidence SHALL be the full release that GNOME Shell or KWin states

#### Scenario: Another desktop owns the bus name of GNOME Shell or KWin
- **WHEN** the owner of `org.gnome.Shell` or `org.kde.KWin` answers without stating a GNOME Shell or KWin release
- **THEN** the engine SHALL treat the session as one in which that desktop does not run
- **AND** an ordinary capture SHALL treat it as a desktop that does not run

#### Scenario: The desktop release is outside the supported range
- **WHEN** the running desktop states a release outside the module's version range, on capture, preview, apply or verify
- **THEN** the engine SHALL skip the set with reason `unknown_generation` before any other proof of that desktop, any command and any write, also when that desktop lacks a command, a schema or a supported profile
- **AND** the message SHALL name the desktop, its release, the supported releases and what the person can do
- **AND** an ordinary capture SHALL pass over that desktop without a diagnostic
- **AND** a pre-release such as `51.rc` SHALL count as its major

#### Scenario: The desktop is upgraded or downgraded after the capture
- **WHEN** a captured setting is applied on a later release within the module's open range
- **THEN** the engine SHALL accept the release and prove schema, type, path, profile and locks at run time
- **AND** a release older than the range SHALL skip the setting, write nothing and keep the captured value in the profile

#### Scenario: Desktop commands ignore the caller's environment
- **WHEN** the engine runs a desktop command
- **THEN** the command SHALL receive a fixed set of variables, proved from the session, and no other variable of the engine's own environment
- **AND** the engine SHALL prefer the command in the distribution's own directory over a command found on `PATH`
- **AND** a `dconf` from another directory SHALL be refused when the profile names a system database, because it may read the locks from another place
- **AND** a command that does not start SHALL be reported without its directory

#### Scenario: The engine accesses a GNOME user value
- **WHEN** the engine reads, writes, or resets a GNOME user value
- **THEN** it SHALL use the maintained `dconf` command with fixed argument vectors and reserve `gsettings` for schema introspection
- **AND** it SHALL read only the entry in the user database and treat a value from a system database as absence
- **AND** it SHALL accept only `true`, `false`, or no value and report any other stored value as unsupported
- **AND** writes and resets SHALL use commands that report writer failures

#### Scenario: An administrator locked a GNOME setting
- **WHEN** a system database locks the target key or a directory above it
- **THEN** each read and write SHALL be refused as `desktop_profile_unsupported` with a cause that names the lock and a next step
- **AND** the engine SHALL check the profile and the locks again before each write
- **AND** a lock on any other key or directory SHALL NOT affect the target

#### Scenario: An empty GNOME read may indicate absence
- **WHEN** the engine checks the user database
- **THEN** before interpreting an empty read as absence, it SHALL prove that dconf opened the user database profile, and that the database is missing or is a readable regular file
- **AND** for an existing file, it SHALL exclude symbolic links and require a header that the dconf writer accepts
- **AND** it SHALL NOT parse database tables

#### Scenario: The engine checks the actual dconf writer
- **WHEN** the engine accesses GNOME values, including during rollback and recovery
- **THEN** before each read and mutation, it SHALL prove that the actual writer and reader share the same user ID and resolved configuration directory
- **AND** unproven or mismatched scope SHALL report unavailable without mutation
- **AND** the engine MAY use ephemeral identities for this check but SHALL NOT use them as durable recovery identities

#### Scenario: The dconf writer changes during mutation
- **WHEN** the dconf writer changes during a mutation
- **THEN** the engine SHALL fail that mutation and report the change

#### Scenario: The engine classifies a KDE user value
- **WHEN** the engine checks a KDE user value
- **THEN** it SHALL read and classify the user KConfig file at `${xdg.config}/<file>` itself
- **AND** it SHALL accept only a single entry for the target group and key without a locale or option marker
- **AND** it SHALL treat a missing file or entry as absence
- **AND** it SHALL report unsupported state for any stored value outside the target's type grammar, including an empty value: `true` or `false` for a boolean, canonical decimal text for an integer within the signed 32-bit range, `0` or `-?[1-9][0-9]*` from -2147483648 to 2147483647, and non-empty printable ASCII text of at most 255 bytes without a backslash and without leading or trailing space for a string
- **AND** classification SHALL NOT apply declared bounds or formats, which govern desired values only
- **AND** it SHALL report unsupported state if any key in the target group contains a backslash in its raw text

#### Scenario: The engine writes a KDE value
- **WHEN** the engine changes a KDE user value
- **THEN** it SHALL invoke the maintained KConfig writer for the proven Plasma major with fixed arguments and an absolute file path
- **AND** it SHALL use a fixed timeout and an environment containing only the proven `HOME` and `LC_ALL=C`
- **AND** success SHALL depend on a fresh engine read after the write, independently of the tool's exit status
- **AND** it SHALL pass an integer or string value after `--`, one `--group` per group segment, and `--type bool` only for a boolean
- **AND** a boolean write SHALL keep its argument vector without `--`, and every shipped integer or string generation SHALL select the Plasma 6 tier through the version selectors, because no task proves `kwriteconfig5` handling of `--`
- **AND** for absence it SHALL remove only the user entry

#### Scenario: The installed KWin describes the setting
- **WHEN** the engine captures or applies a `kwinrc` target
- **THEN** it SHALL first find the group, key and type in the `config.kcfg/kwin.kcfg` that KWin installs in a system data directory
- **AND** a key or a description that is not there SHALL be refused as `desktop_schema_unavailable` with its own cause, and nothing is written
- **AND** a target in a file for which the engine knows no description SHALL be refused with the same reason

#### Scenario: The engine undoes a desktop value
- **WHEN** revert or recovery writes back a journaled value
- **THEN** the engine SHALL require the journaled scope from this process and, for GNOME, from the dconf writer, and SHALL keep the lock, tool and value checks
- **AND** it SHALL require neither a running desktop, its schema nor a supported release, but a desktop that runs SHALL still prove its scope

#### Scenario: The engine checks the KDE session environment
- **WHEN** the engine accesses a KDE target while its reader runs
- **THEN** before each read and mutation, it SHALL prove that the session process reading the file shares its user and resolved configuration directory
- **AND** if the kernel refuses that process's environment, the engine MAY use its parent's initial environment only after proving the same user and parentage
- **AND** any other unreadable environment SHALL report unavailable

#### Scenario: The backing database cannot be read
- **WHEN** the existing user database is unreadable, is a symbolic link, is non-regular, or has a header that the dconf writer rejects
- **THEN** inspection SHALL report unavailable instead of an absent key
- **AND** apply SHALL leave the database and unrelated preferences unchanged

#### Scenario: The writer uses another namespace
- **WHEN** the reader and actual writer resolve different user databases
- **THEN** apply SHALL report unavailable before writing any value
- **AND** it SHALL NOT use the reader's snapshot to undo a write in the other database

#### Scenario: A stored value violates the schema
- **WHEN** the reviewed boolean key contains a raw user value of another type
- **THEN** inspection SHALL report unsupported state before mutation
- **AND** apply SHALL NOT treat that value as an absent override, and revert SHALL keep it

#### Scenario: GNOME value round-trip
- **WHEN** a selected GNOME module captures and applies one allowlisted schema/key
- **THEN** apply SHALL back up that key's previous value or absence and write only that key
- **AND** verify and revert SHALL compare/restore that same value

#### Scenario: KDE key round-trip
- **WHEN** a selected KDE module captures and applies one allowlisted file/group/key
- **THEN** apply SHALL merge only that key while preserving co-resident values
- **AND** verify and revert SHALL operate on the named value rather than restoring a captured copy of the whole file

#### Scenario: A KDE target declares an integer or string
- **WHEN** a KDE module declares an integer or string target
- **THEN** an integer target SHALL declare `min` and `max`, and a string target SHALL declare a `format` from the engine's closed set
- **AND** capture, materialize and apply SHALL refuse a desired value outside the type or its bounds, naming the key
- **AND** a prior snapshot SHALL be checked against the type grammar only, so revert restores the exact prior state
- **AND** a stored non-canonical value, such as `1.5` or `0300` for an integer, SHALL report unsupported state and SHALL NOT be truncated or normalized
- **AND** the detector, capture and restore declarations of one key SHALL agree field for field, `min`, `max`, `format` and `subgroups` included, and a minimum or maximum of `0` SHALL survive encoding and the journal
- **AND** an integer or string target SHALL need the Plasma 6 tier, and on a Plasma 5 session the engine SHALL refuse it for a read and for a write before running any command, naming the tier

#### Scenario: A KDE string target declares a closed format
- **WHEN** a KDE module declares a string target
- **THEN** its `format` SHALL be `desktop-file-id`, `plugin-id` or `program-name`, each a positive grammar over a subset of the stored-string grammar
- **AND** a desired value outside the format SHALL be refused at capture, materialize and apply, naming the key and the format and never the value
- **AND** a stored value that satisfies the stored-string grammar SHALL classify as that value whatever the format, so revert restores exactly what was there

#### Scenario: A Double schema key is managed as whole numbers
- **WHEN** a module declares `kscreenlockerrc` `[Daemon]` `Timeout`, a Double in the Plasma schema, as an integer target
- **THEN** the engine SHALL accept only canonical integer text, in whole minutes, within the declared bounds
- **AND** a stored `1.5` or any other non-canonical spelling, such as `5.0`, `05`, `+5` or `1e1`, SHALL report unsupported state and SHALL NOT be truncated

#### Scenario: A KDE target names a nested group
- **WHEN** a KDE target declares `subgroups`
- **THEN** the identity SHALL be `kconfig:<file>[<group>][<subgroup>]...<key>` and single-group identities SHALL NOT change
- **AND** the engine SHALL write each segment as a group argument and SHALL NOT join segments into one name
- **AND** a `[$i]` lock on the target's own nested group, matched on the joined group name, SHALL refuse the plan before any write, and a lock on an ancestor group SHALL NOT refuse it
- **AND** a nested target SHALL need the Plasma 6 tier, and on a Plasma 5 session the engine SHALL refuse it for a read and for a write before running any command, naming the tier
- **AND** a segment SHALL follow the character and leading-dash rules of `group`, and a target SHALL hold at most 8 subgroups

#### Scenario: A kdeglobals state would strand rollback
- **WHEN** a plan sets or restores absence for a `kdeglobals` key that a lower cascade file defines
- **THEN** the engine SHALL refuse the plan before any write, because deleting the user entry would write a `[$d]` marker that the classifier rejects
- **AND** it SHALL scan the union of the session's cascade and the writer tool's own default directories, including `system.kdeglobals` in each system config directory, and SHALL name the lower file that defines the key
- **AND** it SHALL refuse a change of `kdeglobals` when the session's config root differs from the one the writer tool uses, and SHALL refuse an absence state when it cannot read a lower layer
- **AND** the refusal SHALL come when the set is prepared, in a preview as in a live run, before any snapshot or write, and SHALL apply again at write time for a layer that appears after the plan
- **AND** any backend that wraps or routes to the KConfig backend SHALL forward its optional plan check, so the plan-time refusal is not lost
- **AND** a desktop refusal SHALL report the set as `skipped` with one stable reason per cause, whether the refusal is raised when targets are detected or when the set is prepared: reason `target_detection_failed` when the desktop could not be read, and reason `desktop_change_refused` for every other refusal, with a message that names the lower file and the desktop reason code; it SHALL NOT report `backup_failed`, because nothing was written to any target
- **AND** a refusal found only at write time SHALL fail inside the transaction and report through the commit and rollback path
- **AND** a `kdeglobals` target, a boolean one included, SHALL need the Plasma 6 tier, and on a Plasma 5 session the engine SHALL refuse it for a read and for a write before running any command, naming the tier
- **AND** a change between two values SHALL NOT be refused, and the user's own copy SHALL NOT count as a lower layer
- **AND** a `[$d]` deletion marker SHALL stay unsupported state

#### Scenario: Journal version follows value types
- **WHEN** a desktop intent holds only boolean single-group values
- **THEN** its journal version and bytes SHALL stay as before
- **AND** a desktop intent that holds an integer, a string or subgroups SHALL use journal version 3
- **AND** an engine that does not know version 3 SHALL refuse the journal by its header

#### Scenario: A KDE entry holds an empty or marked value
- **WHEN** the user entry is empty, non-canonical, marked with an option other than `[$i]`, localized, escaped, or duplicated
- **THEN** inspection SHALL report unsupported state
- **AND** apply SHALL leave the file unchanged, and revert SHALL keep the entry

#### Scenario: KDE ignores the user value
- **WHEN** the session's cascade (including the user file) locks the file, group, or key with `[$i]` or a system file localises the key
- **THEN** inspection SHALL report the profile unsupported
- **AND** apply SHALL NOT write the user file

#### Scenario: A system file sets the KDE key
- **WHEN** only a system cascade file sets the key
- **THEN** capture SHALL record absence
- **AND** revert SHALL remove only the user entry without writing `[$d]`, except for `kdeglobals`, which the scenario "A kdeglobals state would strand rollback" governs

#### Scenario: The KDE writer reports success but the file differs
- **WHEN** the writer tool exits successfully but the fresh read does not show the desired value
- **THEN** the mutation SHALL fail verification and use the existing rollback
- **AND** the result SHALL NOT report the value applied

#### Scenario: The KDE session reads another configuration directory
- **WHEN** the proven session environment and the engine resolve different configuration directories
- **THEN** apply SHALL report unavailable before any write

#### Scenario: Desktop session is unavailable
- **WHEN** a GNOME or KDE operation requires a usable user session and none is available
- **THEN** the desktop-settings lane SHALL report unavailable with remediation
- **AND** package and independent application-settings capture SHALL continue
- **AND** a capture that names a desktop module SHALL report the cause
- **AND** an ordinary capture SHALL report no failure for it

#### Scenario: Ordinary capture outside the desktop
- **WHEN** an ordinary capture runs without a graphical session, and GNOME Shell or Plasma is installed
- **THEN** it SHALL add one `desktop_settings_not_read` warning that a capture from the desktop reads these settings
- **AND** it SHALL add none when neither is installed, or inside any graphical session, also one of another desktop
