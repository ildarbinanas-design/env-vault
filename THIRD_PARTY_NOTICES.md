# Third-Party Notices

env-vault is licensed under the MIT License. This project depends on third-party Go modules that remain under their respective licenses.

Direct runtime dependencies:

| Module | Version | License |
|---|---:|---|
| `github.com/99designs/keyring` | `v1.2.2` | MIT |
| `github.com/danieljoos/wincred` | `v1.2.3` | MIT |
| `github.com/godbus/dbus` | `v0.0.0-20190726142602-4481cbc300e2` | BSD-2-Clause |
| `github.com/gsterjov/go-libsecret` | `v0.0.0-20161001094733-a6f4afe4910c` | MIT |
| `github.com/gofrs/flock` | `v0.13.2` | BSD-3-Clause |
| `github.com/spf13/cobra` | `v1.10.2` | Apache-2.0 |
| `golang.org/x/crypto` | `v0.61.0` | BSD-3-Clause |
| `golang.org/x/sys` | `v0.51.0` | BSD-3-Clause |
| `golang.org/x/term` | `v0.49.0` | BSD-3-Clause |
| `golang.org/x/text` | `v0.45.0` | BSD-3-Clause |
| `gopkg.in/yaml.v3` | `v3.0.1` | MIT/Apache-2.0 style Go YAML license |

CI runs `scripts/license-check.sh`, pinned to `go-licenses v2.0.1`, natively on
Linux, macOS, and Windows before publishing binaries. The matrix checks the
resolved CLI dependency tree and allows only the documented permissive license
families. Update this direct dependency table whenever the direct requirements
in `go.mod` change.
