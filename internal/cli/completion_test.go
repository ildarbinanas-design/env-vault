package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ildarbinanas-design/env-vault/internal/secretstore"
)

func completionOutput(t *testing.T, args ...string) string {
	t.Helper()
	newTransferEnv(t)
	input := &unreadInput{}
	var out, diag bytes.Buffer
	app := newApp(input, &out, &diag)
	app.wrapStore = func(secretstore.Store) secretstore.Store { t.Fatal("completion accessed store"); return nil }
	if code := app.run(args); code != 0 || input.reads != 0 {
		t.Fatalf("completion exit=%d, input reads=%d", code, input.reads)
	}
	return out.String()
}

func TestProfileCompletions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "project.yaml")
	doc := `version: 1
profiles:
  dev: {secrets: [{name: hidden-name, env: PRIVATE_TARGET, required: true}]}
  demo: {secrets: []}
  staging: {secrets: []}
  '-option': {secrets: []}
  'dev;unsafe': {secrets: []}
  "dev\tannotation": {secrets: []}
  "dev\nother": {secrets: []}
`
	if err := os.WriteFile(path, []byte(doc), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"exec", "de"}, "demo\ndev"},
		{[]string{"exec", "--clean-env", "st"}, "staging"},
		{[]string{"exec", "dev", ""}, ""},
		{[]string{"exec", "--", ""}, ""},
		{[]string{"exec", "dev", "--", "command", ""}, ""},
		{[]string{"doctor", "--profile", "de"}, "demo\ndev"},
		{[]string{"profile", "show", ""}, "demo\ndev\nstaging"},
		{[]string{"profile", "add", "st"}, "staging"},
		{[]string{"profile", "remove", "de"}, "demo\ndev"},
		{[]string{"profile", "add", "dev", ""}, ""},
	} {
		args := append([]string{"__completeNoDesc", "--config", path}, tc.args...)
		out := completionOutput(t, args...)
		got, _, _ := strings.Cut(out, ":")
		if strings.TrimSpace(got) != tc.want || strings.Contains(out, "hidden-name") {
			t.Errorf("unexpected profile suggestions for %v", tc.args)
		}
	}
	if err := os.WriteFile(path, []byte("["), 0600); err != nil {
		t.Fatal(err)
	}
	if got := completionOutput(t, "__complete", "exec", "--config", path, ""); !strings.HasPrefix(got, ":4") {
		t.Fatal("bad config must suppress profile and file suggestions")
	}
}

func TestGenerateShellCompletions(t *testing.T) {
	for _, name := range []string{"bash", "zsh", "fish", "powershell"} {
		if script := completionOutput(t, "completion", name); !strings.Contains(script, "env-vault") || !strings.Contains(script, "__complete") {
			t.Errorf("%s script incomplete", name)
		}
	}
}
