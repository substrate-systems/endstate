// Copyright 2025 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

// Command endstate is the Go implementation of the Endstate CLI engine.
// It parses os.Args directly (no external CLI framework) and dispatches to
// the appropriate command handler in internal/commands.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/checkpoint"
	"github.com/Artexis10/endstate/go-engine/internal/commands"
	"github.com/Artexis10/endstate/go-engine/internal/config"
	"github.com/Artexis10/endstate/go-engine/internal/envelope"
	"github.com/Artexis10/endstate/go-engine/internal/events"
	"github.com/Artexis10/endstate/go-engine/internal/jsontext"
	"github.com/Artexis10/endstate/go-engine/internal/lockedsave"
	"github.com/Artexis10/endstate/go-engine/internal/terminal"
	"github.com/Artexis10/endstate/go-engine/internal/validationmode"
)

// usageText is the top-level help text printed for --help or when no command is
// provided.
const usageText = `Usage: endstate <command> [flags]
       endstate --version [--json]

Commands:
  capabilities    Report CLI capabilities (GUI handshake)
  apply           Execute provisioning plan
  rebuild         Rebuild a machine from a bundle or manifest (install + restore + verify)
  import          Import an external package list into a manifest (--from unigetui)
  verify          Verify machine state against manifest
  capture         Capture current machine state
  scan            List the installed apps, or what changed since a save (changes nothing)
  updates         List the updates that the package managers offer now (changes nothing)
  install-updates Install the updates that you saw, one app after the other
  saves           Endstate's own copies of the saves of this computer (keep, list, refresh, undo)
  links           The apps that Endstate installed from a link (look, add, answer, remove, forget); only on Windows
  lock            Make a copy of a save that opens only with a password
  unlock          Make an ordinary save of a locked one
  plan            Generate execution plan
  catalog-plan    Resolve one tracked catalog bundle
  native          Preview or approve a separate native package transaction
  restore         Restore configuration files
  revert          Undo the last restore: whole files, registry values and desktop settings
  export-config   Export configuration files from system
  validate-export Validate export completeness
  report          Retrieve run history
  generations     List provisioning generations
  rollback        Undo a run's packages and app preferences, or return to a generation
  doctor          Run diagnostics
  version         Print the version of Endstate
  bootstrap       Bootstrap Endstate installation
  backup          Endstate Cloud commands (login, logout, status, ...)
  account         Endstate Cloud account management (delete)
  schedule        Scheduled drift-check commands (set, enable, disable, status, run, discard-upload)

Global flags:
  --json               Output result as a single-line JSON envelope to stdout
  --events jsonl       Stream events as NDJSON to stderr
  --debug-cli          Print resolved command and flags to stderr before running
  --help, -h           Show this help message
  --version            Print the version of Endstate, without a command

Per-command flags:
  --manifest <path>    Path to manifest file (apply, verify, plan, capture, restore, scan)
                       Alias: --profile <path> (apply, verify, plan)
  --target <system>    Answer for a new computer with windows, linux or darwin (plan)
  --bundle <path>      Tracked bundle path (catalog-plan)
  --dry-run            Preview changes without applying them (apply, rebuild, restore, revert, rollback, native, export-config)
  --expect-manifest-hash <hash>
                       Start only when the setup file has this manifest.hash, as plan gives it (apply)
  --links <path>       File with the apps from links that you approve (apply, rebuild)
  --install-added <l>  Install these extensions and command-line tools of the save, for example npm:example-tool, or all (apply, rebuild)
  --show-left-out      List also what --only and --restore-filter leave out (plan, apply --dry-run)
  --enable-restore     Enable restore operations during apply, and the undo of app preferences or of the
                       home-manager configuration during rollback (opt-in)
  --out <path>         Output file path (capture, lock, unlock)
  --name <name>        Manifest name (capture)
  --profile <name>     Profile name for output (capture)
  --portable           Capture apps and declared preferences without copying config files
  --sanitize           Strip machine-specific fields (capture)
  --update             Update existing manifest (capture; not with --share or --sanitize)
  --include-runtimes   Include runtime packages (capture)
  --include-store-apps Deprecated no-op; Store apps are included by default (capture)
  --exclude-store-apps Exclude Microsoft Store apps without accessing that source (capture)
  --exclude <ids>      Save everything except these app or module ids; repeatable (capture)
  --without-kept <ids> Leave out files kept only for reference by these modules; repeatable (capture)
  --minimize           Minimize manifest format (capture)
  --pin                Hold the installed versions, so apply installs them again (capture on Windows)
  --share              Produce a bundle to hand to someone else (capture; needs --only)
  --driver <name>      Limit capture to a package driver; repeatable (capture)
  --bootstrap-backends Authorize setup of selected absent backends (apply, rebuild)
  --no-bootstrap       Skip selected absent backend lanes (apply, rebuild)
  --export <path>      Export directory path (restore, export-config, validate-export)
  --restore-filter <e> Restore only these modules; _manifest selects what belongs to none (plan, restore, apply, rebuild, verify)
  --restore-target <m> Map capture ID to target instance; repeatable (restore, apply, rebuild)
  --from <path>        Bundle (.endstate/.zip) or manifest (.jsonc) to rebuild from (rebuild); a file to keep (saves keep); the answer of updates (install-updates)
  --from <file>        The save to lock or to unlock (lock, unlock)
  --from <source>      External package-list source to import (import; e.g. unigetui)
  --path <file>        Source bundle file to import (import)
  --no-restore         Install without restoring configuration (rebuild); verify skips settings and configuration that restore would have changed
  --latest             Most recent run (report)
  --last <n>           Last N runs (report)
  --run-id <id>        Specific run ID (report, rollback)
  --to <generation>    Target provisioning generation number (rollback; default: previous)
  --confirm            Acknowledge a state-changing operation (apply --prune, rollback, backup/account delete)

Subcommands:
  schedule set         Turn "Save what changed" on or off (--save-changes on|off)
  schedule enable      Register drift-check task (--manifest, --interval, --time, --auto-push, --backup-id)
  schedule disable     Remove drift-check task
  schedule status      Report schedule config and last run outcome
  schedule run         Execute drift-check now (--root, --state-root, --json)
  schedule discard-upload Stop retrying one uncertain legacy Cloud upload (--artifact-sha256, --confirm)
  profile list         List discovered profiles
  profile path <name>  Resolve profile path
  profile validate <p> Validate a profile manifest
  profile inspect <manifest-path>  Inspect a save or its manifest without machine evaluation
  backup signup        Create Endstate Cloud account (asks for a passphrase)
  backup login         Sign in to Endstate Cloud (asks for the passphrase)
  backup logout        Clear cached Endstate Cloud session
  backup status        Report Endstate Cloud session state
  backup subscribe     Start an Endstate Cloud subscription checkout (returns checkoutUrl)
  backup browser-session Mint a short-lived /account portal handoff token (returns sessionToken + accountUrl)
  backup push          Encrypt and upload a profile (--profile required)
  backup estimate      Report the upload size a push of a profile would use (--profile required)
  backup pull          Download and restore a profile (--backup-id, --to required)
  backup list          List backups
  backup versions      List versions of a backup (--backup-id required)
  backup delete        Permanently delete a backup (--backup-id, --confirm)
  backup delete-version Soft-delete a backup version (--backup-id, --version-id, --confirm)
  backup recover       Reset passphrase using BIP39 recovery key (asks for both)
  account delete       Delete the Endstate Cloud account (requires --confirm)

Run 'endstate <command> --help' for command-specific help.
`

// parsedArgs holds the result of parsing os.Args.
type parsedArgs struct {
	command       string
	envelopeRunID string
	jsonMode      bool
	debugCLI      bool
	helpRequested bool
	events        string // "jsonl" or ""

	// Per-command flags
	manifest           string
	bundle             string
	bundleMissingValue bool
	dryRun             bool
	byHand             bool // saves refresh --by-hand
	localOnly          bool // saves refresh --local-only
	skipPending        bool
	enableRestore      bool
	export             string   // --export <path>
	restoreFilter      string   // --restore-filter <expr>
	restoreFilterGiven bool     // also with an empty value
	filterNamesNothing bool     // the last --restore-filter had a value, and it names nothing
	restoreTargets     []string // repeatable --restore-target <captureId>=<targetInstanceId>

	// Rebuild flags
	stopFile  string // install-updates --stop-file <path>
	locked    string // saves keep --locked <path>
	from      string // rebuild --from <bundle.endstate|bundle.zip|manifest.jsonc>; import --from <source>; saves keep --from <file>
	noRestore bool   // rebuild --no-restore: install without restoring configuration

	// Import flags
	path string // import --path <bundle.ubundle>: source file to import

	// Capture flags
	out                string
	name               string
	profile            string
	portable           bool
	sanitize           bool
	discover           bool
	update             bool
	includeRuntimes    bool
	includeStoreApps   bool
	excludeStoreApps   bool
	minimize           bool
	pin                bool
	share              bool
	drivers            []string
	driverMissingValue bool // --driver was present without a following value

	// Report flags
	latest bool
	last   int
	runID  string

	// Saves flags
	id           string // undo --id: the newest save that the person saw
	missingValue string // a flag of saves, links or install-updates without its value, which would do something else

	// Backup / account flags
	email              string
	token              string
	backupID           string
	artifactSHA256     string
	versionID          string
	to                 string
	confirm            bool
	prune              bool // apply --prune: converge to the exact declared set
	repin              bool // apply --repin: reinstall a drifted declared App.Version
	bootstrapBackends  bool // apply --bootstrap-backends: install an absent backend (consented)
	noBootstrap        bool // apply --no-bootstrap: skip an absent backend rather than install
	choices            string
	choicesMissing     bool
	links              string // apply, rebuild --links: the file with the approved apps from links
	linksMissing       bool
	newLink            commands.LinksFlags // links look, links add: what the person says of an app
	target             string              // plan --target: the system of a new computer
	targetMissing      bool
	nativeRefs         string
	approval           string
	nativeInvalid      bool
	rollbackInvalid    bool
	removeApps         string
	only               string // apply --only: comma-separated app id subset to process
	onlyMissingValue   bool   // --only was present but had no value (next token was a flag or EOL)
	onlyNamesNothing   bool   // the last --only had a value, and it names nothing
	expectHash         string // apply --expect-manifest-hash: start only with this setup file
	expectHashMissing  bool   // --expect-manifest-hash present but has no value
	installAdded       string // apply, rebuild --install-added: what to add to the apps
	addedMissing       bool   // --install-added present but has no value
	showLeftOut        bool   // plan, apply --dry-run --show-left-out: list what the lists leave out too
	exclude            string // capture --exclude: comma-separated app and module ids to leave out
	excludeMissing     bool
	withoutKept        string
	withoutKeptMissing bool
	saveRecoveryTo     string
	overwrite          bool
	ifChanged          bool

	// Schedule flags
	scheduleInterval string // --interval daily|weekly
	scheduleTime     string // --time HH:MM
	saveChanges      string // --save-changes on|off
	ifDue            bool   // --if-due
	autoPush         bool   // --auto-push
	root             string // --root <path> (engine root for schedule and nested operations)
	stateRoot        string // --state-root <path> (user state directory for a scheduled run)

	// Positional args after command (used by profile / backup / account subcommands)
	positionalArgs []string

	unknownFlag string // the first flag that the engine does not know, without its value

	lockInvalid bool // lock or unlock with anything that they do not take
}

func parseArgs(args []string) parsedArgs {
	var p parsedArgs

	if len(args) == 0 {
		p.helpRequested = true
		return p
	}

	// First non-flag argument is the command.
	i := 0
	if len(args) > 0 && !strings.HasPrefix(args[0], "--") && args[0] != "-h" {
		p.command = strings.ToLower(args[0])
		i = 1
	}

	if p.command != "rollback" && p.command != "native" { // these two check their own form
		args = splitOptionValues(args)
	}
	if p.command == "lock" || p.command == "unlock" {
		parseLockArgs(&p, args[i:])
		return p
	}
	for i < len(args) {
		arg := args[i]
		if p.command == "rollback" {
			switch arg {
			case "--run-id", "--to":
				if i+1 == len(args) || strings.HasPrefix(args[i+1], "-") || strings.TrimSpace(args[i+1]) == "" || p.to != "" || p.runID != "" {
					p.rollbackInvalid = true
				}
			case "--remove-apps":
				if i+1 == len(args) || strings.HasPrefix(args[i+1], "-") || strings.TrimSpace(args[i+1]) == "" || p.removeApps != "" {
					p.rollbackInvalid = true
				} else {
					i++
					p.removeApps = args[i]
				}
				i++
				continue
			case "--events":
				if i+1 == len(args) || args[i+1] != "jsonl" {
					p.rollbackInvalid = true
				}
			case "--json", "--dry-run", "--help", "-h", "--enable-restore", "--confirm":
			default:
				p.rollbackInvalid = true
			}
		}
		if p.command == "native" {
			switch arg {
			case "--json", "--dry-run", "--help", "-h":
			case "--ref", "--approve", "--run-id":
				if i+1 == len(args) || strings.HasPrefix(args[i+1], "-") || args[i+1] == "" {
					p.nativeInvalid = true
				} else {
					i++
					dst := map[string]*string{"--ref": &p.nativeRefs, "--approve": &p.approval, "--run-id": &p.runID}[arg]
					if *dst != "" {
						p.nativeInvalid = true
					}
					*dst = args[i]
				}
				i++
				continue
			default:
				p.nativeInvalid = true
			}
		} else if arg == "--approve" || arg == "--ref" {
			p.nativeInvalid = true
		}
		if p.command == "links" {
			if took := p.readLinkOption(args[i:]); took > 0 {
				i += took
				continue
			}
		}
		needsValue := p.command == "saves" && slices.Contains([]string{"--from", "--locked", "--id", "--to"}, arg) ||
			p.command == "install-updates" && slices.Contains([]string{"--from", "--stop-file"}, arg)
		if needsValue && (i+1 == len(args) || args[i+1] == "" || strings.HasPrefix(args[i+1], "--")) {
			p.missingValue = arg
			i++
			continue
		}
		// These two also take their value after an equals sign. Such an argument would
		// otherwise be ignored, and the run would select everything.
		// A flag that limits what a command does also takes its value after an equals sign:
		// to ignore this form would do more than the person asked for.
		if name, value, ok := strings.Cut(arg, "="); ok {
			limits := true
			switch name {
			case "--only":
				p.only, p.onlyNamesNothing = value, namesNoID(value)
				p.onlyMissingValue = p.onlyMissingValue || p.onlyNamesNothing
			case "--restore-filter":
				p.restoreFilter, p.restoreFilterGiven, p.filterNamesNothing = value, true, namesNoID(value)
			case "--exclude":
				if strings.TrimSpace(value) == "" {
					p.excludeMissing = true
				} else {
					p.exclude = strings.TrimPrefix(p.exclude+","+value, ",")
				}
			case "--without-kept":
				if namesNoID(value) {
					p.withoutKeptMissing = true
				} else {
					p.withoutKept = strings.TrimPrefix(p.withoutKept+","+value, ",")
				}
			case "--target":
				p.target, p.targetMissing = value, p.targetMissing || value == ""
			case "--expect-manifest-hash":
				p.expectHash, p.expectHashMissing = value, p.expectHashMissing || value == ""
			case "--install-added":
				p.installAdded, p.addedMissing = value, p.addedMissing || strings.TrimSpace(value) == ""
			case "--dry-run":
				p.dryRun = p.dryRun || !strings.EqualFold(value, "false")
			case "--show-left-out":
				p.showLeftOut = p.showLeftOut || !strings.EqualFold(value, "false")
			default:
				limits = false
			}
			if limits {
				i++
				continue
			}
		}
		switch arg {
		case "--json":
			p.jsonMode = true
		case "--debug-cli":
			p.debugCLI = true
		case "--help", "-h":
			p.helpRequested = true
		case "--version":
			// A question of its own: with another command it is an option that nobody knows.
			if p.command == "" || p.command == "version" {
				p.command = "version"
			} else if p.unknownFlag == "" {
				p.unknownFlag = arg
			}
		case "--dry-run":
			p.dryRun = true
		case "--by-hand":
			p.byHand = true
		case "--local-only":
			p.localOnly = true
		case "--skip-pending":
			p.skipPending = true
		case "--enable-restore":
			p.enableRestore = true
		case "--portable":
			p.portable = true
		case "--sanitize", "-Sanitize":
			p.sanitize = true
		case "--discover":
			p.discover = true
		case "--update":
			p.update = true
		case "--include-runtimes":
			p.includeRuntimes = true
		case "--include-store-apps":
			p.includeStoreApps = true
		case "--exclude-store-apps":
			p.excludeStoreApps = true
		case "--minimize":
			p.minimize = true
		case "--pin":
			p.pin = true
		case "--share":
			p.share = true
		case "--driver":
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				p.drivers = append(p.drivers, args[i+1])
				i++
			} else {
				p.driverMissingValue = true
			}
		case "--latest":
			p.latest = true
		case "--confirm":
			p.confirm = true
		case "--prune":
			p.prune = true
		case "--repin":
			p.repin = true
		case "--bootstrap-backends":
			p.bootstrapBackends = true
		case "--no-bootstrap":
			p.noBootstrap = true
		case "--no-restore":
			p.noRestore = true
		case "--choices":
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				p.choices = args[i]
			} else {
				p.choicesMissing = true
			}
		case "--links":
			if i+1 < len(args) && args[i+1] != "" && !strings.HasPrefix(args[i+1], "-") {
				i++
				p.links = args[i]
			} else {
				p.linksMissing = true
			}
		case "--target":
			if i+1 < len(args) && args[i+1] != "" && !strings.HasPrefix(args[i+1], "-") {
				i++
				p.target = args[i]
			} else {
				p.targetMissing = true
			}
		case "--only":
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "--") {
				p.only, p.onlyNamesNothing = args[i+1], namesNoID(args[i+1])
				p.onlyMissingValue = p.onlyMissingValue || p.onlyNamesNothing
				i++
			} else {
				// --only with no value (last arg, or next token is another flag).
				// Set the missing-value flag so dispatch can return a proper
				// validation error instead of silently no-oping.
				p.onlyMissingValue, p.onlyNamesNothing = true, false
			}
		case "--install-added":
			if i+1 < len(args) && strings.TrimSpace(args[i+1]) != "" && !strings.HasPrefix(args[i+1], "--") {
				i++
				p.installAdded = args[i]
			} else {
				p.addedMissing = true
			}
		case "--expect-manifest-hash":
			if i+1 < len(args) && args[i+1] != "" && !strings.HasPrefix(args[i+1], "--") {
				i++
				p.expectHash = args[i]
			} else {
				p.expectHashMissing = true
			}
		case "--show-left-out":
			p.showLeftOut = true
		case "--exclude":
			if i+1 < len(args) && strings.TrimSpace(args[i+1]) != "" && !strings.HasPrefix(args[i+1], "--") {
				i++
				p.exclude = strings.TrimPrefix(p.exclude+","+args[i], ",")
			} else {
				p.excludeMissing = true
			}
		case "--without-kept":
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "--") {
				i++
				if namesNoID(args[i]) {
					p.withoutKeptMissing = true
				} else {
					p.withoutKept = strings.TrimPrefix(p.withoutKept+","+args[i], ",")
				}
			} else {
				p.withoutKeptMissing = true
			}
		case "--overwrite":
			p.overwrite = true
		case "--if-changed":
			p.ifChanged = true
		case "--if-due":
			p.ifDue = true
		case "--auto-push":
			p.autoPush = true
		case "--interval":
			if i+1 < len(args) {
				p.scheduleInterval = args[i+1]
				i++
			}
		case "--save-changes":
			if i+1 < len(args) {
				p.saveChanges = args[i+1]
				i++
			}
		case "--time":
			if i+1 < len(args) {
				p.scheduleTime = args[i+1]
				i++
			}
		case "--root":
			if i+1 < len(args) {
				p.root = args[i+1]
				i++
			}
		case "--state-root":
			if i+1 < len(args) {
				p.stateRoot = args[i+1]
				i++
			}
		case "--WithConfig":
			// GUI sends --WithConfig for capture; the Go engine includes
			// config modules by default, so this is a no-op. Accept it
			// silently to avoid "unknown flag" confusion in debug logs.
		case "--events":
			if i+1 < len(args) {
				p.events = args[i+1]
				i++
			}
		case "--manifest":
			if i+1 < len(args) {
				p.manifest = args[i+1]
				i++
			}
		case "--bundle":
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				p.bundle = args[i+1]
				i++
			} else {
				p.bundleMissingValue = true
			}
		case "--out", "-Out":
			if i+1 < len(args) {
				p.out = args[i+1]
				i++
			}
		case "--name", "-Name":
			if i+1 < len(args) {
				p.name = args[i+1]
				i++
			}
		case "--profile", "-Profile":
			if i+1 < len(args) {
				p.profile = args[i+1]
				i++
			}
		case "--last":
			if i+1 < len(args) {
				n, err := strconv.Atoi(args[i+1])
				if err == nil {
					p.last = n
				}
				i++
			}
		case "--run-id":
			if i+1 < len(args) {
				p.runID = args[i+1]
				i++
			}
		case "--export":
			if i+1 < len(args) {
				p.export = args[i+1]
				i++
			}
		case "--restore-filter":
			p.restoreFilterGiven, p.filterNamesNothing = true, false
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				p.restoreFilter, p.filterNamesNothing = args[i+1], namesNoID(args[i+1])
				i++
			}
		case "--restore-target":
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "--") {
				p.restoreTargets = append(p.restoreTargets, args[i+1])
				i++
			} else {
				// Preserve the occurrence so command-level validation can return
				// INVALID_RESTORE_TARGET after loading the known capture IDs.
				p.restoreTargets = append(p.restoreTargets, "")
			}
		case "--from":
			if i+1 < len(args) {
				p.from = args[i+1]
				i++
			}
		case "--locked":
			if i+1 < len(args) {
				p.locked = args[i+1]
				i++
			}
		case "--stop-file":
			if i+1 < len(args) {
				p.stopFile = args[i+1]
				i++
			}
		case "--id":
			if i+1 < len(args) {
				p.id = args[i+1]
				i++
			}
		case "--path":
			if i+1 < len(args) {
				p.path = args[i+1]
				i++
			}
		case "--email":
			if i+1 < len(args) {
				p.email = args[i+1]
				i++
			}
		case "--token":
			if i+1 < len(args) {
				p.token = args[i+1]
				i++
			}
		case "--backup-id":
			if i+1 < len(args) {
				p.backupID = args[i+1]
				i++
			}
		case "--artifact-sha256":
			if i+1 < len(args) {
				p.artifactSHA256 = args[i+1]
				i++
			}
		case "--version-id":
			if i+1 < len(args) {
				p.versionID = args[i+1]
				i++
			}
		case "--to":
			if i+1 < len(args) {
				p.to = args[i+1]
				i++
			}
		case "--save-recovery-to":
			if i+1 < len(args) {
				p.saveRecoveryTo = args[i+1]
				i++
			}
		default:
			// Collect positional args (e.g., profile subcommands: "list", "path", "validate").
			if !strings.HasPrefix(arg, "-") {
				p.positionalArgs = append(p.positionalArgs, arg)
			} else if p.unknownFlag == "" {
				p.unknownFlag, _, _ = strings.Cut(arg, "=")
			}
		}
		i++
	}

	// GUI compatibility: the GUI sends --profile <path> for apply/verify/plan,
	// but the Go engine expects --manifest <path>. When --profile is set and
	// --manifest is not, treat --profile as --manifest for these commands.
	if p.manifest == "" && p.profile != "" {
		switch p.command {
		case "apply", "verify", "plan":
			p.manifest = p.profile
			p.profile = "" // clear so it doesn't confuse capture logic
		}
	}

	if p.showLeftOut && (p.command == "plan" || p.command == "apply") {
		if p.onlyNamesNothing {
			p.only, p.onlyMissingValue = commands.NoIDs, false
		}
		if p.filterNamesNothing {
			p.restoreFilter = commands.NoIDs
		}
	}

	return p
}

// readLinkOption reads an option of links look or links add at the start of args, and gives how many of them it
// took. A publisher can be empty, which says that the program is not signed.
func (p *parsedArgs) readLinkOption(args []string) int {
	name, value, joined := strings.Cut(args[0], "=")
	to := map[string]*string{"--id": &p.newLink.ID, "--name": &p.newLink.Name, "--sha256": &p.newLink.SHA256,
		"--program": &p.newLink.Program, "--page": &p.newLink.Page, "--signer": new(string)}[name]
	if to == nil {
		return 0
	}
	took := 1
	if !joined {
		if len(args) == 1 || strings.HasPrefix(args[1], "--") {
			p.missingValue = name
			return 1
		}
		value, took = args[1], 2
	}
	if *to = value; name == "--signer" {
		p.newLink.Signer = to
	} else if value == "" {
		p.missingValue = name
	}
	return took
}

// parseLockArgs takes only what lock and unlock need, and remembers nothing of the rest: a person
// can have typed the password there.
func parseLockArgs(p *parsedArgs, args []string) {
	for i := 0; i < len(args); i++ {
		value := map[string]*string{"--from": &p.from, "--out": &p.out}[args[i]]
		switch {
		case args[i] == "--json":
			p.jsonMode = true
		case args[i] == "--debug-cli":
			p.debugCLI = true
		case args[i] == "--help" || args[i] == "-h":
			p.helpRequested = true
		case value != nil && *value == "" && i+1 < len(args) && args[i+1] != "" && !strings.HasPrefix(args[i+1], "--"):
			i++
			*value = args[i]
		default:
			p.lockInvalid = true
		}
	}
}

// savePath gives the path of the save that a command reads, and "" for a command that reads none or
// only carries it. lockedInputs in the tests has a row for each option of every command.
func savePath(p parsedArgs) string {
	first := func(subcommands ...string) bool {
		return len(p.positionalArgs) > 0 && slices.Contains(subcommands, p.positionalArgs[0])
	}
	switch p.command {
	case "plan", "apply", "verify", "restore", "scan", "capture", "export-config", "validate-export":
		return p.manifest
	case "schedule":
		if first("enable") {
			return p.manifest
		}
	case "rebuild":
		return p.from
	case "saves":
		if first("keep") {
			return p.from
		}
	case "profile":
		if first("validate", "inspect") && len(p.positionalArgs) > 1 {
			return p.positionalArgs[1]
		}
	}
	return ""
}

// optionsWithValue are the options whose value can also stand after an equals sign. Those that
// limit a command are not here: parseArgs reads their second form itself.
var optionsWithValue = []string{
	"--choices", "--links", "--driver", "--interval", "--time", "--root", "--state-root", "--events", "--manifest", "--bundle", "--out", "-Out",
	"--name", "-Name", "--profile", "-Profile", "--last", "--run-id", "--export", "--restore-target", "--from", "--path", "--email",
	"--token", "--backup-id", "--artifact-sha256", "--version-id", "--to", "--save-recovery-to",
}

// splitOptionValues gives an option and its value after an equals sign as two arguments.
func splitOptionValues(args []string) []string {
	split := make([]string, 0, len(args))
	for _, arg := range args {
		if name, value, ok := strings.Cut(arg, "="); ok && slices.Contains(optionsWithValue, name) {
			split = append(split, name, value)
			continue
		}
		split = append(split, arg)
	}
	return split
}

// unusableFlag returns a flag that the command cannot follow: one that the engine does not know,
// or one that would limit another command. Without it the run could do more than the person asked
// for, such as a live run for a misspelt --dry-run, or answer another question. Two commands go
// on without a flag that the engine does not know: capabilities, which a caller asks before it
// knows the options of this engine, and the run of a saved schedule (see ignoredFlag).
func unusableFlag(p parsedArgs) string {
	switch {
	case p.showLeftOut && p.command != "plan" && p.command != "apply":
		return "--show-left-out"
	case (p.expectHash != "" || p.expectHashMissing) && p.command != "apply":
		return "--expect-manifest-hash"
	case (p.installAdded != "" || p.addedMissing) && p.command != "apply" && p.command != "rebuild":
		return "--install-added"
	case (p.links != "" || p.linksMissing) && p.command != "apply" && p.command != "rebuild":
		return "--links"
	case (p.target != "" || p.targetMissing) && p.command != "plan":
		return "--target"
	}
	switch p.command {
	case "capture", "import", "bootstrap", "backup", "account", "schedule", "links":
		if p.dryRun {
			return "--dry-run"
		}
	}
	if p.unknownFlag != "" && p.command != "capabilities" && ignoredFlag(p) == "" {
		return p.unknownFlag
	}
	if p.command != "capture" && (p.withoutKept != "" || p.withoutKeptMissing) {
		return "--without-kept"
	}
	switch p.command {
	case "apply", "capture", "rebuild", "restore", "revert", "export-config", "install-updates", "saves":
	default:
		return ""
	}
	wholeOnly := p.command == "revert" || p.command == "export-config"
	switch {
	case (wholeOnly || p.command == "restore") && (p.only != "" || p.onlyMissingValue):
		return "--only"
	case p.command != "capture" && (p.exclude != "" || p.excludeMissing):
		return "--exclude"
	case wholeOnly && p.restoreFilterGiven:
		return "--restore-filter"
	}
	return ""
}

// ignoredFlag returns a flag that the engine does not know and that `schedule run` goes on
// without, with a warning. Nobody is there to read an error of a saved task, so a refusal would
// end the daily check and its save without a word.
func ignoredFlag(p parsedArgs) string {
	if p.command == "schedule" && len(p.positionalArgs) > 0 && p.positionalArgs[0] == "run" {
		return p.unknownFlag
	}
	return ""
}

// namesNoID says that an --only value is empty or has only separators. It must not select
// everything.
func namesNoID(value string) bool { return strings.Trim(value, ", \t") == "" }

// commandUsage returns a short usage blurb for a specific command.
func commandUsage(cmd string) string {
	switch cmd {
	case "capabilities":
		return "Usage: endstate capabilities [--json]\n\nReport CLI capabilities for GUI handshake.\n"
	case "apply":
		return "Usage: endstate apply [--choices <path>] [--links <path>] [--manifest <path>] [--expect-manifest-hash <hash>] [--dry-run] [--show-left-out] [--enable-restore] [--restore-filter <expr>] [--restore-target <captureId>=<targetInstanceId>] [--only <id[,id...]>] [--install-added <kind:name[,...]|all>] [--prune] [--repin] [--confirm] [--bootstrap-backends] [--no-bootstrap] [--json] [--events jsonl]\n\nExecute provisioning plan. --links names a file with the apps from links that you approve, each with eight values of the setup, as plan shows them: [{\"id\": \"...\", \"name\": \"...\", \"url\": \"...\", \"sha256\": \"...\", \"program\": \"...\", \"version\": \"...\", \"signer\": \"...\", \"page\": \"...\"}]. Without it, or when one of the eight is another one, such an app is left out and nothing is downloaded. --restore-target is repeatable and selects a detected target instance for one generation-aware capture; --restore-filter remains the module-level filter and takes precedence. With --only, limit the run to the comma-separated list of row ids that plan lists, of apps and of packages from a source list, or of modules with settings in the file, such as desktop.clock (filtering happens before planning so only the selected apps are installed, restored, and verified). What the setup writes itself belongs to no app: restore entries of no module, and the homeManager configuration. With --only it runs only when --restore-filter has the word _manifest. With --dry-run and --show-left-out, list also what --only and --restore-filter leave out, with the status that it would have, and say of each row whether it is selected; an empty list then selects nothing. With --install-added, also install the named extensions and command-line tools that the person added to the apps of the save, or all of them. They are programs of other people and run with your rights. They come after the apps and the settings. Without it, none is installed. With --prune, converge the engine-managed set to exactly the manifest by removing installed-but-undeclared packages (realizer backends only, e.g. Nix on Linux/macOS). With --repin, reinstall a declared app version when the installed version has drifted from it (supported versioned drivers). --prune and --repin both require --confirm to execute; use --dry-run to preview what would change. --only and --prune cannot be combined. When a selected optional package backend is absent, --bootstrap-backends authorizes the engine to install it via its official installer; --no-bootstrap forces skipping it. Without either flag the engine skips the lane and requests consent.\n"
	case "rebuild":
		return "Usage: endstate rebuild --from <bundle.endstate|manifest.jsonc> [--choices <path>] [--links <path>] [--only <id[,id...]>] [--install-added <kind:name[,...]|all>] [--dry-run] [--confirm] [--no-restore] [--restore-filter <expr>] [--restore-target <captureId>=<targetInstanceId>] [--bootstrap-backends] [--no-bootstrap] [--json] [--events jsonl]\n\nRebuild a machine from a capture bundle (.endstate, or the legacy .zip) or a bare manifest (.jsonc): install the declared apps, restore configuration, then verify. With --only, limit the rebuild to the listed ids, as for apply, so a recipient can take part of a shared setup; the selection scopes installs, config restore, and verification alike. --links names a file with the apps from links that you approve, as for apply; without it, such an app is left out and nothing is downloaded. With --install-added, also install the named extensions and command-line tools that the person added to the apps of the save, or all of them. They are programs of other people and run with your rights. They come after the apps and the settings. Without it, none is installed. --restore-target is repeatable and selects a detected target instance for one generation-aware capture; --restore-filter remains the module-level filter and takes precedence. Restore is ON by default, so a live run (not --dry-run, not --no-restore) requires --confirm. Use --dry-run to preview the plan without changing anything, or --no-restore to install and verify without touching configuration. Backend-bootstrap flags are propagated to apply. Overwritten files are backed up first and can be undone with 'endstate revert'. Local file input only — URL input is not supported.\n"
	case "import":
		return "Usage: endstate import --from unigetui --path <file> [--out <path>] [--pin] [--json]\n\nImport an external package list into an Endstate manifest. The only supported source is 'unigetui' (a UniGetUI .ubundle backup/bundle, JSON). Winget-source packages become manifest apps; every non-winget package (chocolatey, scoop, pip, ...) and every incompatible entry is reported, never silently dropped. With --pin, the app version is recorded (a package's InstallationOptions.Version pin wins over the observed version). Output defaults to manifests/local/imported-unigetui.jsonc (gitignored). This is a pure transform: no installs, no network. Scope: the package list only — UniGetUI's own settings are not imported; Endstate's module catalog restores app config on plan/apply.\n"
	case "verify":
		return "Usage: endstate verify [--choices <path>] [--only <id[,id...]>] [--manifest <path>] [--no-restore] [--restore-filter <expr>] [--json] [--events jsonl]\n\nVerify machine state against manifest. After a setup that restored nothing, --no-restore skips a portable setting that differs (restore_disabled), each captured configuration and the Home Manager check (restore_not_enabled). After a setup that restored some modules, --restore-filter checks only those modules.\n"
	case "capture":
		return "Usage: endstate capture [--only <id[,id...]>] [--exclude <id[,id...]>]... [--without-kept <module-id[,module-id...]>]... [--share] [--portable] [--sanitize] [--name <name>] [--out <path>] [--profile <name>] [--manifest <path>] [--update] [--include-runtimes] [--include-store-apps] [--exclude-store-apps] [--minimize] [--pin] [--driver <name>]... [--json] [--events jsonl]\n\nCapture current machine state. Microsoft Store apps are included by default; --include-store-apps is a deprecated compatibility no-op and --exclude-store-apps wins when both are supplied. Repeat --driver to select more than one package driver. With --only, capture just the listed items: an id that starts with a module tier and a dot (apps.vscode, windows-settings.explorer) selects a config module, and any other id selects a detected app (e.g. --only git-git,apps.vscode). Under --only, a config module attaches only when a selected app matches it by package reference or the module is named outright, so unselected apps' settings are never bundled. Combining --only with --update adds the selection to an existing manifest rather than truncating it. With --update, an app that the existing manifest left out stays out until --only names it. With --exclude, save everything except the listed items; the ids read as for --only. An app id leaves out the app and the settings that no other saved app uses. A module id leaves out the settings of that module and keeps its app. <source>:<ref>, which the JSON answer gives as excludeId, names exactly one app; in it, and in every id, %2C stands for a comma and %25 for a percent sign. --exclude applies after --only and after the merge of --update, so it also takes out what only the existing manifest holds. An id that names nothing is an error. A save made with --only or --exclude names each app that it leaves out, so that Endstate does not call it new later. Use --without-kept to leave out a module’s files kept only for reference while saving its other settings. Use comma-separated module IDs. With --share, files kept only for reference are always left out. For somebody else, use --share: that file names only what you selected. With --share, the bundle is produced for someone else: config restore prefers merging onto the recipient's existing settings rather than replacing them, and the capturing machine name is omitted. --share requires --only and cannot be combined with --sanitize. A save records the installed version of each app as information, except with --share, --portable or --sanitize. With --pin, a save on Windows also holds the version of each Winget and Chocolatey app, and apply installs that version. On Linux and macOS --pin holds nothing and gives a warning.\n"
	case "plan":
		return "Usage: endstate plan --manifest <path> [--choices <path>] [--only <id[,id...]>] [--restore-filter <expr>] [--show-left-out] [--target <windows|linux|darwin>] [--json] [--events jsonl]\n\nGenerate execution plan. With --only, plan just the rows with these ids; they are the ids of the rows that plan lists without it, or of modules with settings in the setup, such as desktop.clock. With --restore-filter, say which restore entries apply would write with the same filter; it cannot be combined with --target. With --show-left-out, list also what these two leave out, with the status that it would have, and say of each row whether it is selected; an empty list then selects nothing. With --target, answer for a computer with that system, on which the installers work and no app of the setup is installed. The answer uses only the setup, the choices and the catalogue. It reads nothing else of this computer and changes nothing.\n"
	case "native":
		return "Usage: endstate native (--ref <catalogue-ref[,ref...]> | --run-id <native-run>) (--dry-run | --approve <digest>) [--json]\n\nPreview trusted packages on DNF5 or APT or undo a recorded installation. Approval requires existing administrator privileges and an unchanged preview. Never elevate a user apply.\n"
	case "catalog-plan":
		return "Usage: endstate catalog-plan --bundle <tracked-bundle-path> [--json] [--events jsonl]\n\nResolve one tracked catalog bundle into ordered module actions without package installation or mutation.\n"
	case "restore":
		return "Usage: endstate restore [--manifest <path>] [--enable-restore] [--dry-run] [--export <path>] [--restore-filter <expr>] [--restore-target <captureId>=<targetInstanceId>] [--json] [--events jsonl]\n\nRestore configuration files. --restore-target is repeatable and selects a detected target instance for one generation-aware capture; --restore-filter remains the module-level filter and takes precedence.\n"
	case "revert":
		return "Usage: endstate revert [--dry-run] [--skip-pending] [--json] [--events jsonl]\n\nRevert last restore operation using journal. With --dry-run, list what the revert would undo without changing anything. A desktop setting that cannot be undone now stays pending; with --skip-pending, revert goes on to the restore before it. What else a run changed is undone by 'endstate rollback --run-id <id> --enable-restore'.\n"
	case "export-config":
		return "Usage: endstate export-config [--manifest <path>] [--export <path>] [--dry-run] [--json] [--events jsonl]\n\nExport configuration files from system to portable directory.\n"
	case "validate-export":
		return "Usage: endstate validate-export [--manifest <path>] [--export <path>] [--json] [--events jsonl]\n\nValidate export directory completeness.\n"
	case "report":
		return "Usage: endstate report [--latest] [--last <n>] [--run-id <id>] [--json]\n\nRetrieve run history.\n"
	case "rollback":
		return "Usage: endstate rollback [--to <generation> | --run-id <id>] [--enable-restore] [--confirm] [--dry-run] [--json] [--events jsonl]\n       endstate rollback --remove-apps <source:ref[,...]> [--run-id <id>] [--confirm] [--dry-run] [--json] [--events jsonl]\n       endstate rollback --run-id <id> --remove-apps all [--confirm] [--dry-run] [--json] [--events jsonl]\n\nRoll back selected provisioning generations using each recorded backend: native generation rollback for Nix and best-effort uninstall for Homebrew and Flatpak. The apps of Winget and Chocolatey stay, and the answer names each one. With --to, targets that engine generation number (see 'endstate generations'); without it, rolls back the newest non-rollback run group. With --enable-restore, ALSO undoes the app preferences of the selected run or, with --to, reverts the home-manager configuration recorded in that generation (symmetric with 'apply --enable-restore'). Whole files and desktop settings are undone by 'endstate revert'. Extensions and command-line tools that the run added go before the packages.\n\nWith --remove-apps, only removes the apps that you name, and undoes no run. Endstate must have added them. With all, it takes the apps of the run without those that a later setup added again. The uninstaller of an app can delete what the app kept on this computer, so read the answer of --dry-run first. Undo the run before you remove its apps.\n\nRequires --confirm; use --dry-run to preview without changing anything.\n"
	case "doctor":
		return "Usage: endstate doctor [--json]\n\nRun system diagnostics.\n"
	case "scan":
		return "Usage: endstate scan [--manifest <path>] [--json] [--events jsonl]\n\nList the installed apps, as a capture would find them. Writes no save and changes nothing.\nWith --manifest, compare them with that save: which apps are gone, new or have another version.\n"
	case "updates":
		return "Usage: endstate updates [--json] [--events jsonl]\n\nAsk Winget, Chocolatey, Flatpak or Homebrew which updates they offer now.\nInstalls and changes nothing. A package manager that gives no answer within two minutes is named.\nAnother command that needs the package managers stops it.\n"
	case "install-updates":
		return "Usage: endstate install-updates --from <file> [--only <source:ref[,...]>] [--dry-run] [--stop-file <file>] [--json] [--events jsonl]\n\nInstall the updates of a file, one app after the other, with Winget, Chocolatey, Flatpak or Homebrew. An\napp gets the version that the file names, or no update. A Flatpak app gets the newest one. An app that\nyou keep on its version in the save, and on Windows and a Mac one that Endstate sees open, stays as\nit is. Some installers close an open app, and Endstate does not know the program of each app. So save your work first.\nWindows can ask for permission for each app.\nA failure or a no ends only the update of that app.\n\nOptions:\n  --from <file>       The answer of 'endstate updates --json'\n  --only <list>       Only these apps of the file, for example winget:Example.Notes,chocolatey:example-tool\n  --dry-run           Say what would happen, and change nothing\n  --stop-file <file>  Start no further app as soon as this file exists\n"
	case "version":
		return "Usage: endstate version [--json]\n       endstate --version [--json]\n\nPrint the version of Endstate.\n"
	case "profile":
		return "Usage: endstate profile <subcommand> [args] [--json]\n\nSubcommands:\n  list              List discovered profiles\n  path <name>       Resolve profile path from name\n  validate <path>   Validate a profile manifest\n  inspect <manifest-path>  Inspect an extracted manifest read-only, without machine evaluation\n"
	case "backup":
		return "Usage: endstate backup <subcommand> [flags] [--json] [--events jsonl]\n\nSubcommands:\n  signup --email <addr> --save-recovery-to <path>\n                              Create account (asks for a passphrase and an optional 24-word phrase)\n  claim --token <token> --save-recovery-to <path>\n                              Attach credentials to a pre-account using the bearer claim token\n                              from the buyer's purchase email (asks for a passphrase).\n                              Replaces any existing local session on success.\n  login --email <addr>          Sign in (asks for the passphrase)\n  logout                        Clear local session\n  status                        Report current session state\n  subscribe                     Start an Endstate Cloud subscription checkout (returns checkoutUrl for the GUI to open)\n  browser-session               Mint a 60s /account portal handoff token (returns sessionToken + accountUrl for the GUI to open)\n  push --profile <path> [--backup-id <id>] [--name <label>]\n                              Encrypt and upload a profile\n  pull --backup-id <id> --to <path> [--version-id <id>] [--overwrite]\n                              Download and restore a profile\n  list                          List backups\n  versions --backup-id <id>     List versions of a backup\n  delete --backup-id <id> --confirm\n                              Permanently delete a backup\n  delete-version --backup-id <id> --version-id <id> --confirm\n                              Soft-delete a backup version\n  recover --email <addr>        Reset passphrase (asks for the recovery phrase, then for the new passphrase)\n\nA script gives these secrets on standard input, one line each, from a file or a password manager. Do not type one\ninside a command: the shell can keep it in its history.\n\nEnv vars:\n  ENDSTATE_OIDC_ISSUER_URL    Backend issuer URL (default: https://substratesystems.io)\n  ENDSTATE_OIDC_AUDIENCE      JWT audience (default: endstate-backup)\n  ENDSTATE_BACKUP_CONCURRENCY Worker pool size for chunk transfer (default 4, clamp 1..16)\n"
	case "saves":
		return "Usage: endstate saves <subcommand> [flags] [--json]\n\nEndstate keeps its own copies of the saves of this computer.\n\nSubcommands:\n  keep --from <file> [--locked <file>] [--events jsonl]\n                    Keep a file that capture wrote on this computer. Your file stays as it is. With --locked,\n                    the list names this locked copy as your file.\n  list              Show the saves that Endstate keeps, the newest first.\n  refresh [--local-only] [--by-hand] [--events jsonl]\n                    Put new apps and other versions into the save, when \"Save what changed\" is on. Settings\n                    stay as you saved them. With --local-only, read only the lists of this computer:\n                    no Winget, and nothing on the internet. With --by-hand, do it now, and accept what changed.\n  undo --id <id> [--to <id>] [--dry-run] [--events jsonl]\n                    Take back the newest change of the save. With --to, go back to a save that the list\n                    offers. This changes the save, and nothing on the computer.\n\nOptions:\n  --id <id>         The newest save, as the list shows it. The command fails when another one is newer.\n  --dry-run         Show which apps and settings would become others in the save.\n"
	case "lock":
		return "Usage: endstate lock --from <file> --out <new file> [--json]\n\nMake a copy of a save that opens only with a password. The save itself stays as it is, and opens without one.\nEndstate asks for the password twice, or reads it as one line from standard input,\nfrom a file or a password manager. It has at least 12 characters.\nNobody can open the copy without the password. Endstate cannot reset it or look it up.\n\nOptions:\n  --from <file>      The save to lock\n  --out <new file>   The locked copy. Its name ends in .endstate, and no file has that name yet\n"
	case "unlock":
		return "Usage: endstate unlock --from <file> --out <new file>.endstate [--json]\n\nMake an ordinary save of a locked one. The locked file stays as it is.\nEndstate asks for the password, or reads it as one line from standard input, from a file or a password manager.\nThe new file opens without a password. Delete it when you no longer need it.\nIt has to come into a folder of your own on the disk of this computer, not on a stick or in a network folder.\n\nOptions:\n  --from <file>      The locked save\n  --out <new file>   The ordinary save. Its name ends in .endstate or .zip, and\n                     no file has it yet\n"
	case "account":
		return "Usage: endstate account <subcommand> [flags] [--json]\n\nSubcommands:\n  delete --confirm  Delete the Endstate Cloud account permanently\n"
	case "bootstrap":
		return "Usage: endstate bootstrap\n\nBootstrap Endstate installation.\n"
	case "links":
		return "Usage: endstate links [<subcommand>] [--json]\n\nLists the apps that Endstate installed from a link, each with its number and its folder. Only on Windows.\n\nSubcommands:\n  look <url> [--program <path>]\n                    Download a zip file and say what is in it: its checksum and its programs, and with\n                    --program who signed that one. Nothing is installed or started, and nothing stays.\n  add <url> --id <id> --name <name> --sha256 <checksum> --program <path> --signer <publisher> --page <url>\n                    Download the file again and install the app, when everything is as you say. Nobody\n                    checked the app. --page is a page where a person finds it. For a program without a\n                    publisher, write --signer= with nothing after it. The address and the page need no\n                    login. Endstate does not start the app.\n  answer <number> yes|no\n                    Say whether the program started. Only after yes, the next save has the link.\n  remove <number> [--confirm]\n                    Move the folder of an app to the folder Removed, with everything in it, and its entry\n                    in the start menu too. Nothing is deleted. --confirm goes on when Windows does not say\n                    whether the app runs.\n  forget <number>   Take an app out of the list whose folder you deleted or moved yourself, so that it can\n                    be installed again. No file is moved or deleted.\n"
	case "schedule":
		return "Usage: endstate schedule <subcommand> [flags] [--json]\n\nSubcommands:\n  set --save-changes on|off   Save new apps and versions once a day, without Winget and the internet, and with\n                              each saves refresh. The drift check stays as it is\n  enable --manifest <path> [--interval daily|weekly] [--time HH:MM] [--auto-push] [--backup-id <id>]\n                              Register drift checks through Windows Task Scheduler, a systemd user timer or launchd\n  disable                     End the drift check and its upload. The daily run stays while --save-changes is on\n  status                      Report saved intent, native registration, and last-run outcome\n  run [--if-due] [--root <path>] [--state-root <path>]\n                              Save what changed, when that is on, and run the drift check, when that is on;\n                              write last-run.json; exit 0 on drift\n                              With --if-due it ends at once when a run came after the last planned time\n                              Waits at most one hour while another run uses the package managers\n  discard-upload --artifact-sha256 <sha> --confirm\n                              Stop retrying one uncertain legacy Cloud upload; the local capture is retained\n"
	default:
		return usageText
	}
}

func main() {
	commands.SurviveClosedOutput()
	if len(os.Args) > 2 && os.Args[1] == "schedule" && os.Args[2] == "run" {
		if code, done := commands.RunWithoutWindow(); done {
			os.Exit(code)
		}
	}
	code := runCLI(os.Args[1:], os.Stdout, os.Stderr)
	checkpoint.Reached("ending", "")
	lockedsave.EndAsStopped()
	os.Exit(code)
}

var dispatchFn = dispatch
var activateCommandValidationModeFn = commands.ActivateValidationMode

var validationModeCommands = map[string]struct{}{
	"capture": {}, "plan": {}, "apply": {}, "rebuild": {},
	"restore": {}, "verify": {}, "revert": {},
}

// nosemgrep: ep-word-set-hint-go -- the closed set of commands of this program
var knownCommands = map[string]struct{}{
	"capabilities": {}, "apply": {}, "rebuild": {}, "import": {}, "verify": {},
	"capture": {}, "plan": {}, "report": {}, "generations": {}, "rollback": {},
	"catalog-plan": {}, "native": {},
	"doctor": {}, "profile": {}, "restore": {}, "revert": {}, "export-config": {}, "scan": {}, "updates": {}, "install-updates": {}, "saves": {}, "links": {},
	"lock": {}, "unlock": {},
	"validate-export": {}, "bootstrap": {}, "backup": {}, "account": {}, "schedule": {},
	"version": {},
}

// runCLI is the process entrypoint without os.Exit. Keeping cleanup visible
// makes validation-mode environment and command-seam restoration testable.
func runCLI(args []string, stdout, stderr io.Writer) int {
	p := parseArgs(args)
	validationContext, activationErr := validationmode.LoadFromEnvironment()
	var validationSession *commands.ValidationModeSession
	if activationErr != nil {
		return renderCLIResult(p, nil, envelope.NewError(
			envelope.ErrTestModeInvalid,
			"Validation mode activation is invalid.",
		), nil, stdout, stderr)
	}

	runStderr := stderr
	if validationContext != nil {
		runStderr = validationRedactingWriter{
			target: stderr,
			roots:  validationOutputRoots(validationContext),
		}
	}

	// Debug output is emitted only after validation-mode activation has been
	// parsed and, when active, through the same root-redacting boundary as
	// command events.
	if p.debugCLI {
		fmt.Fprintf(runStderr, "[debug-cli] command=%q json=%v dryRun=%v enableRestore=%v manifest=%q events=%q\n",
			p.command, p.jsonMode, p.dryRun, p.enableRestore, p.manifest, p.events)
	}

	// Handle --help / no command before doing any further work.
	if p.helpRequested || p.command == "" {
		fmt.Fprint(stdout, commandUsage(p.command))
		return 0
	}

	if validationContext != nil {
		if _, allowed := validationModeCommands[p.command]; !allowed {
			return renderCLIResult(p, nil, envelope.NewError(
				envelope.ErrTestModeCommandForbidden,
				fmt.Sprintf("Command %q is forbidden in validation mode.", p.command),
			), validationContext, stdout, runStderr)
		}
		if p.command == "capture" && len(p.drivers) == 0 {
			p.drivers = []string{validationContext.Descriptor().Inventory.Driver}
		}
		// Validation mode never authorizes backend installation. The command-layer
		// package seams still report the disposable backend as available.
		p.bootstrapBackends = false
		p.noBootstrap = true
	}

	if _, known := knownCommands[p.command]; !known {
		fmt.Fprintf(runStderr, "Unknown command: %q\n\n", p.command)
		fmt.Fprint(stdout, usageText)
		return 1
	}

	var restoreEnvironment func() error
	if validationContext != nil {
		restoreEnvironment, activationErr = validationContext.Activate()
		if activationErr == nil {
			validationSession, activationErr = activateCommandValidationModeFn(validationContext)
		}
		if activationErr != nil {
			if restoreEnvironment != nil {
				_ = restoreEnvironment()
			}
			return renderCLIResult(p, nil, envelope.NewError(
				envelope.ErrTestModeInvalid,
				"Validation mode activation is invalid.",
			), nil, stdout, runStderr)
		}
		defer func() {
			_ = validationSession.Restore()
			_ = restoreEnvironment()
		}()
		restoreDefaultEvents := events.ActivateDefaultWriter(runStderr)
		defer restoreDefaultEvents()
	}

	// The CLI owns the process environment. Nested verify/capture/backup calls
	// resolve ENDSTATE_ROOT independently, so propagate the explicit schedule root.
	if p.command == "schedule" && p.root != "" && filepath.Clean(p.root) != config.ResolveRepoRoot() {
		previous, existed := os.LookupEnv("ENDSTATE_ROOT")
		if err := os.Setenv("ENDSTATE_ROOT", p.root); err != nil {
			return renderCLIResult(p, nil, envelope.NewError(envelope.ErrInternalError, "Invalid schedule root: "+err.Error()), validationContext, stdout, runStderr)
		}
		p.root = config.ResolveRepoRoot()
		defer func() {
			if existed {
				_ = os.Setenv("ENDSTATE_ROOT", previous)
			} else {
				_ = os.Unsetenv("ENDSTATE_ROOT")
			}
		}()
	}

	// The registered timer bakes the registering call's ENDSTATE_STATE_ROOT as an
	// argument. Nested verify/capture/backup calls read the environment, so set it
	// for the invocation only.
	if p.command == "schedule" && p.stateRoot != "" {
		if !filepath.IsAbs(p.stateRoot) {
			return renderCLIResult(p, nil, envelope.NewError(envelope.ErrInternalError, "Invalid schedule state root: the path must be absolute"), validationContext, stdout, runStderr)
		}
		previous, existed := os.LookupEnv("ENDSTATE_STATE_ROOT")
		if err := os.Setenv("ENDSTATE_STATE_ROOT", p.stateRoot); err != nil {
			return renderCLIResult(p, nil, envelope.NewError(envelope.ErrInternalError, "Invalid schedule state root: "+err.Error()), validationContext, stdout, runStderr)
		}
		defer func() {
			if existed {
				_ = os.Setenv("ENDSTATE_STATE_ROOT", previous)
			} else {
				_ = os.Unsetenv("ENDSTATE_STATE_ROOT")
			}
		}()
	}

	if flag := ignoredFlag(p); flag != "" {
		fmt.Fprintf(runStderr, "Warning: endstate schedule run has no option %q. The check goes on without it.\n", flag)
	}

	p.envelopeRunID = envelope.BuildRunID(p.command, time.Now().UTC())
	data, cmdErr := dispatchFn(p)
	if validationSession != nil && validationSession.IsolationError() != nil {
		data = nil
		cmdErr = envelope.NewError(
			envelope.ErrTestModeIsolationViolation,
			"Validation mode rejected an operation outside its disposable authority.",
		)
	}
	return renderCLIResult(p, data, cmdErr, validationContext, stdout, runStderr)
}

func renderCLIResult(p parsedArgs, data interface{}, cmdErr *envelope.Error, validationContext *validationmode.Context, stdout, stderr io.Writer) int {
	if validationContext != nil {
		roots := []string{validationContext.Root(), os.Getenv(validationmode.RootEnvironment)}
		data = redactCLIValue(data, roots)
		cmdErr = redactCLIError(cmdErr, roots)
	}
	repoRoot := ""
	if validationContext != nil || os.Getenv(validationmode.TestModeEnvironment) == "" {
		repoRoot = config.ResolveRepoRoot()
	}

	// Resolve versions from repo root (best-effort; falls back gracefully).
	schemaVersion := config.ReadSchemaVersion(repoRoot)
	cliVersion := config.ReadVersion(repoRoot)

	now := time.Now().UTC()
	runID := p.envelopeRunID
	if runID == "" {
		runID = envelope.BuildRunID(p.command, now)
	}

	if p.jsonMode {
		var env *envelope.Envelope
		if cmdErr != nil {
			env = envelope.NewFailureWithData(p.command, runID, schemaVersion, cliVersion, data, cmdErr)
		} else {
			env = envelope.NewSuccess(p.command, runID, schemaVersion, cliVersion, data)
		}
		if validationContext != nil {
			descriptor := validationContext.Descriptor()
			env.TestMode = &envelope.TestModeIdentity{
				Active: true, ScenarioID: descriptor.ScenarioID, ModuleID: descriptor.ModuleID,
			}
		}

		// The JSON envelope is the LAST line of stdout.
		if err := envelope.Write(stdout, env); err != nil {
			// Last-resort: write a minimal error envelope manually.
			fmt.Fprintf(stdout, `{"schemaVersion":%q,"cliVersion":%q,"command":%q,"runId":%q,"timestampUtc":%q,"success":false,"data":{},"error":{"code":"INTERNAL_ERROR","message":"failed to marshal response"}}`,
				schemaVersion, cliVersion, p.command, runID, now.Format(time.RFC3339))
			fmt.Fprintln(stdout)
			return 1
		}
	} else {
		// Human-readable output. A command without a text of its own prints its data as
		// indented JSON. A run that stopped shows what it did before the error.
		if text := commands.Text(data, cmdErr != nil); text != "" {
			fmt.Fprintln(stdout, text)
		} else if cmdErr == nil && data != nil {
			printData(stdout, data)
		}
		if cmdErr != nil {
			printError(stderr, cmdErr)
		}
	}

	if cmdErr != nil {
		return 1
	}
	return 0
}

func linksWithoutValue() *envelope.Error {
	return envelope.NewError(envelope.ErrManifestValidationError, "--links requires a value: a file with the apps from links that you approve.")
}

func addedWithoutValue() *envelope.Error {
	return envelope.NewError(envelope.ErrManifestValidationError, "--install-added requires a value: no extension or tool was named.").
		WithRemediation("Name them as plan lists them, for example --install-added vscode:example.linter,npm:example-tool, or write --install-added all.")
}

func printError(w io.Writer, err *envelope.Error) {
	fmt.Fprintf(w, "Error [%s]: %s\n", err.Code, terminal.Line(err.Message))
	if err.Remediation != "" {
		fmt.Fprintf(w, "Remediation: %s\n", terminal.Line(err.Remediation))
	}
}

func printData(w io.Writer, data interface{}) {
	b, _ := jsontext.MarshalIndent(data, "  ")
	fmt.Fprintln(w, terminal.Clean(string(b)))
}

func redactCLIError(value *envelope.Error, roots []string) *envelope.Error {
	if value == nil {
		return nil
	}
	result := *value
	result.Message = redactCLIString(result.Message, roots)
	result.Remediation = redactCLIString(result.Remediation, roots)
	result.Detail = redactCLIValue(result.Detail, roots)
	return &result
}

func redactCLIValue(value interface{}, roots []string) interface{} {
	if value == nil {
		return nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return value
	}
	var decoded interface{}
	decoder := json.NewDecoder(strings.NewReader(string(encoded)))
	decoder.UseNumber()
	if err := decoder.Decode(&decoded); err != nil {
		return value
	}
	return redactDecodedCLIValue(decoded, roots)
}

func redactDecodedCLIValue(value interface{}, roots []string) interface{} {
	switch typed := value.(type) {
	case string:
		return redactCLIString(typed, roots)
	case []interface{}:
		for index := range typed {
			typed[index] = redactDecodedCLIValue(typed[index], roots)
		}
	case map[string]interface{}:
		for key, item := range typed {
			typed[key] = redactDecodedCLIValue(item, roots)
		}
	}
	return value
}

func redactCLIString(value string, roots []string) string {
	for _, root := range roots {
		if strings.TrimSpace(root) == "" {
			continue
		}
		plainForms := []string{root, strings.ReplaceAll(root, `\`, "/"), strings.ReplaceAll(root, "/", `\`)}
		forms := make([]string, 0, len(plainForms)*2)
		for _, form := range plainForms {
			forms = append(forms, strings.ReplaceAll(form, `\`, `\\`))
		}
		forms = append(forms, plainForms...)
		for _, form := range forms {
			value = replaceFold(value, form, "$ENDSTATE_ROOT")
		}
	}
	return value
}

func validationOutputRoots(context *validationmode.Context) []string {
	if context == nil {
		return nil
	}
	return []string{context.Root(), os.Getenv(validationmode.RootEnvironment)}
}

type validationRedactingWriter struct {
	target io.Writer
	roots  []string
}

func (w validationRedactingWriter) Write(p []byte) (int, error) {
	redacted := redactCLIString(string(p), w.roots)
	written, err := io.WriteString(w.target, redacted)
	if err != nil {
		return 0, err
	}
	if written != len(redacted) {
		return 0, io.ErrShortWrite
	}
	return len(p), nil
}

func replaceFold(value, old, replacement string) string {
	if old == "" {
		return value
	}
	for {
		index := strings.Index(strings.ToLower(value), strings.ToLower(old))
		if index < 0 {
			return value
		}
		value = value[:index] + replacement + value[index+len(old):]
	}
}

// dispatch routes the parsed command to its handler and returns the data payload
// or an envelope error.
var (
	runCaptureFn = commands.RunCapture
	runRebuildFn = commands.RunRebuild
	runProfileFn = commands.RunProfile
	runPlanFn    = commands.RunPlan
	runScanFn    = commands.RunScan
	runUpdatesFn = commands.RunUpdates

	runInstallUpdatesFn = commands.RunInstallUpdates
	runSavesFn          = commands.RunSaves
	runLinksFn          = commands.RunLinks

	runApplyFn    = commands.RunApply
	runVerifyFn   = commands.RunVerify
	runRestoreFn  = commands.RunRestore
	runRollbackFn = commands.RunRollback
	runRevertFn   = commands.RunRevert
)

func dispatch(p parsedArgs) (interface{}, *envelope.Error) {
	if p.rollbackInvalid {
		return nil, envelope.NewError(envelope.ErrManifestValidationError, "Invalid rollback arguments. Use at most one nonempty selector, name each app of --remove-apps, and specify jsonl with --events.")
	}
	if p.nativeInvalid {
		return nil, envelope.NewError(envelope.ErrManifestValidationError, "Use native with --ref or --run-id and either --dry-run or --approve <digest>.")
	}
	if flag := unusableFlag(p); flag != "" {
		return nil, envelope.NewError(
			envelope.ErrManifestValidationError,
			fmt.Sprintf("endstate %s has no option %q. Nothing was changed.", p.command, flag)).
			WithRemediation("Run endstate " + p.command + " --help to see the options.")
	}
	if p.lockInvalid {
		return nil, envelope.NewError(envelope.ErrManifestValidationError, "endstate "+p.command+" takes only --from <file>, --out <new file> and --json. Nothing was changed.").
			WithRemediation("Endstate asks for the password. A program gives it as one line on standard input. If you typed a password into this command, take another one: a command line can stay readable on this computer.")
	}
	if p.choicesMissing {
		return nil, envelope.NewError(envelope.ErrManifestValidationError, "--choices requires a local destination profile.")
	}
	if err := commands.RefuseLockedSave(savePath(p)); err != nil {
		return nil, err
	}
	if p.restoreFilterGiven {
		switch p.command {
		case "plan", "apply", "restore", "rebuild", "verify":
			if err := commands.CheckRestoreFilter(p.restoreFilter); err != nil {
				return nil, err
			}
		}
	}
	switch p.command {
	case "native":
		return commands.RunNative(p.nativeRefs, p.runID, p.approval, p.dryRun)
	case "capabilities":
		return commands.RunCapabilities()

	case "version":
		return commands.RunVersion()

	case "apply":
		if p.onlyMissingValue {
			return nil, envelope.NewError(
				envelope.ErrManifestValidationError,
				"--only requires a value: no app id was provided").
				WithRemediation("Provide one or more comma-separated app ids, e.g. --only git,vscode.")
		}
		if p.expectHashMissing {
			return nil, envelope.NewError(envelope.ErrManifestValidationError, "--expect-manifest-hash requires a value: the manifest.hash that plan gives.")
		}
		if p.addedMissing {
			return nil, addedWithoutValue()
		}
		if p.linksMissing {
			return nil, linksWithoutValue()
		}
		return runApplyFn(commands.ApplyFlags{
			InstallAdded:       p.installAdded,
			Choices:            p.choices,
			Links:              p.links,
			Manifest:           p.manifest,
			DryRun:             p.dryRun,
			Icons:              p.jsonMode,
			EnableRestore:      p.enableRestore,
			Events:             p.events,
			Export:             p.export,
			RestoreFilter:      p.restoreFilter,
			RestoreTargets:     append([]string(nil), p.restoreTargets...),
			Prune:              p.prune,
			Confirm:            p.confirm,
			Repin:              p.repin,
			BootstrapBackends:  p.bootstrapBackends,
			NoBootstrap:        p.noBootstrap,
			Only:               p.only,
			ShowLeftOut:        p.showLeftOut,
			ExpectManifestHash: p.expectHash,
		})

	case "rebuild":
		if p.onlyMissingValue {
			return nil, envelope.NewError(
				envelope.ErrManifestValidationError,
				"--only requires a value: no app id was provided").
				WithRemediation("Provide one or more comma-separated app ids, e.g. --only git-git.")
		}
		if p.addedMissing {
			return nil, addedWithoutValue()
		}
		if p.linksMissing {
			return nil, linksWithoutValue()
		}
		return runRebuildFn(commands.RebuildFlags{
			InstallAdded:      p.installAdded,
			Choices:           p.choices,
			Links:             p.links,
			From:              p.from,
			DryRun:            p.dryRun,
			Confirm:           p.confirm,
			NoRestore:         p.noRestore,
			Events:            p.events,
			RestoreFilter:     p.restoreFilter,
			RestoreTargets:    append([]string(nil), p.restoreTargets...),
			BootstrapBackends: p.bootstrapBackends,
			NoBootstrap:       p.noBootstrap,
			Only:              p.only,
		})

	case "import":
		return commands.RunImport(commands.ImportFlags{
			From: p.from,
			Path: p.path,
			Out:  p.out,
			Pin:  p.pin,
		})

	case "verify":
		if p.onlyMissingValue {
			return nil, envelope.NewError(envelope.ErrManifestValidationError, "--only requires one or more app IDs.")
		}
		return runVerifyFn(commands.VerifyFlags{
			Only:          p.only,
			Choices:       p.choices,
			Manifest:      p.manifest,
			Events:        p.events,
			NoRestore:     p.noRestore,
			RestoreFilter: p.restoreFilter,
		})

	case "capture":
		if p.driverMissingValue {
			return nil, envelope.NewError(
				envelope.ErrManifestValidationError,
				"--driver requires a package driver name").
				WithRemediation("Provide a driver name, e.g. --driver winget or --driver chocolatey.")
		}
		if p.onlyMissingValue {
			return nil, envelope.NewError(
				envelope.ErrManifestValidationError,
				"--only requires a value: no id was provided").
				WithRemediation("Provide one or more comma-separated ids, e.g. --only git-git,apps.vscode.")
		}
		if p.excludeMissing {
			return nil, envelope.NewError(
				envelope.ErrManifestValidationError,
				"--exclude requires a value: no id was provided").
				WithRemediation("Provide one or more comma-separated ids, e.g. --exclude git-git,apps.vscode.")
		}
		if p.withoutKeptMissing {
			return nil, envelope.NewError(envelope.ErrManifestValidationError,
				"--without-kept requires one or more comma-separated module IDs.")
		}
		return runCaptureFn(commands.CaptureFlags{
			Manifest:         p.manifest,
			Out:              p.out,
			Profile:          p.profile,
			Name:             p.name,
			Portable:         p.portable,
			Sanitize:         p.sanitize,
			Discover:         p.discover,
			Update:           p.update,
			IncludeRuntimes:  p.includeRuntimes,
			IncludeStoreApps: p.includeStoreApps,
			ExcludeStoreApps: p.excludeStoreApps,
			Minimize:         p.minimize,
			Pin:              p.pin,
			Drivers:          p.drivers,
			Events:           p.events,
			Icons:            p.jsonMode,
			Only:             p.only,
			Exclude:          p.exclude,
			WithoutKept:      p.withoutKept,
			Share:            p.share,
		})

	case "plan":
		if p.targetMissing {
			return nil, envelope.NewError(envelope.ErrManifestValidationError, "--target requires a value: windows, linux or darwin.")
		}
		if p.onlyMissingValue {
			return nil, envelope.NewError(envelope.ErrManifestValidationError, "--only requires one or more app IDs.")
		}
		return runPlanFn(commands.PlanFlags{
			Choices:       p.choices,
			Manifest:      p.manifest,
			Events:        p.events,
			Target:        p.target,
			Only:          p.only,
			RestoreFilter: p.restoreFilter,
			ShowLeftOut:   p.showLeftOut,
			Icons:         p.jsonMode,
		})

	case "catalog-plan":
		if p.bundleMissingValue || p.bundle == "" {
			return nil, envelope.NewError(
				envelope.ErrCatalogPlanInvalid,
				"--bundle requires a tracked bundle path.").
				WithRemediation("Provide a path such as bundles/dev-tools.jsonc.")
		}
		return commands.RunCatalogPlan(commands.CatalogPlanFlags{
			Bundle: p.bundle,
			Events: p.events,
			RunID:  p.envelopeRunID,
		})

	case "report":
		return commands.RunReport(commands.ReportFlags{
			Latest: p.latest,
			Last:   p.last,
			RunID:  p.runID,
			Events: p.events,
		})

	case "generations":
		return commands.RunGenerations(commands.GenerationsFlags{
			Events: p.events,
		})

	case "rollback":
		return runRollbackFn(commands.RollbackFlags{
			RunID:         p.runID,
			To:            p.to,
			Confirm:       p.confirm,
			DryRun:        p.dryRun,
			EnableRestore: p.enableRestore,
			RemoveApps:    p.removeApps,
			Events:        p.events,
		})

	case "scan":
		return runScanFn(commands.ScanFlags{Manifest: p.manifest, Events: p.events, Icons: p.jsonMode})

	case "updates":
		return runUpdatesFn(commands.UpdatesFlags{Events: p.events})

	case "install-updates":
		if p.onlyMissingValue {
			return nil, envelope.NewError(envelope.ErrManifestValidationError, "--only requires a non-empty list of apps, each as source:ref.")
		}
		if p.missingValue != "" {
			return nil, envelope.NewError(envelope.ErrManifestValidationError, p.missingValue+" needs a value.")
		}
		return runInstallUpdatesFn(commands.InstallUpdatesFlags{From: p.from, Only: p.only, DryRun: p.dryRun, StopFile: p.stopFile, Events: p.events})

	case "saves":
		if p.missingValue != "" {
			return nil, envelope.NewError(envelope.ErrManifestValidationError, p.missingValue+" needs a value.")
		}
		flags := commands.SavesFlags{From: p.from, Locked: p.locked, ID: p.id, To: p.to, DryRun: p.dryRun, LocalOnly: p.localOnly, ByHand: p.byHand, Events: p.events}
		if len(p.positionalArgs) > 0 {
			flags.Subcommand = p.positionalArgs[0]
		}
		return runSavesFn(flags)

	case "links":
		if p.missingValue != "" {
			return nil, envelope.NewError(envelope.ErrManifestValidationError, p.missingValue+" needs a value. For a program without a publisher, write --signer= with nothing after it.")
		}
		p.newLink.Args, p.newLink.Confirm = p.positionalArgs, p.confirm
		return runLinksFn(p.newLink)

	case "lock":
		return commands.RunLock(p.from, p.out)

	case "unlock":
		return commands.RunUnlock(p.from, p.out)

	case "doctor":
		return commands.RunDoctor(commands.DoctorFlags{
			Events: p.events,
		})

	case "profile":
		subcommand := ""
		var subArgs []string
		if len(p.positionalArgs) > 0 {
			subcommand = p.positionalArgs[0]
			subArgs = p.positionalArgs[1:]
		}
		return runProfileFn(commands.ProfileFlags{
			Subcommand: subcommand,
			Args:       subArgs,
			Events:     p.events,
			Icons:      p.jsonMode,
		})

	case "restore":
		return runRestoreFn(commands.RestoreFlags{
			Manifest:       p.manifest,
			EnableRestore:  p.enableRestore,
			DryRun:         p.dryRun,
			Export:         p.export,
			Events:         p.events,
			RestoreFilter:  p.restoreFilter,
			RestoreTargets: append([]string(nil), p.restoreTargets...),
		})

	case "revert":
		return runRevertFn(commands.RevertFlags{
			Events:      p.events,
			DryRun:      p.dryRun,
			SkipPending: p.skipPending,
		})

	case "export-config":
		return commands.RunExport(commands.ExportFlags{
			Manifest: p.manifest,
			Export:   p.export,
			DryRun:   p.dryRun,
			Events:   p.events,
		})

	case "validate-export":
		return commands.RunValidateExport(commands.ValidateExportFlags{
			Manifest: p.manifest,
			Export:   p.export,
			Events:   p.events,
		})

	case "bootstrap":
		return commands.RunBootstrap(commands.BootstrapFlags{
			Events: p.events,
		})

	case "backup":
		subcommand := ""
		var subArgs []string
		if len(p.positionalArgs) > 0 {
			subcommand = p.positionalArgs[0]
			subArgs = p.positionalArgs[1:]
		}
		return commands.RunBackup(commands.BackupFlags{
			Subcommand:     subcommand,
			Args:           subArgs,
			Email:          p.email,
			Token:          p.token,
			BackupID:       p.backupID,
			VersionID:      p.versionID,
			Profile:        p.profile,
			Name:           p.name,
			IfChanged:      p.ifChanged,
			To:             p.to,
			Confirm:        p.confirm,
			SaveRecoveryTo: p.saveRecoveryTo,
			Overwrite:      p.overwrite,
			Events:         p.events,
		})

	case "account":
		subcommand := ""
		var subArgs []string
		if len(p.positionalArgs) > 0 {
			subcommand = p.positionalArgs[0]
			subArgs = p.positionalArgs[1:]
		}
		return commands.RunAccount(commands.AccountFlags{
			Subcommand: subcommand,
			Args:       subArgs,
			Confirm:    p.confirm,
			Events:     p.events,
		})

	case "schedule":
		subcommand := ""
		if len(p.positionalArgs) > 0 {
			subcommand = p.positionalArgs[0]
		}
		return commands.RunSchedule(commands.ScheduleFlags{
			Subcommand:     subcommand,
			SaveChanges:    p.saveChanges,
			IfDue:          p.ifDue,
			Manifest:       p.manifest,
			Interval:       p.scheduleInterval,
			Time:           p.scheduleTime,
			AutoPush:       p.autoPush,
			BackupID:       p.backupID,
			ArtifactSHA256: p.artifactSHA256,
			Confirm:        p.confirm,
			Root:           p.root,
			JSON:           p.jsonMode,
		})

	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %q\n\n", p.command)
		fmt.Print(usageText)
		os.Exit(1)
		return nil, nil // unreachable
	}
}
