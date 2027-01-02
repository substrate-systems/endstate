module github.com/Artexis10/endstate/go-engine

go 1.26.0

// Keep Go 1.22 Windows path semantics: EvalSymlinks resolves junctions and
// mount points (ResolveRepoRoot, bootstrap). Drop only with a junction test.
godebug (
	winreadlinkvolume=0
	winsymlink=0
)

require (
	c2sp.org/CCTV/age v0.0.0-20261101064804-b88c4b206254
	filippo.io/age v1.4.0
	github.com/bmatcuk/doublestar/v4 v4.9.1
	github.com/danieljoos/wincred v1.2.3
	github.com/godbus/dbus/v5 v5.2.2
	github.com/gofrs/flock v0.11.0
	github.com/golang-jwt/jwt/v5 v5.3.1
	github.com/pelletier/go-toml/v2 v2.4.3
	github.com/tailscale/hujson v0.0.0-20261214173757-8cf2fc3ee7af
	github.com/tyler-smith/go-bip39 v1.1.0
	github.com/zalando/go-keyring v0.2.8
	golang.org/x/crypto v0.56.0
	golang.org/x/sys v0.47.0
	golang.org/x/term v0.45.0
	golang.org/x/text v0.42.0
)

require filippo.io/hpke v0.4.0 // indirect
