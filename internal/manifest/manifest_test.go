package manifest

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestLoadRepoManifest pins the parser to the canonical schema committed at the
// repo root. If conclave.yaml and this test disagree, one of them is wrong.
func TestLoadRepoManifest(t *testing.T) {
	m, err := Load(filepath.Join("..", "..", "conclave.yaml"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if m.Name != "notes" {
		t.Errorf("name = %q, want notes", m.Name)
	}
	if m.Version != "0.3.0" {
		t.Errorf("version = %q, want 0.3.0", m.Version)
	}
	if m.Expose.Port != 3000 {
		t.Errorf("expose.port = %d, want 3000", m.Expose.Port)
	}
	if m.Expose.Mode != ModeTailnet {
		t.Errorf("expose.mode = %q, want tailnet", m.Expose.Mode)
	}
	if m.State.Path != "/data" {
		t.Errorf("state.path = %q, want /data", m.State.Path)
	}
	if m.State.PreEject != "/app/scripts/pre-eject.sh" {
		t.Errorf("state.pre_eject = %q, want /app/scripts/pre-eject.sh", m.State.PreEject)
	}
	if m.Limits.Memory != "256MiB" {
		t.Errorf("limits.memory = %q, want 256MiB", m.Limits.Memory)
	}
	if m.Limits.CPU != 1 {
		t.Errorf("limits.cpu = %d, want 1", m.Limits.CPU)
	}
	if m.Lifecycle.Autostart == nil || !*m.Lifecycle.Autostart {
		t.Errorf("lifecycle.autostart = %v, want true", m.Lifecycle.Autostart)
	}
	if m.Lifecycle.OnCrash != "restart" {
		t.Errorf("lifecycle.on_crash = %q, want restart", m.Lifecycle.OnCrash)
	}
	if m.Retention.Bundles == nil {
		t.Fatal("retention.bundles is nil after Parse")
	}
	if *m.Retention.Bundles != 5 {
		t.Errorf("retention.bundles = %d, want 5", *m.Retention.Bundles)
	}
}

func TestParseAppliesRetentionDefault(t *testing.T) {
	m, err := Parse([]byte(`name: demo
expose:
  port: 3000
  mode: local
state:
  path: /data
`))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if m.Retention.Bundles == nil {
		t.Fatal("retention.bundles is nil; Parse should have defaulted it")
	}
	if *m.Retention.Bundles != DefaultRetentionBundles {
		t.Errorf("retention.bundles = %d, want %d", *m.Retention.Bundles, DefaultRetentionBundles)
	}
	// An absent autostart must stay absent so the runner can fall back to the
	// conclave profile rather than reading a zero value as an explicit false.
	if m.Lifecycle.Autostart != nil {
		t.Errorf("lifecycle.autostart = %v, want nil for an absent key", *m.Lifecycle.Autostart)
	}
}

func TestParseAccepts(t *testing.T) {
	tests := []struct {
		name string
		yaml string
	}{
		{"mode local", "name: a\nexpose:\n  port: 1\n  mode: local\nstate:\n  path: /data\n"},
		{"mode tailnet", "name: a\nexpose:\n  port: 1\n  mode: tailnet\nstate:\n  path: /data\n"},
		{"mode public", "name: a\nexpose:\n  port: 1\n  mode: public\nstate:\n  path: /data\n"},
		{"highest port", "name: a\nexpose:\n  port: 65535\n  mode: local\nstate:\n  path: /data\n"},
		{"hyphenated name", "name: my-app\nexpose:\n  port: 1\n  mode: local\nstate:\n  path: /data\n"},
		{"memory bare bytes", "name: a\nexpose:\n  port: 1\n  mode: local\nstate:\n  path: /data\nlimits:\n  memory: 268435456\n"},
		{"memory decimal unit", "name: a\nexpose:\n  port: 1\n  mode: local\nstate:\n  path: /data\nlimits:\n  memory: 512MB\n"},
		{"memory fractional", "name: a\nexpose:\n  port: 1\n  mode: local\nstate:\n  path: /data\nlimits:\n  memory: 1.5GiB\n"},
		{"memory percentage", "name: a\nexpose:\n  port: 1\n  mode: local\nstate:\n  path: /data\nlimits:\n  memory: 50%\n"},
		{"explicit autostart false", "name: a\nexpose:\n  port: 1\n  mode: local\nstate:\n  path: /data\nlifecycle:\n  autostart: false\n"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Parse([]byte(tt.yaml)); err != nil {
				t.Errorf("Parse: unexpected error: %v", err)
			}
		})
	}
}

// TestParseRejects covers one case per validation rule. The wanted substring is
// the field path, so a passing test also proves the error names the offender.
func TestParseRejects(t *testing.T) {
	tests := []struct {
		name string
		yaml string
		want string
	}{
		{
			"name absent",
			"expose:\n  port: 3000\n  mode: local\nstate:\n  path: /data\n",
			"name: required",
		},
		{
			"name starts with a digit",
			"name: 9lives\nexpose:\n  port: 3000\n  mode: local\nstate:\n  path: /data\n",
			"name:",
		},
		{
			"name ends with a hyphen",
			"name: demo-\nexpose:\n  port: 3000\n  mode: local\nstate:\n  path: /data\n",
			"must not end with a hyphen",
		},
		{
			"name holds an underscore",
			"name: my_app\nexpose:\n  port: 3000\n  mode: local\nstate:\n  path: /data\n",
			"name:",
		},
		{
			"name too long",
			"name: " + strings.Repeat("a", 64) + "\nexpose:\n  port: 3000\n  mode: local\nstate:\n  path: /data\n",
			"longer than 63 characters",
		},
		{
			"port absent",
			"name: demo\nexpose:\n  mode: local\nstate:\n  path: /data\n",
			"expose.port:",
		},
		{
			"port above range",
			"name: demo\nexpose:\n  port: 70000\n  mode: local\nstate:\n  path: /data\n",
			"expose.port:",
		},
		{
			"mode absent",
			"name: demo\nexpose:\n  port: 3000\nstate:\n  path: /data\n",
			"expose.mode: required",
		},
		{
			"mode unknown",
			"name: demo\nexpose:\n  port: 3000\n  mode: wan\nstate:\n  path: /data\n",
			"expose.mode:",
		},
		{
			"state path absent",
			"name: demo\nexpose:\n  port: 3000\n  mode: local\n",
			"state.path: required",
		},
		{
			"state path relative",
			"name: demo\nexpose:\n  port: 3000\n  mode: local\nstate:\n  path: data\n",
			"state.path:",
		},
		{
			"pre_eject relative",
			"name: demo\nexpose:\n  port: 3000\n  mode: local\nstate:\n  path: /data\n  pre_eject: scripts/pre-eject.sh\n",
			"state.pre_eject:",
		},
		{
			"memory unparseable",
			"name: demo\nexpose:\n  port: 3000\n  mode: local\nstate:\n  path: /data\nlimits:\n  memory: lots\n",
			"limits.memory:",
		},
		{
			"memory unit without a number",
			"name: demo\nexpose:\n  port: 3000\n  mode: local\nstate:\n  path: /data\nlimits:\n  memory: MiB\n",
			"limits.memory:",
		},
		{
			"cpu negative",
			"name: demo\nexpose:\n  port: 3000\n  mode: local\nstate:\n  path: /data\nlimits:\n  cpu: -1\n",
			"limits.cpu:",
		},
		{
			"retention explicitly zero",
			"name: demo\nexpose:\n  port: 3000\n  mode: local\nstate:\n  path: /data\nretention:\n  bundles: 0\n",
			"retention.bundles:",
		},
		{
			"unknown field",
			"name: demo\nexpose:\n  port: 3000\n  mode: local\nstate:\n  path: /data\ncolour: red\n",
			"colour",
		},
		{
			"not yaml at all",
			"\tname:\x00demo\n  - broken",
			"",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, err := Parse([]byte(tt.yaml))
			if err == nil {
				t.Fatalf("Parse accepted an invalid manifest: %+v", m)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %q does not mention %q", err, tt.want)
			}
		})
	}
}

// TestValidateReportsEveryProblem matters for usability: a manifest with three
// mistakes should take one round trip to fix, not three.
func TestValidateReportsEveryProblem(t *testing.T) {
	_, err := Parse([]byte("name: 9lives\nexpose:\n  port: 0\n  mode: wan\nstate:\n  path: data\n"))
	if err == nil {
		t.Fatal("Parse accepted an invalid manifest")
	}
	for _, want := range []string{"name:", "expose.port:", "expose.mode:", "state.path:"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %q", err, want)
		}
	}
}

func TestLoadMissingFile(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "absent.yaml")); err == nil {
		t.Fatal("Load succeeded on a missing file")
	}
}
