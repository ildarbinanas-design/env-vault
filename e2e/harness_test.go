package e2e_test

import (
	"bytes"
	cryptorand "crypto/rand"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	mathrand "math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	binaryEnv           = "ENV_VAULT_E2E_BINARY"
	commitEnv           = "ENV_VAULT_E2E_COMMIT_SHA"
	helperEnv           = "ENV_VAULT_E2E_HELPER"
	contractsDirEnv     = "ENV_VAULT_E2E_CONTRACTS_DIR"
	sentinelRegistryEnv = "ENV_VAULT_E2E_SENTINEL_REGISTRY"
	shuffleScenariosEnv = "ENV_VAULT_E2E_SHUFFLE_SCENARIOS"
	sentinelPrefix      = "ENV_VAULT_E2E_SENTINEL_"
	defaultTimeout      = 10 * time.Second
)

var registryMu sync.Mutex

type suite struct {
	binary      string
	build       expectedBuild
	helper      string
	root        string
	contracts   string
	registry    string
	passthrough map[string]string
}

type scenario struct {
	t             *testing.T
	suite         *suite
	id            string
	root          string
	home          string
	configHome    string
	appData       string
	profile       string
	tmp           string
	storeRoot     string
	store         string
	sentinels     []string
	observations  []observation
	contractMutex sync.Mutex
}

type runOptions struct {
	stdin    []byte
	terminal *os.File
	env      map[string]string
	unset    []string
	cwd      string
	timeout  time.Duration
}

type commandResult struct {
	ExitCode int
	Stdout   string
	Stderr   string
	TimedOut bool
}

type observation struct {
	Ordinal  int      `json:"ordinal"`
	Args     []string `json:"args"`
	ExitCode int      `json:"exit_code"`
	Stdout   string   `json:"stdout"`
	Stderr   string   `json:"stderr"`
	TimedOut bool     `json:"timed_out"`
}

type contractFile struct {
	SchemaVersion int           `json:"schema_version"`
	ScenarioID    string        `json:"scenario_id"`
	Observations  []observation `json:"observations"`
}

type envelope struct {
	OK        bool            `json:"ok"`
	Command   string          `json:"command"`
	Timestamp string          `json:"timestamp"`
	Data      json.RawMessage `json:"data"`
	Warnings  []string        `json:"warnings"`
	Error     *errorObject    `json:"error"`
}

type errorObject struct {
	Code        string `json:"code"`
	Message     string `json:"message"`
	Remediation string `json:"remediation"`
}

func newSuite(t *testing.T) *suite {
	t.Helper()
	binary := os.Getenv(binaryEnv)
	if binary == "" {
		t.Skip(binaryEnv + " is not set; binary-only E2E suite is run by the E2E runner")
	}
	binary = requireExecutable(t, binary, binaryEnv)

	root := t.TempDir()
	helper := os.Getenv(helperEnv)
	if helper == "" {
		helper = filepath.Join(root, executableName("env-vault-e2e-testhelper"))
		buildHelper(t, helper)
	} else {
		helper = requireExecutable(t, helper, helperEnv)
	}

	passthrough := map[string]string{}
	for _, name := range []string{
		"PATH", "PATHEXT", "SYSTEMROOT", "SystemRoot", "WINDIR", "COMSPEC",
		"LD_LIBRARY_PATH", "DYLD_LIBRARY_PATH", "GOCOVERDIR",
	} {
		if value, ok := os.LookupEnv(name); ok {
			passthrough[name] = value
		}
	}
	return &suite{
		binary:      binary,
		build:       readExpectedBuild(t, binary),
		helper:      helper,
		root:        root,
		contracts:   os.Getenv(contractsDirEnv),
		registry:    os.Getenv(sentinelRegistryEnv),
		passthrough: passthrough,
	}
}

// expectedBuild is what the binary under test must report about itself. The
// harness reads it independently from the build information the Go toolchain
// embedded in the file.
type expectedBuild struct {
	version    string
	commit     string
	commitTime string
	modified   bool
	goVersion  string
	platform   string
}

func readExpectedBuild(t *testing.T, binary string) expectedBuild {
	t.Helper()
	info, err := buildinfo.ReadFile(binary)
	if err != nil {
		t.Fatalf("read the build information of %s: %v", binary, err)
	}
	build := expectedBuild{version: "dev", goVersion: info.GoVersion}
	if version := info.Main.Version; version != "" && version != "(devel)" {
		build.version = version
	}
	var goos, goarch string
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			build.commit = setting.Value
		case "vcs.time":
			build.commitTime = setting.Value
		case "vcs.modified":
			build.modified = setting.Value == "true"
		case "GOOS":
			goos = setting.Value
		case "GOARCH":
			goarch = setting.Value
		}
	}
	build.platform = goos + "/" + goarch
	return build
}

// line is the exact one-line --version output ADR 0011 specifies.
func (b expectedBuild) line() string {
	if b.commit == "" {
		return b.version
	}
	line := b.version + " (" + b.commit[:min(7, len(b.commit))]
	if commitTime, err := time.Parse(time.RFC3339, b.commitTime); err == nil {
		line += ", " + commitTime.UTC().Format(time.DateOnly)
	}
	return line + ")"
}

func buildHelper(t *testing.T, target string) {
	t.Helper()
	cmd := exec.Command("go", "build", "-trimpath", "-o", target, "./testhelper")
	configureProcess(cmd)
	cmd.Dir = packageDir(t)
	cmd.Env = os.Environ()
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Start(); err != nil {
		t.Fatalf("start portable E2E helper build: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	timer := time.NewTimer(defaultTimeout * 3)
	defer timer.Stop()
	var err error
	select {
	case err = <-done:
	case <-timer.C:
		_ = terminateProcessTree(cmd)
		cleanupTimer := time.NewTimer(5 * time.Second)
		defer cleanupTimer.Stop()
		select {
		case <-done:
			t.Fatalf("build portable E2E helper timed out")
		case <-cleanupTimer.C:
			t.Fatalf("portable E2E helper build process tree did not exit within 5s after timeout termination")
		}
	}
	if err != nil {
		t.Fatalf("build portable E2E helper: %v\n%s", err, output.Bytes())
	}
}

func packageDir(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve e2e package directory")
	}
	return filepath.Dir(file)
}

func requireExecutable(t *testing.T, path, label string) string {
	t.Helper()
	abs, err := filepath.Abs(path)
	if err != nil {
		t.Fatalf("resolve %s: %v", label, err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		t.Fatalf("stat %s: %v", label, err)
	}
	if !info.Mode().IsRegular() {
		t.Fatalf("%s is not a regular file", label)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("%s is not executable", label)
	}
	return abs
}

func executableName(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

func newScenario(t *testing.T, s *suite, id string) *scenario {
	t.Helper()
	root := t.TempDir()
	sc := &scenario{
		t:          t,
		suite:      s,
		id:         id,
		root:       root,
		home:       filepath.Join(root, "home"),
		configHome: filepath.Join(root, "xdg-config"),
		appData:    filepath.Join(root, "appdata"),
		profile:    filepath.Join(root, "userprofile"),
		tmp:        filepath.Join(root, "tmp"),
	}
	// The child receives TMP/TEMP/TMPDIR=sc.tmp, so the explicitly gated test
	// backend must also live below that child-visible os.TempDir().
	sc.storeRoot = filepath.Join(sc.tmp, "backend")
	sc.store = filepath.Join(sc.storeRoot, "store.gob")
	for _, dir := range []string{sc.home, sc.configHome, sc.appData, sc.profile, sc.tmp} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatalf("create isolated directory: %v", err)
		}
	}
	_ = sc.newSentinel()
	t.Cleanup(func() { sc.scanSavedFiles() })
	return sc
}

func (sc *scenario) newSentinel() string {
	return sc.newSizedSentinel(len(sentinelPrefix) + 48)
}

func (sc *scenario) newSizedSentinel(size int) string {
	sc.t.Helper()
	if size < len(sentinelPrefix)+48 {
		sc.t.Fatal("sentinel length is too small")
	}
	random := make([]byte, (size-len(sentinelPrefix)+1)/2)
	if _, err := cryptorand.Read(random); err != nil {
		sc.t.Fatalf("generate sentinel: %v", err)
	}
	value := (sentinelPrefix + hex.EncodeToString(random))[:size]
	clear(random)
	sc.sentinels = append(sc.sentinels, value)
	if sc.suite.registry != "" {
		sum := sha256.Sum256([]byte(value))
		entry := struct {
			SchemaVersion int    `json:"schema_version"`
			ScenarioID    string `json:"scenario_id"`
			SHA256        string `json:"sha256"`
		}{1, sc.id, hex.EncodeToString(sum[:])}
		data, err := json.Marshal(entry)
		if err != nil {
			sc.t.Fatalf("encode sentinel registry entry: %v", err)
		}
		registryMu.Lock()
		err = appendPrivateFile(sc.suite.registry, append(data, '\n'))
		registryMu.Unlock()
		if err != nil {
			sc.t.Fatalf("write sentinel registry: %v", err)
		}
	}
	return value
}

func appendPrivateFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	if _, err := file.Write(data); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}

func (sc *scenario) baseEnv(extra map[string]string, unset []string) []string {
	values := make(map[string]string, len(sc.suite.passthrough)+16+len(extra))
	for key, value := range sc.suite.passthrough {
		values[key] = value
	}
	for key, value := range map[string]string{
		"HOME":                                  sc.home,
		"XDG_CONFIG_HOME":                       sc.configHome,
		"APPDATA":                               sc.appData,
		"USERPROFILE":                           sc.profile,
		"TMPDIR":                                sc.tmp,
		"TMP":                                   sc.tmp,
		"TEMP":                                  sc.tmp,
		"ENV_VAULT_BACKEND":                     "test",
		"ENV_VAULT_ALLOW_INSECURE_TEST_BACKEND": "1",
		"ENV_VAULT_TEST_STORE":                  sc.store,
		"ENV_VAULT_E2E_CHILD_MARKER":            "public-marker",
	} {
		values[key] = value
	}
	for key, value := range extra {
		values[key] = value
	}
	for _, key := range unset {
		for existing := range values {
			if strings.EqualFold(existing, key) {
				delete(values, existing)
			}
		}
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	env := make([]string, 0, len(keys))
	for _, key := range keys {
		env = append(env, key+"="+values[key])
	}
	return env
}

func (sc *scenario) run(args ...string) commandResult {
	return sc.runWith(runOptions{}, args...)
}

func (sc *scenario) runWith(options runOptions, args ...string) commandResult {
	sc.t.Helper()
	if options.timeout <= 0 {
		options.timeout = defaultTimeout
	}
	if options.cwd == "" {
		options.cwd = sc.root
	}
	cmd := exec.Command(sc.suite.binary, args...)
	configureProcess(cmd)
	cmd.Dir = options.cwd
	cmd.Env = sc.baseEnv(options.env, options.unset)
	cmd.Stdin = bytes.NewReader(options.stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		sc.t.Fatalf("start env-vault binary: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	timer := time.NewTimer(options.timeout)
	defer timer.Stop()
	var waitErr error
	timedOut := false
	select {
	case waitErr = <-done:
	case <-timer.C:
		timedOut = true
		_ = terminateProcessTree(cmd)
		cleanupTimer := time.NewTimer(5 * time.Second)
		defer cleanupTimer.Stop()
		select {
		case waitErr = <-done:
		case <-cleanupTimer.C:
			sc.t.Fatalf("env-vault process tree did not exit within 5s after timeout termination")
		}
	}
	result := commandResult{
		ExitCode: exitCode(cmd, waitErr),
		Stdout:   stdout.String(),
		Stderr:   stderr.String(),
		TimedOut: timedOut,
	}
	sc.assertNoSentinel("stdout", []byte(result.Stdout))
	sc.assertNoSentinel("stderr", []byte(result.Stderr))
	sc.recordContract(args, result)
	return result
}

func exitCode(cmd *exec.Cmd, waitErr error) int {
	if waitErr == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if errors.As(waitErr, &exitErr) {
		return exitErr.ExitCode()
	}
	if cmd.ProcessState != nil {
		return cmd.ProcessState.ExitCode()
	}
	return -1
}

func (sc *scenario) recordContract(args []string, result commandResult) {
	sc.t.Helper()
	if sc.suite.contracts == "" {
		return
	}
	sc.contractMutex.Lock()
	defer sc.contractMutex.Unlock()
	observation := observation{
		Ordinal:  len(sc.observations) + 1,
		Args:     sc.normalizeArgs(args),
		ExitCode: result.ExitCode,
		Stdout:   sc.normalizeText(result.Stdout),
		Stderr:   sc.normalizeText(result.Stderr),
		TimedOut: result.TimedOut,
	}
	sc.observations = append(sc.observations, observation)
	contract := contractFile{SchemaVersion: 1, ScenarioID: sc.id, Observations: sc.observations}
	data, err := json.MarshalIndent(contract, "", "  ")
	if err != nil {
		sc.t.Fatalf("encode scenario contract: %v", err)
	}
	data = append(data, '\n')
	sc.assertNoSentinel("normalized contract", data)
	if err := os.MkdirAll(sc.suite.contracts, 0o700); err != nil {
		sc.t.Fatalf("create contracts directory: %v", err)
	}
	path := filepath.Join(sc.suite.contracts, sc.id+".json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		sc.t.Fatalf("write scenario contract: %v", err)
	}
}

func (sc *scenario) normalizeArgs(args []string) []string {
	out := make([]string, len(args))
	for index, arg := range args {
		out[index] = sc.normalizeText(arg)
	}
	return out
}

var timestampPattern = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?Z`)

func (sc *scenario) normalizeText(value string) string {
	value = strings.ReplaceAll(value, "\r\n", "\n")
	value = strings.ReplaceAll(value, "\r", "\n")
	trimmed := strings.TrimSpace(value)
	if strings.HasPrefix(trimmed, "{") {
		var decoded any
		if json.Unmarshal([]byte(trimmed), &decoded) == nil {
			decoded = sc.normalizeJSONValue(decoded, "")
			if data, err := json.Marshal(decoded); err == nil {
				if strings.HasSuffix(value, "\n") {
					return string(data) + "\n"
				}
				return string(data)
			}
		}
	}
	return sc.normalizeScalarText(value)
}

func (sc *scenario) normalizeScalarText(value string) string {
	// The helper receives hashes rather than secret values, but those hashes are
	// still derived from each run's random sentinel. Normalize them explicitly
	// so baseline/candidate contracts compare public behavior instead of random
	// fixture identity. Do not normalize the sentinel itself: any raw sentinel
	// reaching a contract must continue to fail the leak assertion below.
	for index, sentinel := range sc.sentinels {
		value = strings.ReplaceAll(value, sha256Text(sentinel), fmt.Sprintf("<SENTINEL_SHA256_%d>", index+1))
	}
	replacements := [][2]string{
		{sc.store, "<TEST_STORE>"},
		{sc.storeRoot, "<TEST_STORE_ROOT>"},
		{sc.suite.binary, "<ENV_VAULT_BINARY>"},
		{sc.suite.helper, "<TEST_HELPER>"},
		{sc.root, "<SCENARIO_ROOT>"},
		{sc.suite.root, "<SUITE_ROOT>"},
	}
	// Local source builds place env-vault and env-vault-e2e-helper in the
	// same directory. Replace the longer path before its prefix.
	sort.SliceStable(replacements, func(i, j int) bool {
		return len(replacements[i][0]) > len(replacements[j][0])
	})
	for _, replacement := range replacements {
		for _, path := range []string{replacement[0], filepath.ToSlash(replacement[0])} {
			if path != "" {
				value = strings.ReplaceAll(value, path, replacement[1])
			}
		}
	}
	// The version line and the build fields change with every commit and
	// toolchain, so contracts record only their shape.
	build := sc.suite.build
	for _, replacement := range [][2]string{
		{build.line(), "<VERSION_LINE>"},
		{build.version, "<VERSION>"},
		{build.commit, "<COMMIT>"},
		{build.goVersion, "<GO_VERSION>"},
		{build.platform, "<PLATFORM>"},
	} {
		// A bare "dev" is too common a word to mask, and "/" is an unknown platform.
		if replacement[0] != "" && replacement[0] != "dev" && replacement[0] != "/" {
			value = strings.ReplaceAll(value, replacement[0], replacement[1])
		}
	}
	value = timestampPattern.ReplaceAllString(value, "<TIMESTAMP>")
	return value
}

func TestContractNormalizationPrefersCompletePaths(t *testing.T) {
	short := filepath.Join("bin", "env-vault")
	long := short + "-e2e-helper"
	for _, paths := range [][2]string{{short, long}, {long, short}} {
		sc := &scenario{suite: &suite{binary: paths[0], helper: paths[1]}}
		input := filepath.ToSlash(paths[0]) + " " + filepath.ToSlash(paths[1])
		if got := sc.normalizeScalarText(input); got != "<ENV_VAULT_BINARY> <TEST_HELPER>" {
			t.Fatal("one path was replaced inside the other")
		}
	}
}

func TestContractNormalizationReplacesSentinelDerivedHashes(t *testing.T) {
	sc := &scenario{
		t:     t,
		suite: &suite{},
	}
	sc.newSentinel()
	sc.newSentinel()
	input := "A=" + sha256Text(sc.sentinels[0]) + " B=" + sha256Text(sc.sentinels[1])
	want := "A=<SENTINEL_SHA256_1> B=<SENTINEL_SHA256_2>"
	if got := sc.normalizeScalarText(input); got != want {
		t.Fatalf("normalized hash contract=%q, want %q", got, want)
	}
	if got := sc.normalizeScalarText(sc.sentinels[0]); got != sc.sentinels[0] {
		t.Fatal("raw sentinels must not be normalized because that would mask a leak")
	}
}

func TestContractNormalizationMasksOnlyTheBinaryBuild(t *testing.T) {
	build := expectedBuild{
		version:    "v0.4.0",
		commit:     "1fd6638295fb616189e66da7cc110cf4831a3d94",
		commitTime: "2026-09-27T10:16:51Z",
		goVersion:  "go1.26.5",
		platform:   "linux/amd64",
	}
	sc := &scenario{t: t, suite: &suite{build: build}}

	if got, want := sc.normalizeScalarText("v0.4.0 (1fd6638, 2026-09-27)\n"), "<VERSION_LINE>\n"; got != want {
		t.Fatalf("normalized version line=%q, want %q", got, want)
	}
	if got, want := sc.normalizeScalarText("v0.3.9\n"), "v0.3.9\n"; got != want {
		t.Fatalf("unexpected version was masked: got %q, want %q", got, want)
	}
	input := `{"commit":"1fd6638295fb616189e66da7cc110cf4831a3d94","commit_time":"2026-09-27T10:16:51Z","go":"go1.26.5","modified":false,"platform":"linux/amd64","unexpected":"v0.3.9","version":"v0.4.0"}`
	want := `{"commit":"\u003cCOMMIT\u003e","commit_time":"\u003cTIMESTAMP\u003e","go":"\u003cGO_VERSION\u003e","modified":false,"platform":"\u003cPLATFORM\u003e","unexpected":"v0.3.9","version":"\u003cVERSION\u003e"}`
	if got := sc.normalizeText(input); got != want {
		t.Fatalf("normalized JSON version=%q, want %q", got, want)
	}

	dev := &scenario{t: t, suite: &suite{build: expectedBuild{version: "dev", platform: "/"}}}
	if got, want := dev.normalizeScalarText("/dev/null dev\n"), "/dev/null dev\n"; got != want {
		t.Fatalf("a development build masked ordinary text: got %q, want %q", got, want)
	}
}

func TestExpectedVersionLine(t *testing.T) {
	for _, tc := range []struct {
		build expectedBuild
		want  string
	}{
		{expectedBuild{version: "v0.4.0", commit: "1fd6638295fb616189e66da7cc110cf4831a3d94", commitTime: "2026-09-27T10:16:51Z"}, "v0.4.0 (1fd6638, 2026-09-27)"},
		{expectedBuild{version: "v0.4.0", commit: "1fd6638295fb"}, "v0.4.0 (1fd6638)"},
		{expectedBuild{version: "dev"}, "dev"},
	} {
		if got := tc.build.line(); got != tc.want {
			t.Fatalf("%+v line=%q, want %q", tc.build, got, tc.want)
		}
	}
}

func shuffleScenarioCases(t *testing.T, tests []scenarioCase) {
	t.Helper()
	if os.Getenv(shuffleScenariosEnv) != "1" {
		return
	}
	var random [8]byte
	if _, err := cryptorand.Read(random[:]); err != nil {
		t.Fatalf("generate scenario shuffle seed: %v", err)
	}
	seed := int64(binary.LittleEndian.Uint64(random[:]) & uint64(^uint64(0)>>1))
	if seed == 0 {
		seed = 1
	}
	t.Logf("ENV_VAULT_E2E_SCENARIO_SHUFFLE_SEED=%d", seed)
	mathrand.New(mathrand.NewSource(seed)).Shuffle(len(tests), func(left, right int) {
		tests[left], tests[right] = tests[right], tests[left]
	})
}

func (sc *scenario) normalizeJSONValue(value any, parentKey string) any {
	switch typed := value.(type) {
	case string:
		return sc.normalizeScalarText(typed)
	case []any:
		for index := range typed {
			typed[index] = sc.normalizeJSONValue(typed[index], parentKey)
		}
		if sc.id == "CONCURRENCY_PROFILE_MUTATIONS" && parentKey == "secrets" {
			// Lock acquisition intentionally races, so the final mapping insertion
			// order is not a public guarantee of this scenario. Canonicalize only
			// this proven-unordered concurrent result; sequential profile/list
			// scenarios preserve and compare their public array order verbatim.
			sort.Slice(typed, func(left, right int) bool {
				leftJSON, _ := json.Marshal(typed[left])
				rightJSON, _ := json.Marshal(typed[right])
				return bytes.Compare(leftJSON, rightJSON) < 0
			})
		}
		return typed
	case map[string]any:
		for key, child := range typed {
			typed[key] = sc.normalizeJSONValue(child, key)
		}
		return typed
	default:
		return typed
	}
}

func TestContractNormalizationCanonicalizesOnlyConcurrentMappings(t *testing.T) {
	input := func() []any {
		return []any{map[string]any{"rank": float64(2)}, map[string]any{"rank": float64(1)}}
	}
	concurrent := (&scenario{id: "CONCURRENCY_PROFILE_MUTATIONS"}).normalizeJSONValue(input(), "secrets").([]any)
	if got := concurrent[0].(map[string]any)["rank"]; got != float64(1) {
		t.Fatalf("concurrent mapping order was not canonicalized: %v", concurrent)
	}
	sequential := (&scenario{id: "PROFILE_LIFECYCLE"}).normalizeJSONValue(input(), "secrets").([]any)
	if got := sequential[0].(map[string]any)["rank"]; got != float64(2) {
		t.Fatalf("sequential public order was unexpectedly normalized: %v", sequential)
	}
}

func (sc *scenario) assertNoSentinel(label string, data []byte) {
	sc.t.Helper()
	if containsSentinel(data, sc.sentinels) {
		sc.t.Fatalf("security invariant failed: sentinel leaked to %s", label)
	}
}

func containsSentinel(data []byte, sentinels []string) bool {
	for _, sentinel := range sentinels {
		if len(data) < len(sentinel) {
			continue
		}
		raw := []byte(sentinel)
		if bytes.Contains(data, raw) {
			return true
		}
		// The unpadded form also matches the start of a padded encoding.
		for _, encoding := range []*base64.Encoding{base64.RawStdEncoding, base64.RawURLEncoding} {
			if len(data) >= encoding.EncodedLen(len(raw)) && bytes.Contains(data, encoding.AppendEncode(nil, raw)) {
				return true
			}
		}
		if len(data) >= hex.EncodedLen(len(raw)) {
			encoded := hex.AppendEncode(nil, raw)
			if bytes.Contains(data, encoded) || bytes.Contains(data, bytes.ToUpper(encoded)) {
				return true
			}
		}
	}
	return false
}

func TestContainsSentinelEncodings(t *testing.T) {
	sc := &scenario{t: t, suite: &suite{}}
	generated := sc.newSentinel()
	// Force the two Base64 alphabets to differ, even on a hex-only suffix.
	value := generated + "\xff\xff\xff"
	raw := []byte(value)
	// A shortened passphrase has no marker. The scenario still knows it.
	short := generated[len(generated)-8:]
	values := []string{value, short}
	for name, encoded := range map[string]string{
		"raw":         value,
		"standard":    base64.StdEncoding.EncodeToString(raw),
		"rawStandard": base64.RawStdEncoding.EncodeToString(raw),
		"url":         base64.URLEncoding.EncodeToString(raw),
		"rawURL":      base64.RawURLEncoding.EncodeToString(raw),
		"hex":         hex.EncodeToString(raw),
		"upperHex":    strings.ToUpper(hex.EncodeToString(raw)),
		"short":       base64.RawStdEncoding.EncodeToString([]byte(short)),
	} {
		if !containsSentinel([]byte("field="+encoded+"\n"), values) {
			t.Errorf("missed %s encoding", name)
		}
	}
	if containsSentinel([]byte(sha256Text(value)), []string{value}) {
		t.Fatal("sentinel digest incorrectly reported as a leak")
	}
}

func (sc *scenario) scanSavedFiles() {
	if sc.t.Failed() {
		// Still scan and report additional leakage without exposing content.
	}
	if err := scanSavedTree(sc.root, sc.store, sc.sentinels); err != nil {
		sc.t.Errorf("security scan: %v", err)
	}
}

func scanSavedTree(root, intentionalStore string, sentinels []string) error {
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			if containsSentinel([]byte(target), sentinels) {
				return errors.New("sentinel leaked to saved symlink target")
			}
			// Do not follow links: the symlink-defense scenario intentionally
			// leaves hostile config/lock links behind. Their target text is
			// scanned above, while files below the isolated root are visited by
			// WalkDir through their real paths.
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("saved test path is not a regular file: %s", filepath.Base(path))
		}
		if filepath.Clean(path) == filepath.Clean(intentionalStore) {
			// The exact triple-gated backend file is the one intentional
			// secret-bearing file. Siblings, backups, and temporary files are
			// still scanned fail-closed.
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if containsSentinel(data, sentinels) {
			return errors.New("sentinel leaked to saved test file")
		}
		return nil
	})
}

func TestSavedFileScannerCoversTestStoreSiblings(t *testing.T) {
	root := t.TempDir()
	store := filepath.Join(root, "backend", "store.gob")
	if err := os.MkdirAll(filepath.Dir(store), 0o700); err != nil {
		t.Fatal(err)
	}
	sentinel := (&scenario{t: t, suite: &suite{}}).newSentinel()
	if err := os.WriteFile(store, []byte(sentinel), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := scanSavedTree(root, store, []string{sentinel}); err != nil {
		t.Fatalf("exact intentional store must be excluded: %v", err)
	}
	encoded := base64.StdEncoding.AppendEncode(nil, []byte(sentinel))
	if err := os.WriteFile(filepath.Join(filepath.Dir(store), "unexpected-backup"), encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := scanSavedTree(root, store, []string{sentinel}); err == nil {
		t.Fatal("sentinel in test-store sibling was not detected")
	}
	if runtime.GOOS != "windows" {
		backup := filepath.Join(filepath.Dir(store), "unexpected-backup")
		if err := os.Remove(backup); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(root, "fixture-link")
		if err := os.Symlink("benign-target", link); err != nil {
			t.Fatal(err)
		}
		if err := scanSavedTree(root, store, []string{sentinel}); err != nil {
			t.Fatalf("benign symlink fixture rejected: %v", err)
		}
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(hex.EncodeToString([]byte(sentinel)), link); err != nil {
			t.Fatal("could not create encoded symlink fixture")
		}
		if err := scanSavedTree(root, store, []string{sentinel}); err == nil {
			t.Fatal("sentinel in symlink target was not detected")
		}
	}
}

func (sc *scenario) scanFile(path, label string) []byte {
	sc.t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		sc.t.Fatalf("read %s: %v", label, err)
	}
	sc.assertNoSentinel(label, data)
	return data
}

func wantExit(t *testing.T, result commandResult, code int) {
	t.Helper()
	if result.TimedOut {
		t.Fatalf("command timed out")
	}
	if result.ExitCode != code {
		t.Fatalf("exit code=%d, want %d; stdout=%q stderr=%q", result.ExitCode, code, result.Stdout, result.Stderr)
	}
}

func wantContains(t *testing.T, value, substring, label string) {
	t.Helper()
	if !strings.Contains(value, substring) {
		t.Fatalf("%s does not contain %q: %q", label, substring, value)
	}
}

func wantNotContains(t *testing.T, value, substring, label string) {
	t.Helper()
	if strings.Contains(value, substring) {
		t.Fatalf("%s unexpectedly contains %q", label, substring)
	}
}

func wantEmpty(t *testing.T, value, label string) {
	t.Helper()
	if value != "" {
		t.Fatalf("%s=%q, want empty", label, value)
	}
}

func parseEnvelope(t *testing.T, result commandResult) envelope {
	t.Helper()
	return parseEnvelopeBytes(t, []byte(result.Stdout), "stdout")
}

func parseEnvelopeBytes(t *testing.T, data []byte, label string) envelope {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatalf("decode JSON envelope fields from %s: %v", label, err)
	}
	wantFields := []string{"ok", "command", "timestamp", "data", "warnings", "error"}
	if len(fields) != len(wantFields) {
		t.Fatalf("JSON envelope in %s has fields %v, want %v", label, sortedMapKeys(fields), wantFields)
	}
	for _, field := range wantFields {
		if _, ok := fields[field]; !ok {
			t.Fatalf("JSON envelope in %s is missing field %q", label, field)
		}
	}
	var got envelope
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&got); err != nil {
		t.Fatalf("decode strict JSON envelope from %s: %v", label, err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		t.Fatalf("JSON envelope in %s has trailing data: %v", label, err)
	}
	if got.Command == "" || got.Timestamp == "" || got.Warnings == nil {
		t.Fatalf("incomplete JSON envelope: %#v", got)
	}
	if _, err := time.Parse(time.RFC3339, got.Timestamp); err != nil {
		t.Fatalf("invalid envelope timestamp: %q", got.Timestamp)
	}
	dataIsNull := bytes.Equal(bytes.TrimSpace(got.Data), []byte("null"))
	if got.OK && (got.Error != nil || dataIsNull) {
		t.Fatalf("successful envelope has invalid data/error shape: %#v", got)
	}
	profileFailure := false
	if !got.OK && got.Command == "doctor" && !dataIsNull {
		report := parseDataMap(t, got)
		profileFailure = report["profile"] != nil && report["ready"] == false && report["mappings"] != nil
	}
	if !got.OK && (got.Error == nil || (!dataIsNull && !profileFailure) || got.Error.Code == "" || got.Error.Message == "" || got.Error.Remediation == "") {
		t.Fatalf("error envelope has invalid data/error shape: %#v", got)
	}
	return got
}

func sortedMapKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func parseDataMap(t *testing.T, got envelope) map[string]any {
	t.Helper()
	var data map[string]any
	if err := json.Unmarshal(got.Data, &data); err != nil {
		t.Fatalf("decode envelope data: %v", err)
	}
	return data
}

func sha256Text(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func fileSHA256(t *testing.T, filename string) [sha256.Size]byte {
	t.Helper()
	data, err := os.ReadFile(filename)
	if err != nil {
		t.Fatalf("hash saved test file %s: %v", filepath.Base(filename), err)
	}
	defer clear(data)
	return sha256.Sum256(data)
}
