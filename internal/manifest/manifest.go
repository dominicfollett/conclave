// Package manifest reads the conclave app manifest.
//
// The canonical schema is conclave.yaml at the repo root. The deployed per-app
// copy lives inside the instance at /etc/conclave/manifest.yaml, and that copy
// is the contract the runner reads.
package manifest

import (
	"errors"
	"fmt"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"
)

// DefaultRetentionBundles applies when retention.bundles is absent. Retaining at
// least one host-side copy is what makes eject non-destructive.
const DefaultRetentionBundles = 5

// Mode is how an app is reachable from outside the host.
type Mode string

const (
	ModeLocal   Mode = "local"
	ModeTailnet Mode = "tailnet"
	ModePublic  Mode = "public"
)

const modeList = "local, tailnet, public"

// Manifest mirrors conclave.yaml. Fields whose Go zero value is itself a legal
// setting are pointers, so an absent key stays distinguishable from an explicit
// one and the runner can fall back to the conclave profile's default.
type Manifest struct {
	Name      string    `yaml:"name"`
	Version   string    `yaml:"version"`
	Expose    Expose    `yaml:"expose"`
	State     State     `yaml:"state"`
	Limits    Limits    `yaml:"limits"`
	Lifecycle Lifecycle `yaml:"lifecycle"`
	Retention Retention `yaml:"retention"`
}

type Expose struct {
	Port int  `yaml:"port"`
	Mode Mode `yaml:"mode"`
}

type State struct {
	Path     string `yaml:"path"`
	PreEject string `yaml:"pre_eject"`
}

type Limits struct {
	Memory string `yaml:"memory"`
	CPU    int    `yaml:"cpu"`
}

type Lifecycle struct {
	Autostart *bool  `yaml:"autostart"`
	OnCrash   string `yaml:"on_crash"`
}

type Retention struct {
	// Bundles is nil only when the key is absent from the document. Parse fills
	// it in, so it is never nil on a Manifest that Parse returned.
	Bundles *int `yaml:"bundles"`
}

// Parse decodes a manifest, applies defaults, and validates the result.
//
// Unknown keys are rejected. A typo in a document that gates data safety should
// fail loudly rather than silently leave the mistyped field at its default.
func Parse(data []byte) (*Manifest, error) {
	var m Manifest
	if err := yaml.UnmarshalWithOptions(data, &m, yaml.Strict()); err != nil {
		return nil, err
	}

	if m.Retention.Bundles == nil {
		n := DefaultRetentionBundles
		m.Retention.Bundles = &n
	}

	if err := m.Validate(); err != nil {
		return nil, err
	}
	return &m, nil
}

// Load reads and parses the manifest at p.
func Load(p string) (*Manifest, error) {
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	m, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	return m, nil
}

// Validate reports every problem it finds rather than only the first, so a
// broken manifest can be fixed in one pass.
func (m *Manifest) Validate() error {
	var errs []error

	if m.Name == "" {
		errs = append(errs, errors.New("name: required"))
	} else if err := validInstanceName(m.Name); err != nil {
		errs = append(errs, fmt.Errorf("name: %w", err))
	}

	if m.Expose.Port < 1 || m.Expose.Port > 65535 {
		errs = append(errs, fmt.Errorf("expose.port: %d is out of range (1-65535)", m.Expose.Port))
	}

	switch m.Expose.Mode {
	case ModeLocal, ModeTailnet, ModePublic:
	case "":
		errs = append(errs, fmt.Errorf("expose.mode: required, one of %s", modeList))
	default:
		errs = append(errs, fmt.Errorf("expose.mode: %q is not one of %s", m.Expose.Mode, modeList))
	}

	if m.State.Path == "" {
		errs = append(errs, errors.New("state.path: required"))
	} else if !path.IsAbs(m.State.Path) {
		errs = append(errs, fmt.Errorf("state.path: %q must be absolute", m.State.Path))
	}

	// pre_eject runs via `incus exec`, where a relative path resolves against a
	// working directory the manifest does not control.
	if m.State.PreEject != "" && !path.IsAbs(m.State.PreEject) {
		errs = append(errs, fmt.Errorf("state.pre_eject: %q must be absolute", m.State.PreEject))
	}

	if m.Limits.Memory != "" {
		if err := validMemory(m.Limits.Memory); err != nil {
			errs = append(errs, fmt.Errorf("limits.memory: %w", err))
		}
	}

	if m.Limits.CPU < 0 {
		errs = append(errs, fmt.Errorf("limits.cpu: %d must not be negative", m.Limits.CPU))
	}

	if m.Retention.Bundles != nil && *m.Retention.Bundles < 1 {
		errs = append(errs, fmt.Errorf("retention.bundles: %d must be at least 1; the retained host copy is the only backup left after an eject", *m.Retention.Bundles))
	}

	return errors.Join(errs...)
}

// instanceNamePattern is Incus's instance-name rule: the name becomes the
// container's hostname, so it has to be a DNS label.
var instanceNamePattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9-]*$`)

func validInstanceName(s string) error {
	if len(s) > 63 {
		return fmt.Errorf("%q is longer than 63 characters", s)
	}
	if !instanceNamePattern.MatchString(s) {
		return fmt.Errorf("%q must start with a letter and hold only letters, digits and hyphens", s)
	}
	if strings.HasSuffix(s, "-") {
		return fmt.Errorf("%q must not end with a hyphen", s)
	}
	return nil
}

// memoryUnits are Incus's size suffixes, longest first so suffix matching does
// not stop early on the bare "B".
var memoryUnits = []string{"KiB", "MiB", "GiB", "TiB", "PiB", "EiB", "kB", "MB", "GB", "TB", "PB", "EB", "B"}

// validMemory checks the shape of an Incus memory limit. Incus itself is the
// final authority on the value; this only catches typos before they reach it.
func validMemory(s string) error {
	if pct, ok := strings.CutSuffix(s, "%"); ok {
		n, err := strconv.Atoi(pct)
		if err != nil || n < 1 || n > 100 {
			return fmt.Errorf("%q is not a percentage between 1%% and 100%%", s)
		}
		return nil
	}

	digits := s
	for _, u := range memoryUnits {
		if rest, ok := strings.CutSuffix(s, u); ok {
			digits = rest
			break
		}
	}
	if n, err := strconv.ParseFloat(digits, 64); err != nil || n <= 0 {
		return fmt.Errorf("%q is not a size like 256MiB, 1GiB or 50%%", s)
	}
	return nil
}
