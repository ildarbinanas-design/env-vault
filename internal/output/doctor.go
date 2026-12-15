package output

import (
	"fmt"
	"io"

	apperrors "github.com/ildarbinanas-design/env-vault/internal/errors"
)

// ProfileReport describes readiness by metadata. A present entry may still
// require separate permission to retrieve its value.
type ProfileReport struct {
	ConfigPath       string         `json:"config_path"`
	ConfigExists     bool           `json:"config_exists"`
	Backend          string         `json:"backend"`
	TestBackend      bool           `json:"test_backend"`
	Profile          string         `json:"profile"`
	BackendAvailable bool           `json:"backend_available"`
	Ready            bool           `json:"ready"`
	Mappings         []MappingCheck `json:"mappings"`
}

type MappingCheck struct {
	Name         string `json:"name"`
	Env          string `json:"env"`
	Required     bool   `json:"required"`
	Presence     string `json:"presence"`
	EnvCollision bool   `json:"env_collision"`
	SystemTarget bool   `json:"system_target"`
}

// DoctorFailed preserves the completed report in the error envelope.
func (r Renderer) DoctorFailed(report ProfileReport, err *apperrors.AppError) error {
	return r.writeError("doctor", err, report)
}

func (r ProfileReport) writeHuman(w io.Writer) error {
	if _, err := fmt.Fprintf(w, "profile: %q ready=%t (metadata only)\nconfig: %q\nbackend: %s available=%t\n",
		r.Profile, r.Ready, r.ConfigPath, r.Backend, r.BackendAvailable); err != nil {
		return err
	}
	for _, mapping := range r.Mappings {
		kind := "optional"
		if mapping.Required {
			kind = "required"
		}
		details := mapping.Presence
		if mapping.EnvCollision {
			details += ", environment collision"
		}
		if mapping.SystemTarget {
			details += ", system target"
		}
		if _, err := fmt.Fprintf(w, "%s:%s %s %s\n", mapping.Name, mapping.Env, kind, details); err != nil {
			return err
		}
	}
	return nil
}
