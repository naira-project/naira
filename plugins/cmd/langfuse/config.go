package main

import (
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const supportedSchemaVersion = 1

// defaultWindow is the lookback each project aggregates over when it declares
// no window of its own.
const defaultWindow = 24 * time.Hour

// minWindow guards against windows so short that a slow collect would report a
// mostly-empty bucket.
const minWindow = time.Minute

// idPattern keeps ids usable as node path segments and stable across syncs.
var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// maxIDLength bounds id fields. Ids become node paths, and clipping one would
// corrupt references, so oversized ids fail validation instead.
const maxIDLength = 100

type langfuseConfig struct {
	SchemaVersion int             `yaml:"schema_version"`
	Projects      []projectConfig `yaml:"projects"`

	line int
}

// projectConfig is one Langfuse project and the credentials to read it.
// Langfuse API keys (PublicKey and SecretKey) are created per project and can
// read only that project, so each project needs its own.
type projectConfig struct {
	ID         string `yaml:"id"`
	APIBaseURL string `yaml:"api_base_url"`
	// UIBaseURL is the base URL deep links are built from, for when the browser
	// cannot reach the API address the plugin uses. Defaults to APIBaseURL.
	UIBaseURL string          `yaml:"ui_base_url"`
	ProjectID string          `yaml:"project_id"`
	PublicKey string          `yaml:"public_key"`
	SecretKey string          `yaml:"secret_key"`
	Window    string          `yaml:"window"`
	ScoreName string          `yaml:"score_name"`
	Observes  []observesEntry `yaml:"observes"`

	// window is Window parsed into a duration, or defaultWindow when Window is
	// empty. Only set on a config returned by parseConfig.
	window time.Duration

	line int
}

// observesEntry names an observed node: a catalog node from which the plugin
// claims an observed_by relation to a metrics node of the project. Without a
// TraceName, that metrics node's metric properties are computed from all of
// the project's Langfuse traces, and every entry without a TraceName relates
// to that metrics node. With a TraceName, they are computed only from traces with that name.
type observesEntry struct {
	Kind string `yaml:"kind"`
	// Path is the node's catalog path. If it starts with [clusterIDPlaceholder],
	// e.g. "{cluster_id}/naira-deps/triage-agent", the plugin replaces that first
	// segment with the id of the cluster it runs in.
	Path      string `yaml:"path"`
	TraceName string `yaml:"trace_name"`

	line int
}

// clusterIDPlaceholder, as the first segment of an observesEntry's Path, stands
// for the cluster id: the UID of the kube-system namespace. A config cannot
// hold that id literally, because it changes whenever the cluster is recreated.
const clusterIDPlaceholder = "{cluster_id}"

// lineSetter records the line a config struct was decoded from,
// for validation errors.
type lineSetter interface{ setLine(line int) }

func (c *langfuseConfig) setLine(line int) { c.line = line }
func (p *projectConfig) setLine(line int)  { p.line = line }
func (o *observesEntry) setLine(line int)  { o.line = line }

// decodeStrict decodes a mapping node into target, an addressable struct,
// rejecting unknown and duplicate keys. Fields holding slices of structs are
// decoded item by item, each item with decodeStrict. Every error is built here
// from lines and keys only: the file holds secrets, and yaml.v3's own errors
// quote the offending value.
func decodeStrict(node *yaml.Node, target reflect.Value) error {
	node = resolveAlias(node)
	if node.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: expected a mapping, got %s", node.Line, node.ShortTag())
	}
	if setter, ok := target.Addr().Interface().(lineSetter); ok {
		setter.setLine(node.Line)
	}

	yamlFieldIdxs := fieldIndexesByYAMLTag(target.Type())
	seen := make(map[string]bool, len(yamlFieldIdxs))

	var errs []error
	for i := 0; i+1 < len(node.Content); i += 2 {
		key, value := node.Content[i], node.Content[i+1]

		index, ok := yamlFieldIdxs[key.Value]
		switch {
		case !ok:
			errs = append(errs, fmt.Errorf("line %d: unknown field %q", key.Line, key.Value))
			continue
		case seen[key.Value]:
			errs = append(errs, fmt.Errorf("line %d: duplicate field %q", key.Line, key.Value))
			continue
		}
		seen[key.Value] = true

		if err := decodeField(key, resolveAlias(value), target.Field(index)); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// decodeField decodes value into field, the struct field named by key.
func decodeField(key, value *yaml.Node, field reflect.Value) error {
	if field.Kind() != reflect.Slice || field.Type().Elem().Kind() != reflect.Struct {
		if err := value.Decode(field.Addr().Interface()); err != nil {
			// err is dropped, not wrapped: its message includes the value that
			// failed to decode, and that value may be a secret.
			return fmt.Errorf("line %d: field %q: invalid value", value.Line, key.Value)
		}
		return nil
	}

	// A null list stays nil, so validation can tell it from an empty one.
	if value.Tag == "!!null" {
		return nil
	}
	if value.Kind != yaml.SequenceNode {
		return fmt.Errorf("line %d: field %q: expected a list", value.Line, key.Value)
	}
	items := reflect.MakeSlice(field.Type(), len(value.Content), len(value.Content))
	var errs []error
	for i, item := range value.Content {
		if err := decodeStrict(item, items.Index(i)); err != nil {
			errs = append(errs, err)
		}
	}
	field.Set(items)
	return errors.Join(errs...)
}

func resolveAlias(node *yaml.Node) *yaml.Node {
	for node.Kind == yaml.AliasNode {
		node = node.Alias
	}
	return node
}

// fieldIndexesByYAMLTag maps each YAML key of struct type t, taken from the
// field's `yaml:"..."` tag, to the field's index in t. (For example, for
// [projectConfig], "api_base_url" maps to the index of APIBaseURL.) Unexported
// fields and fields tagged "-" are left out. Panics if two fields have the same
// key, a bug in t.
func fieldIndexesByYAMLTag(t reflect.Type) map[string]int {
	fields := make(map[string]int, t.NumField())
	for i := range t.NumField() {
		field := t.Field(i)
		if !field.IsExported() {
			continue
		}
		name, _, _ := strings.Cut(field.Tag.Get("yaml"), ",")
		if name == "-" {
			continue
		}
		if name == "" {
			name = strings.ToLower(field.Name)
		}
		if first, ok := fields[name]; ok {
			panic(fmt.Sprintf("%s: fields %s and %s have the same YAML key %q", t, t.Field(first).Name, field.Name, name))
		}
		fields[name] = i
	}
	return fields
}

// parseConfig unmarshals and validates the Langfuse YAML. It returns all
// decode errors, or, if decoding succeeds, all validation errors, not just the
// first. Error messages contain only lines and field names, never values from
// data: data holds secrets (each project's SecretKey).
func parseConfig(data []byte) (*langfuseConfig, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil, syntaxError(err)
	}
	if root.Kind != yaml.DocumentNode || len(root.Content) == 0 {
		return nil, errors.New("config file is empty or contains no YAML mapping")
	}

	var cfg langfuseConfig
	if err := decodeStrict(root.Content[0], reflect.ValueOf(&cfg).Elem()); err != nil {
		return nil, fmt.Errorf("parsing YAML: %w", err)
	}
	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("validating config: %w", err)
	}
	return &cfg, nil
}

// yamlErrorLine matches the line number yaml.v3 puts at the start of a
// syntax error, e.g. "yaml: line 3: did not find expected key".
var yamlErrorLine = regexp.MustCompile(`^yaml: line (\d+):`)

// syntaxError replaces a yaml.Unmarshal error with one that keeps only its
// line number. The rest is dropped, not audited: some yaml.v3 messages echo
// text from the input, e.g. an unknown anchor's name.
func syntaxError(err error) error {
	if m := yamlErrorLine.FindStringSubmatch(err.Error()); m != nil {
		return fmt.Errorf("parsing YAML: line %s: invalid syntax", m[1])
	}
	return errors.New("parsing YAML: invalid syntax")
}

func (c *langfuseConfig) validate() error {
	var errs []error
	report := func(line int, format string, args ...any) {
		errs = append(errs, fmt.Errorf("line %d: %s", line, fmt.Sprintf(format, args...)))
	}

	if c.SchemaVersion != supportedSchemaVersion {
		report(c.line, "schema_version: %d is not supported (expected %d)", c.SchemaVersion, supportedSchemaVersion)
	}

	// Required so a deliberately empty config ("projects: []") is distinct
	// from an accidentally deleted block, which would silently wipe every metrics node.
	// (It's very unlikely that someone would want to delete `projects` on purpose,
	// so let's make them be very explicit when they want that.)
	if c.Projects == nil {
		report(c.line, "projects: field is required (use [] to disable collection)")
	}

	// The errors below point at a "projects" or "observes" entry by its index and
	// line (e.g. "line 7: projects[1]"), never by a value such as its id: an
	// API key pasted into the wrong field would otherwise end up in the error.
	projectIDs := make(map[string]int, len(c.Projects))
	for i := range c.Projects {
		p := &c.Projects[i]

		if !idPattern.MatchString(p.ID) {
			report(p.line, "projects[%d]: field \"id\" must match %s", i, idPattern)
		}
		if len(p.ID) > maxIDLength {
			report(p.line, "projects[%d]: field \"id\" must be at most %d characters, got %d", i, maxIDLength, len(p.ID))
		}
		if first, ok := projectIDs[p.ID]; ok {
			report(p.line, "projects[%d]: field \"id\" duplicates projects[%d]", i, first)
		} else {
			projectIDs[p.ID] = i
		}

		for _, field := range []struct{ name, value string }{
			{"api_base_url", p.APIBaseURL},
			{"project_id", p.ProjectID},
			{"public_key", p.PublicKey},
			{"secret_key", p.SecretKey},
		} {
			if strings.TrimSpace(field.value) == "" {
				report(p.line, "projects[%d]: field %q must not be empty", i, field.name)
			}
		}

		for _, field := range []struct{ name, value string }{
			{"api_base_url", p.APIBaseURL},
			{"ui_base_url", p.UIBaseURL},
		} {
			if field.value == "" {
				continue
			}
			if parsed, err := url.Parse(field.value); err != nil || parsed.Scheme == "" || parsed.Host == "" {
				report(p.line, "projects[%d]: field %q must be an absolute URL, e.g. https://langfuse.example.com", i, field.name)
			}
		}

		if p.UIBaseURL == "" {
			p.UIBaseURL = p.APIBaseURL
		}

		p.window = defaultWindow
		if p.Window != "" {
			parsed, err := time.ParseDuration(p.Window)
			switch {
			case err != nil:
				report(p.line, "projects[%d]: field \"window\" is not a duration (e.g. 24h, 30m)", i)
			case parsed < minWindow:
				report(p.line, "projects[%d]: field \"window\" must be at least %s", i, minWindow)
			default:
				p.window = parsed
			}
		}

		type observesKey struct{ kind, path string }
		seen := make(map[observesKey]int, len(p.Observes))
		for j, o := range p.Observes {
			for _, field := range []struct{ name, value string }{
				{"kind", o.Kind},
				{"path", o.Path},
			} {
				if strings.TrimSpace(field.value) == "" {
					report(o.line, "projects[%d].observes[%d]: field %q must not be empty", i, j, field.name)
				}
			}
			// Each of these is a single segment of a node path or kind.
			for _, field := range []struct{ name, value string }{
				{"kind", o.Kind},
				{"trace_name", o.TraceName},
			} {
				if strings.Contains(field.value, "/") {
					report(o.line, "projects[%d].observes[%d]: field %q must not contain '/'", i, j, field.name)
				}
			}
			if o.Path != "" {
				for _, problem := range pathProblems(o.Path) {
					report(o.line, "projects[%d].observes[%d]: field \"path\" %s", i, j, problem)
				}
			}

			key := observesKey{o.Kind, o.Path}
			if first, ok := seen[key]; ok {
				report(o.line, "projects[%d].observes[%d]: duplicates observes[%d]", i, j, first)
			} else {
				seen[key] = j
			}
		}
	}

	return errors.Join(errs...)
}

// pathProblems describes what makes path an invalid observesEntry Path, if
// anything. The descriptions never quote the path: it may be a misplaced
// secret.
func pathProblems(path string) []string {
	var emptySegment, misplacedPlaceholder bool
	for i, segment := range strings.Split(path, "/") {
		switch {
		case segment == "":
			// Covers a leading or trailing '/' too.
			emptySegment = true
		case strings.Contains(segment, clusterIDPlaceholder) && (i > 0 || segment != clusterIDPlaceholder):
			misplacedPlaceholder = true
		}
	}

	var problems []string
	if emptySegment {
		problems = append(problems, "must not have empty segments")
	}
	if misplacedPlaceholder {
		problems = append(problems, fmt.Sprintf("may hold %s only as its whole first segment", clusterIDPlaceholder))
	}
	return problems
}

// needsClusterID reports whether any "observes" entry's path starts with
// [clusterIDPlaceholder]. c must be a config returned by [parseConfig], which
// allows the placeholder only as the whole first segment.
func (c *langfuseConfig) needsClusterID() bool {
	for _, p := range c.Projects {
		for _, o := range p.Observes {
			if strings.HasPrefix(o.Path, clusterIDPlaceholder) {
				return true
			}
		}
	}
	return false
}

// traceNames returns the distinct "trace_name" values of p's "observes"
// entries, in order of first appearance. An entry without a "trace_name"
// contributes "", a special value intended to represent all of the project's
// traces. A project with no "observes" entries returns [""], as if it had one
// entry without a "trace_name".
func (p *projectConfig) traceNames() []string {
	if len(p.Observes) == 0 {
		return []string{""}
	}

	seen := make(map[string]bool, len(p.Observes))
	result := make([]string, 0, len(p.Observes))
	for _, o := range p.Observes {
		if seen[o.TraceName] {
			continue
		}
		seen[o.TraceName] = true
		result = append(result, o.TraceName)
	}
	return result
}
