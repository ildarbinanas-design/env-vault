//go:build !windows

package tests

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Exercise the actual copy/paste path without downloading or installing anything.
func TestManualInstallStopsAtFirstFailure(t *testing.T) {
	_, section, ok := strings.Cut(readFile(t, "../README.md"), "### Manual download")
	_, section, code := strings.Cut(section, "```sh\n")
	block, _, end := strings.Cut(section, "```")
	if !ok || !code || !end {
		t.Fatal("missing manual installation example")
	}
	const mocks = `
curl() {
 case "$2" in
  *.sha256) step=checksums ;;
  *) step=archive ;;
 esac
 echo "$step" >> "$log"
 [ "$fail" != "$step" ] || return 1
 case "$step" in
  archive) : > "${2##*/}" ;;
  checksums) printf '%s\n' fake > "${2##*/}" ;;
 esac
}
sha256sum() {
 echo digest >> "$log"
 [ "$fail" != digest ] || return 1
 if [ "$fail" = mismatch ]; then echo wrong; else echo fake; fi
}
gh() {
 echo verify >> "$log"
 [ "$fail" != verify ] &&
 [ "$*" = "attestation verify env-vault-linux-amd64.tar.gz --repo ildarbinanas-design/env-vault --signer-workflow ildarbinanas-design/env-vault/.github/workflows/release.yml --source-ref refs/heads/main --deny-self-hosted-runners" ]
}
tar() {
 echo unpack >> "$log"
 [ "$fail" != unpack ] || return 1
 mkdir -p env-vault-linux-amd64
 printf '%s\n' '#!/bin/sh' 'echo run >> "$log"' > env-vault-linux-amd64/env-vault
 chmod 700 env-vault-linux-amd64/env-vault
}
`
	steps := []string{"archive", "checksums", "digest", "verify", "unpack", "run"}
	for i, fail := range []string{"archive", "checksums", "digest", "verify", "unpack", "success", "mismatch"} {
		t.Run(fail, func(t *testing.T) {
			dir := t.TempDir()
			log := filepath.Join(dir, "calls")
			cmd := exec.Command("/bin/sh", "-c", mocks+"\n"+block)
			cmd.Dir = dir
			cmd.Env = []string{"PATH=/usr/bin:/bin", "log=" + log, "fail=" + fail}
			err := cmd.Run()
			if (err == nil) != (fail == "success") {
				t.Fatal("wrong installation exit status")
			}
			if fail == "mismatch" {
				i = 2
			}
			if got := strings.Fields(readFile(t, log)); strings.Join(got, " ") != strings.Join(steps[:i+1], " ") {
				t.Fatalf("unexpected installation steps %v", got)
			}
		})
	}
}
