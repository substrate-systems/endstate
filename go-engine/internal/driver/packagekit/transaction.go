package packagekit

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	service              = "org.freedesktop.PackageKit"
	servicePath          = "/org/freedesktop/PackageKit"
	transactionInterface = service + ".Transaction"
	refreshCacheMethod   = "RefreshCache"
	probeTimeout         = 5 * time.Second
	transactionTimeout   = 30 * time.Second

	// Bitfields and enum values from PackageKit's lib/pk-enum.h.
	roleInstall  uint64 = 1 << 11
	roleRefresh  uint64 = 1 << 13
	roleRemove   uint64 = 1 << 14
	roleResolve  uint64 = 1 << 17
	filterNone   uint64 = 1 << 1
	filterNewest uint64 = 1 << 16
	onlyTrusted  uint64 = 1 << 1
	simulate     uint64 = 1 << 2
	exitSuccess  uint32 = 1
	notSupported uint32 = 3

	infoInstalled    uint32 = 1
	infoAvailable    uint32 = 2
	infoUpdating     uint32 = 11
	infoInstalling   uint32 = 12
	infoRemoving     uint32 = 13
	infoObsoleting   uint32 = 15
	infoFinished     uint32 = 18
	infoReinstalling uint32 = 19
	infoDowngrading  uint32 = 20
	infoUntrusted    uint32 = 23
	infoTrusted      uint32 = 24
	infoInstall      uint32 = 27
	infoRemove       uint32 = 28
	infoObsolete     uint32 = 29
	infoDowngrade    uint32 = 30
)

// Probe reads the running PackageKit backend's advertised roles and version.
func Probe(ctx context.Context) (Capabilities, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	conn, owner, err := connect(ctx)
	if err != nil {
		return Capabilities{}, err
	}
	defer conn.Close()

	var props map[string]dbus.Variant
	err = conn.Object(owner, servicePath).CallWithContext(ctx, "org.freedesktop.DBus.Properties.GetAll", 0, service).Store(&props)
	if err != nil {
		return Capabilities{}, callError("read properties", err)
	}
	backend, backendOK := props["BackendName"].Value().(string)
	roles, rolesOK := props["Roles"].Value().(uint64)
	major, majorOK := props["VersionMajor"].Value().(uint32)
	minor, minorOK := props["VersionMinor"].Value().(uint32)
	micro, microOK := props["VersionMicro"].Value().(uint32)
	if !backendOK || backend == "" || !rolesOK || !majorOK || !minorOK || !microOK {
		return Capabilities{}, fmt.Errorf("%w: missing or invalid backend properties", ErrPartial)
	}
	return Capabilities{
		Backend: backend, Version: fmt.Sprintf("%d.%d.%d", major, minor, micro),
		Resolve:         roles&roleResolve != 0,
		SimulateInstall: roles&roleInstall != 0,
		SimulateRemove:  roles&roleRemove != 0,
	}, nil
}

func connect(ctx context.Context) (*dbus.Conn, string, error) {
	if runtime.GOOS != "linux" {
		return nil, "", ErrUnsupported
	}
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	type connection struct {
		conn *dbus.Conn
		err  error
	}
	connected := make(chan connection)
	// Godbus applies its context after dialing. Bound the caller's wait for the dial too.
	go func() {
		auth := dbus.WithAuth(dbus.AuthExternal(strconv.Itoa(os.Geteuid())))
		conn, err := dbus.ConnectSystemBus(dbus.WithContext(ctx), auth, dbus.WithSignalHandler(dbus.NewSequentialSignalHandler()))
		select {
		case connected <- connection{conn: conn, err: err}:
		case <-ctx.Done():
			if conn != nil {
				_ = conn.Close()
			}
		}
	}()
	select {
	case <-ctx.Done():
		return nil, "", ctx.Err()
	case result := <-connected:
		if result.err != nil {
			if err := ctx.Err(); err != nil {
				return nil, "", err
			}
			return nil, "", fmt.Errorf("%w: connect to the system bus: %w", ErrUnavailable, result.err)
		}
		conn := result.conn
		var owner string
		err := conn.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetNameOwner", 0, service).Store(&owner)
		if dbusErrorName(err) == "org.freedesktop.DBus.Error.NameHasNoOwner" {
			err = conn.Object(service, servicePath).CallWithContext(ctx, "org.freedesktop.DBus.Peer.Ping", 0).Err
			if err == nil {
				err = conn.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetNameOwner", 0, service).Store(&owner)
			}
		}
		if err != nil {
			_ = conn.Close()
			return nil, "", callError("find service", err)
		}
		return conn, owner, nil
	}
}

func dbusErrorName(err error) string {
	var busError dbus.Error
	if errors.As(err, &busError) {
		return busError.Name
	}
	return ""
}

func callError(operation string, err error) error {
	// D-Bus error bodies can include private repository details. Keep the error name.
	name := dbusErrorName(err)
	switch name {
	case "org.freedesktop.DBus.Error.ServiceUnknown", "org.freedesktop.DBus.Error.NameHasNoOwner":
		return fmt.Errorf("%w: %s (%s)", ErrUnavailable, operation, name)
	case "org.freedesktop.DBus.Error.UnknownMethod", "org.freedesktop.DBus.Error.NotSupported",
		transactionInterface + ".NotSupported":
		return fmt.Errorf("%w: %s (%s)", ErrUnsupported, operation, name)
	case "":
		return fmt.Errorf("PackageKit %s: %w", operation, err)
	default:
		return fmt.Errorf("PackageKit %s: %s", operation, name)
	}
}

type reportedPackage struct {
	info uint32
	pkg  Package
}

type transactionReport struct {
	packages []reportedPackage
	restarts []Restart
}

func transact(ctx context.Context, method string, args ...any) (transactionReport, error) {
	ctx, cancel := context.WithTimeout(ctx, transactionTimeout)
	defer cancel()
	conn, owner, err := connect(ctx)
	if err != nil {
		return transactionReport{}, err
	}
	defer conn.Close()

	if method == refreshCacheMethod {
		var roles dbus.Variant
		err := conn.Object(owner, servicePath).CallWithContext(ctx, "org.freedesktop.DBus.Properties.Get", 0, service, "Roles").Store(&roles)
		if err != nil {
			return transactionReport{}, callError("read roles", err)
		}
		bits, ok := roles.Value().(uint64)
		if !ok || bits&roleRefresh == 0 {
			return transactionReport{}, ErrUnsupported
		}
	}

	var path dbus.ObjectPath
	err = conn.Object(owner, servicePath).CallWithContext(ctx, service+".CreateTransaction", 0).Store(&path)
	if err != nil {
		return transactionReport{}, callError("create transaction", err)
	}
	signals := make(chan *dbus.Signal, 16)
	conn.Signal(signals)
	err = conn.AddMatchSignalContext(ctx, dbus.WithMatchSender(owner), dbus.WithMatchObjectPath(path),
		dbus.WithMatchInterface(transactionInterface))
	if err != nil {
		return transactionReport{}, callError("subscribe to transaction", err)
	}
	tx := conn.Object(owner, path)
	hints := []string{"interactive=false", "supports-plural-signals=true"}
	if method != refreshCacheMethod {
		// Lookups and simulations accept cached lists of any age.
		hints = append(hints, "cache-age=2147483647")
	}
	if err := tx.CallWithContext(ctx, transactionInterface+".SetHints", 0, hints).Err; err != nil {
		return transactionReport{}, callError("set transaction hints", err)
	}
	if err := tx.CallWithContext(ctx, transactionInterface+"."+method, 0, args...).Err; err != nil {
		return transactionReport{}, callError(method, err)
	}
	return collect(ctx, signals, owner, path)
}

func collect(ctx context.Context, signals <-chan *dbus.Signal, owner string, path dbus.ObjectPath) (transactionReport, error) {
	var report transactionReport
	var incomplete error
	for {
		select {
		case <-ctx.Done():
			return report, errors.Join(incomplete, ErrPartial, ctx.Err())
		case signal, open := <-signals:
			if !open {
				return report, errors.Join(incomplete, fmt.Errorf("%w: transaction connection closed", ErrPartial), ctx.Err())
			}
			if signal.Sender != owner || signal.Path != path {
				continue
			}
			if signal.Name == transactionInterface+".Finished" {
				var exit, duration uint32
				if err := dbus.Store(signal.Body, &exit, &duration); err != nil {
					return report, errors.Join(incomplete, malformedSignal("Finished"))
				}
				if exit != exitSuccess {
					incomplete = errors.Join(incomplete, fmt.Errorf("%w: transaction exit %d", ErrPartial, exit))
				}
				return report, incomplete
			}
			err := report.observe(signal)
			if err != nil && (incomplete == nil || errors.Is(err, ErrUnsupported)) {
				incomplete = err
			}
		}
	}
}

type packageSignal struct {
	Info    uint32
	ID      string
	Summary string
}

func (report *transactionReport) observe(signal *dbus.Signal) error {
	switch signal.Name {
	case transactionInterface + ".Package":
		var item packageSignal
		if dbus.Store(signal.Body, &item.Info, &item.ID, &item.Summary) != nil {
			return malformedSignal("Package")
		}
		return report.addPackage(item)
	case transactionInterface + ".Packages":
		var items []packageSignal
		if dbus.Store(signal.Body, &items) != nil {
			return malformedSignal("Packages")
		}
		var incomplete error
		for _, item := range items {
			if err := report.addPackage(item); err != nil {
				incomplete = err
			}
		}
		return incomplete
	case transactionInterface + ".ErrorCode":
		var code uint32
		var details string
		if dbus.Store(signal.Body, &code, &details) != nil {
			return malformedSignal("ErrorCode")
		}
		if code == notSupported {
			return ErrUnsupported
		}
		return fmt.Errorf("%w: backend error %d", ErrPartial, code)
	case transactionInterface + ".RequireRestart":
		var code uint32
		var id string
		if dbus.Store(signal.Body, &code, &id) != nil {
			return malformedSignal("RequireRestart")
		}
		pkg, err := parseID(id)
		if err != nil {
			return err
		}
		switch code {
		case 1:
			// PkRestartEnum NONE
		case 2:
			report.restarts = append(report.restarts, Restart{Kind: "application", Package: pkg})
		case 3:
			report.restarts = append(report.restarts, Restart{Kind: "session", Package: pkg})
		case 4:
			report.restarts = append(report.restarts, Restart{Kind: "system", Package: pkg})
		case 5:
			report.restarts = append(report.restarts, Restart{Kind: "security-session", Package: pkg})
		case 6:
			report.restarts = append(report.restarts, Restart{Kind: "security-system", Package: pkg})
		default:
			return fmt.Errorf("%w: unrecognized restart type %d", ErrPartial, code)
		}
	case transactionInterface + ".RepoSignatureRequired":
		return fmt.Errorf("%w: repository signature required", ErrPartial)
	case transactionInterface + ".EulaRequired":
		return fmt.Errorf("%w: license acceptance required", ErrPartial)
	case transactionInterface + ".MediaChangeRequired":
		return fmt.Errorf("%w: media change required", ErrPartial)
	}
	return nil
}

func malformedSignal(name string) error {
	return fmt.Errorf("%w: malformed %s signal", ErrPartial, name)
}

func (report *transactionReport) addPackage(item packageSignal) error {
	// PackageKit packs update severity into the high half of both signal formats.
	item.Info &= 0xffff
	if item.Info == infoFinished || item.Info == infoTrusted {
		return nil
	}
	pkg, err := parseID(item.ID)
	if err != nil {
		return err
	}
	report.packages = append(report.packages, reportedPackage{info: item.Info, pkg: pkg})
	return nil
}

func effectAction(info uint32) Action {
	switch info {
	case infoInstall, infoInstalling:
		return Install
	case infoUpdating:
		return Update
	case infoRemove, infoRemoving:
		return Remove
	case infoObsolete, infoObsoleting:
		return Obsolete
	case infoReinstalling:
		return Reinstall
	case infoDowngrade, infoDowngrading:
		return Downgrade
	case infoUntrusted:
		return Untrusted
	default:
		return ""
	}
}
