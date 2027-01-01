// Copyright 2026 Substrate Systems OÜ
// SPDX-License-Identifier: Apache-2.0

package schedule

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Artexis10/endstate/go-engine/internal/safepath"
)

const (
	// LaunchdLabel is the name of the daily run on a Mac.
	LaunchdLabel   = "com.substratesystems.endstate.daily"
	launchdBackend = "launchd"
	// IfDue ends a run at once when the last one is from after the last planned time. launchd starts the daily run
	// also at login, because it does not make up for a time at which the Mac was off.
	IfDue = "--if-due"
	// maxJobFile is far over the size of the file that Endstate writes.
	maxJobFile = 64 << 10
)

// LaunchdRegistrar keeps the daily run as a job of launchd for one person. It needs no administrator.
type LaunchdRegistrar struct {
	Folder string // of the jobs of the person
	User   int
	// Launchctl runs launchctl. err says that nobody could start it, and code is its exit code.
	Launchctl func(ctx context.Context, args ...string) (out string, code int, err error)
	// Allowed says whether macOS lets the job of this file start, or whether the person switched it off in its settings.
	Allowed func(ctx context.Context, path string) (bool, error)
	Pause   time.Duration // between two tries to start a job whose old one is still ending
}

func newLaunchdRegistrar() *LaunchdRegistrar {
	home, _ := os.UserHomeDir()
	return &LaunchdRegistrar{Folder: filepath.Join(home, "Library", "LaunchAgents"), User: os.Getuid(), Launchctl: launchctl, Allowed: allowed, Pause: 500 * time.Millisecond}
}

func launchctl(ctx context.Context, args ...string) (string, int, error) {
	out, err := exec.CommandContext(ctx, "/bin/launchctl", args...).CombinedOutput()
	var ended *exec.ExitError
	if errors.As(err, &ended) && ctx.Err() == nil {
		return string(out), ended.ExitCode(), nil
	}
	return string(out), 0, err
}

// askAllowed asks the system. Its answer 2 is SMAppServiceStatusRequiresApproval. launchctl does not know of this
// switch: it starts such a job, and macOS still has it as not allowed.
const askAllowed = `function run(a) { ObjC.import("ServiceManagement"); return $.SMAppService.statusForLegacyURL($.NSURL.fileURLWithPath(a[0])) }`

func allowed(ctx context.Context, path string) (bool, error) {
	out, err := exec.CommandContext(ctx, "/usr/bin/osascript", "-l", "JavaScript", "-e", askAllowed, path).Output()
	return strings.TrimSpace(string(out)) != "2", err // before macOS 13 there is neither the question nor the switch
}

// switchedOff says that the person does not let the job start.
func (r *LaunchdRegistrar) switchedOff(ctx context.Context) bool {
	may, err := r.Allowed(ctx, r.path())
	return err == nil && !may
}

func (r *LaunchdRegistrar) path() string    { return filepath.Join(r.Folder, LaunchdLabel+".plist") }
func (r *LaunchdRegistrar) session() string { return "gui/" + strconv.Itoa(r.User) }
func (r *LaunchdRegistrar) job() string     { return r.session() + "/" + LaunchdLabel }

// works runs launchctl and says whether it ended well.
func (r *LaunchdRegistrar) works(ctx context.Context, args ...string) (bool, error) {
	_, code, err := r.Launchctl(ctx, args...)
	return err == nil && code == 0, err
}

func (r *LaunchdRegistrar) Availability(ctx context.Context, _ *Config) Availability {
	there, err := r.works(ctx, "print", r.session())
	if err != nil {
		return Availability{Backend: launchdBackend, Reason: "SCHEDULER_UNAVAILABLE", Detail: err.Error()}
	}
	if !there {
		return Availability{Backend: launchdBackend, Reason: "SCHEDULER_UNAVAILABLE", Detail: "this account has no desktop session",
			Remedy: "Log in on the screen of this Mac, then try again there."}
	}
	return Availability{Supported: true, Backend: launchdBackend}
}

func (*LaunchdRegistrar) LockRegistration(context.Context) (func(), error) { return func() {}, nil }

// Registered reads the file of the job. It gives an error for a file that Endstate may not touch.
func (r *LaunchdRegistrar) Registered(ctx context.Context) (*DailyRun, error) {
	text, err := r.file()
	if err != nil || text == nil {
		return nil, err
	}
	run, err := parseJob(text)
	if err != nil {
		return nil, err
	}
	if r.switchedOff(ctx) {
		run.Idle, run.Remedy = true, allowInBackground
		return run, nil
	}
	loaded, err := r.works(ctx, "print", r.job())
	if err != nil {
		return nil, registrationError("inspect", "INSPECTION_FAILED", err)
	}
	if !loaded {
		// Without a desktop session there is no job yet, and launchd starts it at the next login.
		if run.Idle, err = r.works(ctx, "print", r.session()); err != nil {
			return nil, registrationError("inspect", "INSPECTION_FAILED", err)
		}
	}
	return run, nil
}

// allowInBackground is the one way back for a job that the person switched off there.
const allowInBackground = "Open System Settings, General, Login Items & Extensions, and allow endstate to run in the background."

// file gives the file of the job, or nil when there is none.
func (r *LaunchdRegistrar) file() ([]byte, error) {
	info, err := os.Lstat(r.path())
	switch {
	case os.IsNotExist(err):
		return nil, nil
	case err != nil:
		return nil, registrationError("inspect", "INSPECTION_FAILED", err)
	case !info.Mode().IsRegular():
		return nil, foreignJob("it is no plain file")
	case info.Size() > maxJobFile:
		return nil, foreignJob("it is too large")
	}
	text, err := os.ReadFile(r.path())
	if err != nil {
		return nil, registrationError("inspect", "INSPECTION_FAILED", err)
	}
	return text, nil
}

func foreignJob(why string) error {
	name := LaunchdLabel + ".plist"
	return &RegistrationError{Phase: "preflight", Reason: "OWNERSHIP_CONFLICT", Detail: name + " is not a job of Endstate: " + why,
		Remedy: "The folder Library/LaunchAgents has a file " + name + " that Endstate did not make. Move it away, then try again."}
}

// Enable writes the whole job from the intent. A job that is as it should be stays. One that the person switched off in
// macOS gets its file and no start, so macOS starts it when the person allows it again.
func (r *LaunchdRegistrar) Enable(ctx context.Context, intent Intent, cfg *Config, save func() error) error {
	run, err := r.Registered(ctx)
	if err != nil {
		return err
	}
	before, err := r.file()
	if err != nil {
		return err
	}
	text, err := newJob(intent)
	if err != nil {
		return registrationError("prepare", "INVALID_INTENT", err)
	}
	cfg.TaskName = LaunchdLabel
	if !intent.KeepCheck {
		cfg.Enabled = true
	}
	if err := save(); err != nil {
		return registrationError("prepare", "CONFIG_WRITE_FAILED", err)
	}
	if run.isAs(intent) {
		return nil
	}
	if err := r.end(ctx); err != nil {
		return err
	}
	if err := os.MkdirAll(r.Folder, 0o755); err != nil {
		return registrationError("enable", "NATIVE_OPERATION_FAILED", err)
	}
	if err := safepath.AtomicWriteFile(r.path(), []byte(text), 0o644); err != nil {
		return registrationError("enable", "NATIVE_OPERATION_FAILED", err)
	}
	if r.switchedOff(ctx) {
		return &RegistrationError{Phase: "enable", Reason: "NOT_STARTED", Detail: "the background item is switched off in macOS", Remedy: allowInBackground}
	}
	failure := r.start(ctx)
	if failure == nil {
		return nil
	}
	// The job before comes back. Its failure would say nothing new.
	if before == nil {
		_ = os.Remove(r.path())
	} else if safepath.AtomicWriteFile(r.path(), before, 0o644) == nil {
		_ = r.start(ctx)
	}
	return failure
}

// start gives launchd the file of the job. The job before can need a moment to end.
func (r *LaunchdRegistrar) start(ctx context.Context) error {
	if _, err := r.works(ctx, "enable", r.job()); err != nil {
		return registrationError("enable", "NATIVE_OPERATION_FAILED", err)
	}
	said := ""
	for try := range 6 {
		if try > 0 {
			select {
			case <-ctx.Done():
				return registrationError("enable", "NATIVE_OPERATION_FAILED", ctx.Err())
			case <-time.After(r.Pause):
			}
		}
		out, _, err := r.Launchctl(ctx, "bootstrap", r.session(), r.path())
		if err != nil {
			return registrationError("enable", "NATIVE_OPERATION_FAILED", err)
		}
		if said = strings.TrimSpace(out); said == "" {
			said = "the job is not there after its start"
		}
		if loaded, err := r.works(ctx, "print", r.job()); err == nil && loaded {
			return nil
		}
	}
	return &RegistrationError{Phase: "enable", Reason: "NATIVE_OPERATION_FAILED", Detail: said,
		Remedy: allowInBackground}
}

// end takes the job from launchd, and leaves its file.
func (r *LaunchdRegistrar) end(ctx context.Context) error {
	out, _, err := r.Launchctl(ctx, "bootout", r.job())
	if err != nil {
		return registrationError("disable", "NATIVE_OPERATION_FAILED", err)
	}
	for try := range 6 {
		if try > 0 {
			select {
			case <-ctx.Done():
				return registrationError("disable", "NATIVE_OPERATION_FAILED", ctx.Err())
			case <-time.After(r.Pause):
			}
		}
		if loaded, err := r.works(ctx, "print", r.job()); err == nil && !loaded {
			return nil
		}
	}
	return registrationError("disable", "NATIVE_OPERATION_FAILED", errors.New(strings.TrimSpace(out)))
}

func (r *LaunchdRegistrar) Disable(ctx context.Context, cfg *Config, save func() error) error {
	run, err := r.Registered(ctx)
	if err != nil {
		return err
	}
	cfg.TaskName = LaunchdLabel
	cfg.Enabled = false
	if err := save(); err != nil {
		return registrationError("prepare", "CONFIG_WRITE_FAILED", err)
	}
	if run == nil {
		return nil
	}
	if err := r.end(ctx); err != nil {
		return err
	}
	if err := os.Remove(r.path()); err != nil && !os.IsNotExist(err) {
		return registrationError("disable", "NATIVE_OPERATION_FAILED", err)
	}
	return nil
}

func (r *LaunchdRegistrar) Inspect(ctx context.Context, cfg *Config) Observation {
	seen := Observation{Availability: r.Availability(ctx, cfg)}
	run, err := r.Registered(ctx)
	if err != nil {
		seen.StateReason, seen.StateDetail = "NATIVE_STATE_UNKNOWN", err.Error()
		return seen
	}
	there, active := run != nil, run != nil && !run.Idle && seen.Supported
	seen.Enabled, seen.Active = &there, &active
	return seen
}

// newJob is the file of a daily run. A weekly one runs on Monday, as on Linux.
func newJob(intent Intent) (string, error) {
	at, err := time.Parse("15:04", intent.Time)
	if err != nil {
		return "", err
	}
	day := ""
	switch intent.Interval {
	case "daily":
	case "weekly":
		day = "\n\t\t<key>Weekday</key>\n\t\t<integer>1</integer>"
	default:
		return "", errors.New("interval must be daily or weekly")
	}
	var command strings.Builder
	for _, part := range slices.Concat([]string{intent.Executable}, intent.Args, []string{IfDue}) {
		fmt.Fprintf(&command, "\n\t\t<string>%s</string>", escaped(part))
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + LaunchdLabel + `</string>
	<key>ProgramArguments</key>
	<array>` + command.String() + `
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>StartCalendarInterval</key>
	<dict>
		<key>Hour</key>
		<integer>` + strconv.Itoa(at.Hour()) + `</integer>
		<key>Minute</key>
		<integer>` + strconv.Itoa(at.Minute()) + `</integer>` + day + `
	</dict>
</dict>
</plist>
`, nil
}

// parseJob reads the daily run from its file, and gives an error for each one that Endstate did not write.
func parseJob(text []byte) (*DailyRun, error) {
	d := xml.NewDecoder(bytes.NewReader(text))
	value, err := propertyList(d)
	job, _ := value.(map[string]any)
	if err != nil || job == nil {
		return nil, foreignJob("nobody can read it")
	}
	parts, _ := job["ProgramArguments"].([]any)
	command := make([]string, 0, len(parts))
	for _, part := range parts {
		text, _ := part.(string)
		command = append(command, text)
	}
	if job["Label"] != LaunchdLabel || job["Program"] != nil || len(command) < 2 {
		return nil, foreignJob("it does not start the daily run of Endstate")
	}
	if at := slices.Index(command, IfDue); at == len(command)-1 {
		command = command[:at]
	}
	own, _ := os.Executable()
	if name := strings.ToLower(filepath.Base(command[0])); !strings.HasPrefix(name, "endstate") && command[0] != own || !isDailyRun(command[1:]) {
		return nil, foreignJob("it does not start the daily run of Endstate")
	}
	run := &DailyRun{Command: command, Interval: "daily"}
	if plan, _ := job["StartCalendarInterval"].(map[string]any); plan != nil {
		number := func(key string) int {
			text, _ := plan[key].(string)
			value, err := strconv.Atoi(text)
			if err != nil {
				return -1
			}
			return value
		}
		if hour, minute := number("Hour"), number("Minute"); hour >= 0 && hour < 24 && minute >= 0 && minute < 60 {
			run.Time = fmt.Sprintf("%02d:%02d", hour, minute)
		}
		if plan["Weekday"] != nil {
			run.Interval = "weekly"
		}
	}
	same, err := newJob(Intent{Executable: command[0], Args: command[1:], Interval: run.Interval, Time: run.Time})
	run.complete = err == nil && same == string(text)
	return run, nil
}

// propertyList gives the value of the next element: a map, a list, a text, which is also a number, or a bool. It is
// nil at the end of the element around it.
func propertyList(d *xml.Decoder) (any, error) {
	for {
		token, err := d.Token()
		if err != nil {
			return nil, err
		}
		start, opens := token.(xml.StartElement)
		if _, closes := token.(xml.EndElement); closes {
			return nil, nil
		}
		if !opens {
			continue
		}
		switch start.Name.Local {
		case "plist":
			return propertyList(d)
		case "true", "false":
			return start.Name.Local == "true", d.Skip()
		case "array", "dict":
			list := []any{}
			for {
				value, err := propertyList(d)
				if err != nil {
					return nil, err
				}
				if value == nil {
					break
				}
				list = append(list, value)
			}
			if start.Name.Local == "array" {
				return list, nil
			}
			if len(list)%2 != 0 {
				return nil, io.ErrUnexpectedEOF
			}
			all := map[string]any{}
			for pair := range slices.Chunk(list, 2) {
				key, _ := pair[0].(string)
				all[key] = pair[1]
			}
			return all, nil
		}
		var text string
		err = d.DecodeElement(&text, &start)
		return text, err
	}
}

// LastPlanned is the last time before now at which the system starts the daily run. ok is false when the system does
// not say the time.
func (d *DailyRun) LastPlanned(now time.Time) (planned time.Time, ok bool) {
	at, err := time.Parse("15:04", d.Time)
	if err != nil {
		return time.Time{}, false
	}
	for back := 0; ; back++ {
		planned = time.Date(now.Year(), now.Month(), now.Day()-back, at.Hour(), at.Minute(), 0, 0, now.Location())
		if !planned.After(now) && (d.Interval != "weekly" || planned.Weekday() == time.Monday) {
			return planned, true
		}
	}
}
