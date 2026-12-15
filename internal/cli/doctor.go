package cli

import (
	"context"
	"strings"

	"github.com/ildarbinanas-design/env-vault/internal/config"
	apperrors "github.com/ildarbinanas-design/env-vault/internal/errors"
	"github.com/ildarbinanas-design/env-vault/internal/output"
	"github.com/ildarbinanas-design/env-vault/internal/platform"
	"github.com/ildarbinanas-design/env-vault/internal/secretstore"
)

func (a *App) doctorProfile(ctx context.Context, path, profile, backend string, mappings []config.SecretMapping) error {
	presence, blocker := a.profilePresence(ctx, mappings)
	report := output.ProfileReport{
		ConfigPath: path, ConfigExists: true, Profile: profile,
		Backend: backend, TestBackend: backend == "test", BackendAvailable: blocker == nil,
		Mappings: make([]output.MappingCheck, 0, len(mappings)),
	}
	inherited := make(map[string]bool)
	for _, entry := range a.currentEnv {
		if name, _, ok := strings.Cut(entry, "="); ok {
			inherited[platform.CanonicalEnvKey(name)] = true
		}
	}
	var missing, collision string
	for _, mapping := range mappings {
		key := platform.CanonicalEnvKey(mapping.Env)
		check := output.MappingCheck{
			Name: mapping.Name, Env: mapping.Env, Required: mapping.Required,
			Presence: "unknown", EnvCollision: inherited[key],
			SystemTarget: key == "PATH" || key == "HOME",
		}
		if report.BackendAvailable {
			if presence[mapping.Name] {
				check.Presence = "present"
			} else {
				check.Presence = "missing"
				if mapping.Required && missing == "" {
					missing = mapping.Name
				}
			}
		}
		if check.EnvCollision && collision == "" {
			collision = mapping.Env
		}
		report.Mappings = append(report.Mappings, check)
	}
	if missing != "" {
		blocker = apperrors.MissingSecret("doctor", missing)
	} else if blocker == nil && collision != "" {
		blocker = apperrors.New("doctor", apperrors.CodeEnvCollision, "Environment variable already exists: "+collision,
			"Choose another target or review the inherited environment before running exec", apperrors.ExitUsage)
	}
	report.Ready = blocker == nil
	if blocker != nil {
		// The error has a complete report. Do not let runStatus render it again.
		_ = a.renderer().DoctorFailed(report, blocker)
		return apperrors.NewExitStatus(blocker.ExitCode)
	}
	return a.renderer().Success("doctor", report, nil)
}

func (a *App) profilePresence(ctx context.Context, mappings []config.SecretMapping) (map[string]bool, *apperrors.AppError) {
	store, err := a.store("doctor")
	if err != nil {
		if appErr, ok := apperrors.From(err); ok {
			return nil, appErr
		}
		return nil, backendUnavailable("doctor", err)
	}
	if len(mappings) == 0 {
		if _, err := store.List(ctx, secretstore.DefaultService); err != nil {
			return nil, backendUnavailable("doctor", err)
		}
	}
	// Exists preserves the backend's identity rules, including native Windows
	// comparisons. Discard partial answers if any metadata request fails.
	present := make(map[string]bool)
	for _, mapping := range mappings {
		if _, checked := present[mapping.Name]; checked {
			continue
		}
		found, err := store.Exists(ctx, secretstore.DefaultService, mapping.Name)
		if err != nil {
			return nil, backendUnavailable("doctor", err)
		}
		present[mapping.Name] = found
	}
	return present, nil
}
