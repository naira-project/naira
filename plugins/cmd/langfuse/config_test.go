package main

import (
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func sampleConfig(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("sample_config.yaml")
	require.NoError(t, err)
	return string(data)
}

const minimalConfig = `
schema_version: 1
projects:
  - id: demo
    api_base_url: https://langfuse.example.com
    project_id: cm0demo
    public_key: pk-lf-demo
    secret_key: sk-lf-demo
`

func TestParseConfigAcceptsSample(t *testing.T) {
	cfg, err := parseConfig([]byte(sampleConfig(t)))
	require.NoError(t, err)

	require.Len(t, cfg.Projects, 1)
	assert.Equal(t, "naira-demo", cfg.Projects[0].ID)
	assert.Equal(t, 24*time.Hour, cfg.Projects[0].window)
	// Two "observes" entries on the one project, each narrowed to its own
	// trace name.
	assert.Equal(t, []string{"triage-agent", "escalation-agent"}, cfg.Projects[0].traceNames())
}

func TestParseConfigDefaultsWindow(t *testing.T) {
	cfg, err := parseConfig([]byte(minimalConfig))
	require.NoError(t, err)

	assert.Equal(t, 24*time.Hour, cfg.Projects[0].window)
}

// The deep link is followed by a browser, which may not reach the address the
// plugin calls the API on.
func TestParseConfigDefaultsUIBaseURLToAPIBaseURL(t *testing.T) {
	cfg, err := parseConfig([]byte(minimalConfig))
	require.NoError(t, err)

	assert.Equal(t, "https://langfuse.example.com", cfg.Projects[0].UIBaseURL)
}

func TestParseConfigKeepsSeparateUIBaseURL(t *testing.T) {
	cfg, err := parseConfig([]byte(`
schema_version: 1
projects:
  - id: demo
    api_base_url: http://langfuse-web.langfuse.svc.cluster.local:3000
    ui_base_url: http://localhost:3000
    project_id: cm0demo
    public_key: pk-lf-demo
    secret_key: sk-lf-demo
`))
	require.NoError(t, err)

	project := cfg.Projects[0]
	assert.Equal(t, "http://langfuse-web.langfuse.svc.cluster.local:3000", project.APIBaseURL)
	assert.Equal(t, "http://localhost:3000", project.UIBaseURL)
	assert.Equal(t, "http://localhost:3000/project/cm0demo/traces", tracesURL(project))
}

func TestParseConfigAcceptsLiteralObservesPath(t *testing.T) {
	cfg, err := parseConfig([]byte(`
schema_version: 1
projects:
  - id: demo
    api_base_url: https://langfuse.example.com
    project_id: cm0demo
    public_key: pk-lf-demo
    secret_key: sk-lf-demo
    observes:
      - kind: application
        path: litellm/rag-assistant
`))
	require.NoError(t, err)
	assert.Equal(t, "litellm/rag-assistant", cfg.Projects[0].Observes[0].Path)
	assert.False(t, cfg.needsClusterID())
}

func TestParseConfigAcceptsExplicitlyEmptyProjects(t *testing.T) {
	cfg, err := parseConfig([]byte("schema_version: 1\nprojects: []\n"))
	require.NoError(t, err)
	assert.Empty(t, cfg.Projects)
}

// Every case is also checked for leaking "supersecret": the config holds API
// secrets, so no error may quote a value from it.
func TestParseConfigRejects(t *testing.T) {
	tests := []struct {
		name     string
		config   string
		wantErrs []string
	}{
		{
			name: "relative ui_base_url",
			config: `
schema_version: 1
projects:
  - id: demo
    api_base_url: https://langfuse.example.com
    ui_base_url: /langfuse
    project_id: cm0demo
    public_key: pk-lf-demo
    secret_key: sk-lf-demo
`,
			wantErrs: []string{`field "ui_base_url" must be an absolute URL`},
		},
		{
			name:     "empty file",
			config:   "",
			wantErrs: []string{"empty or contains no YAML mapping"},
		},
		{
			name:     "only spaces",
			config:   "  ",
			wantErrs: []string{"empty or contains no YAML mapping"},
		},
		{
			name:     "only a newline",
			config:   "\n",
			wantErrs: []string{"empty or contains no YAML mapping"},
		},
		{
			name:     "only a comment",
			config:   "# only a comment\n",
			wantErrs: []string{"empty or contains no YAML mapping"},
		},
		{
			name: "unknown field",
			config: `
schema_version: 1
projects:
  - id: demo
    api_base_url: https://langfuse.example.com
    project_id: cm0demo
    public_key: pk-lf-demo
    secret_key: sk-lf-demo
    windwo: 24h
`,
			wantErrs: []string{`unknown field "windwo"`},
		},
		{
			name: "duplicate field",
			config: `
schema_version: 1
projects:
  - id: demo
    api_base_url: https://langfuse.example.com
    project_id: cm0demo
    public_key: pk-lf-demo
    secret_key: sk-lf-demo
    secret_key: sk-lf-other
`,
			wantErrs: []string{`line 9: duplicate field "secret_key"`},
		},
		{
			name:     "missing projects key",
			config:   "schema_version: 1\n",
			wantErrs: []string{"projects: field is required"},
		},
		{
			name:     "null projects",
			config:   "schema_version: 1\nprojects:\n",
			wantErrs: []string{"projects: field is required"},
		},
		{
			name:     "projects not a list",
			config:   "schema_version: 1\nprojects: sk-lf-supersecret\n",
			wantErrs: []string{`line 2: field "projects": expected a list`},
		},
		{
			name:     "project not a mapping",
			config:   "schema_version: 1\nprojects:\n  - sk-lf-supersecret\n",
			wantErrs: []string{"line 3: expected a mapping, got !!str"},
		},
		{
			name:     "unsupported schema version",
			config:   "schema_version: 2\nprojects: []\n",
			wantErrs: []string{"schema_version: 2 is not supported"},
		},
		{
			name: "every validation error at once",
			config: `
schema_version: 1
projects:
  - id: Bad_ID
    api_base_url: not-a-url
    project_id: ""
    public_key: pk-lf-demo
    secret_key: sk-lf-demo
    window: yesterday
`,
			wantErrs: []string{
				`field "id" must match`,
				`field "api_base_url" must be an absolute URL`,
				`field "project_id" must not be empty`,
				`field "window" is not a duration`,
			},
		},
		{
			name: "validation errors beside secrets",
			config: `
schema_version: 1
projects:
  - id: demo
    api_base_url: not-a-url
    project_id: cm0demo
    public_key: pk-lf-supersecret
    secret_key: sk-lf-supersecret
    window: yesterday
`,
			wantErrs: []string{`field "api_base_url" must be an absolute URL`},
		},
		{
			// A key pasted into a field that validation reports on.
			name: "secrets in validated fields",
			config: `
schema_version: 1
projects:
  - id: sk-lf-supersecret
    api_base_url: not-a-url
    project_id: cm0demo
    public_key: pk-lf-demo
    secret_key: ""
    window: yesterday
    observes:
      - kind: sk-lf-supersecret
        path: sk-lf-supersecret//sk-lf-supersecret
      - kind: sk-lf-supersecret
        path: sk-lf-supersecret//sk-lf-supersecret
  - id: sk-lf-supersecret
    api_base_url: https://langfuse.example.com
    project_id: cm0demo
    public_key: pk-lf-demo
    secret_key: sk-lf-demo
`,
			wantErrs: []string{
				`projects[0]: field "api_base_url" must be an absolute URL`,
				`projects[0]: field "secret_key" must not be empty`,
				`projects[0]: field "window" is not a duration`,
				`projects[0].observes[0]: field "path" must not have empty segments`,
				`projects[0].observes[1]: duplicates observes[0]`,
				`projects[1]: field "id" duplicates projects[0]`,
			},
		},
		{
			// yaml.v3 quotes the scalar when a tag does not fit it.
			name: "mistagged secrets",
			config: `
schema_version: 1
projects:
  - id: demo
    api_base_url: https://langfuse.example.com
    project_id: cm0demo
    public_key: !!float pk-lf-supersecret
    secret_key: !!int sk-lf-supersecret
`,
			wantErrs: []string{
				`line 7: field "public_key": invalid value`,
				`line 8: field "secret_key": invalid value`,
			},
		},
		{
			name: "decode errors of every project",
			config: `
schema_version: 1
projects:
  - id: demo
    windwo: 24h
  - id: other
    observes:
      - kind: deployment
        nmae: agent
`,
			wantErrs: []string{
				`line 5: unknown field "windwo"`,
				`line 9: unknown field "nmae"`,
			},
		},
		{
			name: "duplicate project id",
			config: `
schema_version: 1
projects:
  - id: demo
    api_base_url: https://langfuse.example.com
    project_id: cm0demo
    public_key: pk-lf-demo
    secret_key: sk-lf-demo
  - id: demo
    api_base_url: https://langfuse.example.com
    project_id: cm0other
    public_key: pk-lf-other
    secret_key: sk-lf-other
`,
			wantErrs: []string{`projects[1]: field "id" duplicates projects[0]`},
		},
		{
			name: "window below minimum",
			config: `
schema_version: 1
projects:
  - id: demo
    api_base_url: https://langfuse.example.com
    project_id: cm0demo
    public_key: pk-lf-demo
    secret_key: sk-lf-demo
    window: 1s
`,
			wantErrs: []string{`field "window" must be at least`},
		},
		{
			name: "separators in kind and trace_name",
			config: `
schema_version: 1
projects:
  - id: demo
    api_base_url: https://langfuse.example.com
    project_id: cm0demo
    public_key: pk-lf-demo
    secret_key: sk-lf-demo
    observes:
      - kind: deployment/v1
        path: litellm/app
        trace_name: a/b
`,
			wantErrs: []string{
				`field "kind" must not contain '/'`,
				`field "trace_name" must not contain '/'`,
			},
		},
		{
			name: "missing path",
			config: `
schema_version: 1
projects:
  - id: demo
    api_base_url: https://langfuse.example.com
    project_id: cm0demo
    public_key: pk-lf-demo
    secret_key: sk-lf-demo
    observes:
      - kind: deployment
`,
			wantErrs: []string{`projects[0].observes[0]: field "path" must not be empty`},
		},
		{
			name: "empty path segments",
			config: `
schema_version: 1
projects:
  - id: demo
    api_base_url: https://langfuse.example.com
    project_id: cm0demo
    public_key: pk-lf-demo
    secret_key: sk-lf-demo
    observes:
      - kind: application
        path: /litellm/app
      - kind: application
        path: litellm/app/
      - kind: application
        path: litellm//app
`,
			wantErrs: []string{
				`projects[0].observes[0]: field "path" must not have empty segments`,
				`projects[0].observes[1]: field "path" must not have empty segments`,
				`projects[0].observes[2]: field "path" must not have empty segments`,
			},
		},
		{
			name: "misplaced cluster id placeholder",
			config: `
schema_version: 1
projects:
  - id: demo
    api_base_url: https://langfuse.example.com
    project_id: cm0demo
    public_key: pk-lf-demo
    secret_key: sk-lf-demo
    observes:
      - kind: deployment
        path: naira-deps/{cluster_id}/agent
      - kind: deployment
        path: "{cluster_id}-x/naira-deps/agent"
`,
			wantErrs: []string{
				`projects[0].observes[0]: field "path" may hold {cluster_id} only as its whole first segment`,
				`projects[0].observes[1]: field "path" may hold {cluster_id} only as its whole first segment`,
			},
		},
		{
			// YAML reads a value starting with '{' as a map.
			name: "unquoted cluster id placeholder",
			config: `
schema_version: 1
projects:
  - id: demo
    api_base_url: https://langfuse.example.com
    project_id: cm0demo
    public_key: pk-lf-demo
    secret_key: sk-lf-demo
    observes:
      - kind: deployment
        path: {cluster_id}
`,
			wantErrs: []string{`line 11: field "path": invalid value`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseConfig([]byte(tt.config))
			require.Error(t, err)

			message := err.Error()
			assert.NotContains(t, message, "supersecret")
			for _, want := range tt.wantErrs {
				assert.Contains(t, message, want)
			}
		})
	}
}

func TestTraceNames(t *testing.T) {
	tests := []struct {
		name   string
		config string
		want   []string
	}{
		{
			// A project without "observes" entries should surface an unattached
			// metrics node, not silently collect nothing.
			name:   "no observes entries",
			config: minimalConfig,
			want:   []string{""},
		},
		{
			name: "distinct and in order",
			config: `
schema_version: 1
projects:
  - id: demo
    api_base_url: https://langfuse.example.com
    project_id: cm0demo
    public_key: pk-lf-demo
    secret_key: sk-lf-demo
    observes:
      - kind: deployment
        path: litellm/first
        trace_name: agent
      - kind: deployment
        path: litellm/second
        trace_name: agent
      - kind: deployment
        path: litellm/third
`,
			want: []string{"agent", ""},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := parseConfig([]byte(tt.config))
			require.NoError(t, err)

			assert.Equal(t, tt.want, cfg.Projects[0].traceNames())
		})
	}
}

func TestFieldIndexesByYAMLTag(t *testing.T) {
	type sample struct {
		Plain       string `yaml:"plain"`
		WithOptions string `yaml:"with_options,omitempty"`
		Untagged    string
		OptionsOnly string `yaml:",omitempty"`
		Skipped     string `yaml:"-"`
		unexported  string `yaml:"unexported"`
	}

	assert.Equal(t, map[string]int{
		"plain":        0,
		"with_options": 1,
		"untagged":     2,
		"optionsonly":  3,
	}, fieldIndexesByYAMLTag(reflect.TypeFor[sample]()))
}

func TestFieldIndexesByYAMLTagOnConfigType(t *testing.T) {
	typ := reflect.TypeFor[projectConfig]()
	field, ok := typ.FieldByName("APIBaseURL")
	require.True(t, ok)

	indexes := fieldIndexesByYAMLTag(typ)
	assert.Equal(t, field.Index[0], indexes["api_base_url"])
	assert.NotContains(t, indexes, "line")
}

func TestFieldIndexesByYAMLTagPanicsOnDuplicateKey(t *testing.T) {
	type sample struct {
		Name    string `yaml:"name"`
		Renamed string `yaml:"name"`
	}

	assert.PanicsWithValue(t,
		`main.sample: fields Name and Renamed have the same YAML key "name"`,
		func() { fieldIndexesByYAMLTag(reflect.TypeFor[sample]()) })
}

func TestParseConfigSyntaxErrorKeepsOnlyTheLine(t *testing.T) {
	_, err := parseConfig([]byte("schema_version: 1\nprojects: [\n"))
	require.Error(t, err)
	assert.Regexp(t, `^parsing YAML: line \d+: invalid syntax$`, err.Error())
}

// yaml.v3 names an unknown anchor in its error, and the name is input text.
func TestParseConfigSyntaxErrorsDoNotLeakSecrets(t *testing.T) {
	data := []byte("schema_version: 1\nprojects: *sk-lf-supersecret\n")
	var node yaml.Node
	require.ErrorContains(t, yaml.Unmarshal(data, &node), "supersecret")

	_, err := parseConfig(data)
	assert.EqualError(t, err, "parsing YAML: invalid syntax")
}
