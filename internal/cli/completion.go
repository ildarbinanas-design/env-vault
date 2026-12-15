package cli

import (
	"regexp"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/ildarbinanas-design/env-vault/internal/config"
)

// The config can come from an untrusted checkout. Never put shell syntax,
// terminal controls, flag-like names or Cobra directives in suggestions.
var safeProfileSuggestion = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]*$`)

func registerProfileCompletions(root *cobra.Command, args []string) {
	// Cobra parses an artificial "--" while completing. Only the original
	// request reliably distinguishes the first child word from a profile.
	if len(args) == 0 || (args[0] != cobra.ShellCompRequestCmd && args[0] != cobra.ShellCompNoDescRequestCmd) || slices.Contains(args, "--") {
		return
	}
	for _, cmd := range root.Commands() {
		switch cmd.Name() {
		case "exec":
			cmd.ValidArgsFunction = completeProfile
		case "profile":
			for _, sub := range cmd.Commands() {
				switch sub.Name() {
				case "show", "add", "remove":
					sub.ValidArgsFunction = completeProfile
				}
			}
		case "doctor":
			_ = cmd.RegisterFlagCompletionFunc("profile", completeProfile)
		}
	}
}

func completeProfile(cmd *cobra.Command, args []string, prefix string) ([]cobra.Completion, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	path, err := cmd.Flags().GetString("config")
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	cfg, _, _, err := config.LoadForRead(path)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	var result []cobra.Completion
	for _, name := range config.ProfileNames(cfg) {
		if strings.HasPrefix(name, prefix) && safeProfileSuggestion.MatchString(name) {
			result = append(result, name)
		}
	}
	return result, cobra.ShellCompDirectiveNoFileComp
}
