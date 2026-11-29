// Package manifest loads and checks svp.yaml.
package manifest

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Masterminds/semver/v3"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
	"golang.org/x/text/unicode/norm"
	"gopkg.in/yaml.v3"

	"github.com/AmrDab/structural-versioning-protocol/schemas"
)

// FileName is the manifest's name inside the governed root.
const FileName = "svp.yaml"

const (
	LockUnlocked = "unlocked"
	LockReadOnly = "read-only"
	LockApproval = "approval-required"

	Public      = "public"
	Private     = "private"
	Proprietary = "proprietary"

	ViewPublic = "public"
)

// Component is the foundation or one feature.
type Component struct {
	ID               string
	Version          string
	Path             string
	Lock             string
	Visibility       string
	License          string
	FoundationCompat string
	Owners           []string
	Interfaces       []string
	DependsOn        []string
	IsFoundation     bool
}

// Grant is a dated permission for one actor to modify one component.
type Grant struct {
	Component string `yaml:"component"`
	To        string `yaml:"to"`
	Expires   string `yaml:"expires"`
	Reason    string `yaml:"reason"`
}

// ActiveOn reports whether the grant is still valid on the given day (UTC, inclusive).
func (g Grant) ActiveOn(now time.Time) bool {
	return now.UTC().Format("2006-01-02") <= g.Expires
}

// Manifest is a parsed, normalised svp.yaml.
type Manifest struct {
	SVP             string
	View            string
	ProjectName     string
	ProjectVersion  string
	ProtocolOwners  []string
	Protected       []string
	PublicPaths     []string
	Foundation      *Component
	Features        map[string]*Component
	Grants          []Grant
	FeatureAddition string
	UnownedPaths    string
}

type rawComponent struct {
	ID               string   `yaml:"id"`
	Version          string   `yaml:"version"`
	Path             string   `yaml:"path"`
	Lock             string   `yaml:"lock"`
	Locked           *bool    `yaml:"locked"`
	Owners           []string `yaml:"owners"`
	Visibility       string   `yaml:"visibility"`
	License          string   `yaml:"license"`
	Interfaces       []string `yaml:"interfaces"`
	DependsOn        []string `yaml:"depends_on"`
	FoundationCompat string   `yaml:"foundation_compatibility"`
	Permissions      any      `yaml:"permissions"`
	Resources        any      `yaml:"resources"`
}

type rawManifest struct {
	SVP     string `yaml:"svp"`
	View    string `yaml:"view"`
	Project struct {
		Name    string `yaml:"name"`
		Version string `yaml:"version"`
	} `yaml:"project"`
	Protocol struct {
		Owners      []string `yaml:"owners"`
		Protected   []string `yaml:"protected"`
		PublicPaths []string `yaml:"public_paths"`
	} `yaml:"protocol"`
	Foundation rawComponent            `yaml:"foundation"`
	Features   map[string]rawComponent `yaml:"features"`
	Grants     []Grant                 `yaml:"grants"`
	Policies   map[string]string       `yaml:"policies"`
}

var (
	schemaOnce sync.Once
	schema     *jsonschema.Schema
	schemaErr  error
)

func compiledSchema() (*jsonschema.Schema, error) {
	schemaOnce.Do(func() {
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schemas.Manifest))
		if err != nil {
			schemaErr = err
			return
		}
		c := jsonschema.NewCompiler()
		if err := c.AddResource("svp.schema.json", doc); err != nil {
			schemaErr = err
			return
		}
		schema, schemaErr = c.Compile("svp.schema.json")
	})
	return schema, schemaErr
}

// jsonish converts YAML-decoded values into what the JSON Schema validator expects.
func jsonish(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			t[k] = jsonish(x)
		}
		return t
	case map[any]any:
		m := map[string]any{}
		for k, x := range t {
			m[fmt.Sprint(k)] = jsonish(x)
		}
		return m
	case []any:
		for i, x := range t {
			t[i] = jsonish(x)
		}
		return t
	case time.Time:
		return t.Format("2006-01-02")
	case int:
		return float64(t)
	case int64:
		return float64(t)
	case uint64:
		return float64(t)
	}
	return v
}

// Load reads and parses the manifest in root, returning the raw bytes too.
func Load(root string) (*Manifest, []byte, error) {
	data, err := os.ReadFile(filepath.Join(root, FileName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, fmt.Errorf("no %s in %s (run `svp init`)", FileName, root)
		}
		return nil, nil, err
	}
	m, err := Parse(data)
	return m, data, err
}

// Parse validates data against the schema and the structural rules.
func Parse(data []byte) (*Manifest, error) {
	var generic any
	if err := yaml.Unmarshal(data, &generic); err != nil {
		return nil, fmt.Errorf("svp.yaml is not valid YAML: %w", err)
	}
	if generic == nil {
		return nil, errors.New("svp.yaml is empty")
	}
	sch, err := compiledSchema()
	if err != nil {
		return nil, fmt.Errorf("internal schema error: %w", err)
	}
	if err := sch.Validate(jsonish(generic)); err != nil {
		return nil, fmt.Errorf("svp.yaml does not match the schema: %s", schemaMessage(err))
	}
	var raw rawManifest
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("svp.yaml: %w", err)
	}

	m := &Manifest{
		SVP:             raw.SVP,
		View:            raw.View,
		ProjectName:     raw.Project.Name,
		ProjectVersion:  raw.Project.Version,
		ProtocolOwners:  raw.Protocol.Owners,
		Protected:       raw.Protocol.Protected,
		PublicPaths:     raw.Protocol.PublicPaths,
		Features:        map[string]*Component{},
		Grants:          raw.Grants,
		FeatureAddition: "open",
		UnownedPaths:    "prohibited",
	}
	if v := raw.Policies["feature_addition"]; v != "" {
		m.FeatureAddition = v
	}
	if v := raw.Policies["unowned_paths"]; v != "" {
		m.UnownedPaths = v
	}
	if _, err := semver.StrictNewVersion(m.ProjectVersion); err != nil {
		return nil, fmt.Errorf("project.version %q is not a semantic version", m.ProjectVersion)
	}

	f, err := component(raw.Foundation.ID, raw.Foundation, true)
	if err != nil {
		return nil, err
	}
	m.Foundation = f
	for id, rc := range raw.Features {
		if id == f.ID {
			return nil, fmt.Errorf("feature %q has the same id as the foundation", id)
		}
		if id == "project" {
			return nil, errors.New(`"project" is reserved and cannot be a feature id`)
		}
		c, err := component(id, rc, false)
		if err != nil {
			return nil, err
		}
		m.Features[id] = c
	}

	comps := m.Components()
	for i, a := range comps {
		for _, b := range comps[i+1:] {
			// Compared case-insensitively: on Windows and macOS "Core" and "core" are one directory.
			if Under(Fold(a.Path), Fold(b.Path)) || Under(Fold(b.Path), Fold(a.Path)) {
				return nil, fmt.Errorf("components %q (%s) and %q (%s) have overlapping paths", a.ID, a.Path, b.ID, b.Path)
			}
		}
	}
	for _, c := range comps {
		for _, d := range c.DependsOn {
			if d == c.ID {
				return nil, fmt.Errorf("feature %q depends on itself", c.ID)
			}
			if _, ok := m.Features[d]; !ok {
				return nil, fmt.Errorf("feature %q depends on %q, which is not a registered feature", c.ID, d)
			}
		}
	}
	for _, g := range m.Grants {
		if m.Component(g.Component) == nil {
			return nil, fmt.Errorf("grant names unknown component %q", g.Component)
		}
		if _, err := time.Parse("2006-01-02", g.Expires); err != nil {
			return nil, fmt.Errorf("grant for %q has an invalid expiry date %q", g.Component, g.Expires)
		}
	}
	for _, g := range append(append([]string{}, m.Protected...), m.PublicPaths...) {
		if _, err := NormalizePath(strings.NewReplacer("*", "x", "?", "x", "[", "x", "]", "x", "{", "x", "}", "x").Replace(g)); err != nil {
			return nil, fmt.Errorf("protocol path pattern %q: %w", g, err)
		}
	}
	return m, nil
}

func schemaMessage(err error) string {
	var ve *jsonschema.ValidationError
	if !errors.As(err, &ve) {
		return err.Error()
	}
	var lines []string
	var walk func(e *jsonschema.ValidationError)
	walk = func(e *jsonschema.ValidationError) {
		if len(e.Causes) == 0 {
			loc := "/" + strings.Join(e.InstanceLocation, "/")
			lines = append(lines, fmt.Sprintf("%s: %s", loc, e.ErrorKind.LocalizedString(message.NewPrinter(language.English))))
			return
		}
		for _, c := range e.Causes {
			walk(c)
		}
	}
	walk(ve)
	sort.Strings(lines)
	return strings.Join(lines, "; ")
}

func component(id string, rc rawComponent, foundation bool) (*Component, error) {
	c := &Component{
		ID:               id,
		Version:          rc.Version,
		Lock:             rc.Lock,
		Visibility:       rc.Visibility,
		License:          rc.License,
		FoundationCompat: rc.FoundationCompat,
		Owners:           rc.Owners,
		DependsOn:        rc.DependsOn,
		IsFoundation:     foundation,
	}
	if _, err := semver.StrictNewVersion(c.Version); err != nil {
		return nil, fmt.Errorf("component %q: version %q is not a semantic version", id, c.Version)
	}
	p, err := NormalizePath(rc.Path)
	if err != nil {
		return nil, fmt.Errorf("component %q: path %q: %w", id, rc.Path, err)
	}
	c.Path = p
	if c.Lock == "" {
		c.Lock = LockUnlocked
		if rc.Locked != nil && *rc.Locked {
			c.Lock = LockReadOnly
		}
	} else if rc.Locked != nil {
		return nil, fmt.Errorf("component %q: set either lock or locked, not both", id)
	}
	if c.Visibility == "" {
		c.Visibility = Private
	}
	if c.License == "" {
		c.License = Proprietary
	}
	for _, ip := range rc.Interfaces {
		n, err := NormalizePath(ip)
		if err != nil {
			return nil, fmt.Errorf("component %q: interface path %q: %w", id, ip, err)
		}
		if !Under(n, c.Path) {
			return nil, fmt.Errorf("component %q: interface path %q is outside the component's path %q", id, ip, c.Path)
		}
		c.Interfaces = append(c.Interfaces, n)
	}
	if c.FoundationCompat != "" {
		if _, err := semver.NewConstraint(c.FoundationCompat); err != nil {
			return nil, fmt.Errorf("component %q: foundation_compatibility %q is not a valid range", id, c.FoundationCompat)
		}
	}
	return c, nil
}

// NormalizePath turns a manifest path into a clean root-relative forward-slash path.
func NormalizePath(p string) (string, error) {
	if strings.Contains(p, `\`) {
		return "", errors.New("use forward slashes")
	}
	if strings.HasPrefix(p, "/") || (len(p) > 1 && p[1] == ':') {
		return "", errors.New("must be relative to the manifest")
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return "", errors.New(`must not contain ".."`)
		}
	}
	c := path.Clean(p)
	if c == "." || c == "" {
		return "", errors.New("must not be the root itself")
	}
	for _, seg := range strings.Split(c, "/") {
		if strings.HasSuffix(seg, ".") || strings.HasSuffix(seg, " ") {
			return "", errors.New("path segments must not end with a dot or a space")
		}
	}
	return c, nil
}

// Fold maps a path to the form used to detect names that collide on case-insensitive or
// Unicode-normalising filesystems.
func Fold(p string) string {
	return strings.ToLower(norm.NFC.String(p))
}

// Under reports whether p is dir or inside dir.
func Under(p, dir string) bool {
	return p == dir || strings.HasPrefix(p, dir+"/")
}

// Components returns the foundation followed by the features in id order.
func (m *Manifest) Components() []*Component {
	out := []*Component{m.Foundation}
	ids := make([]string, 0, len(m.Features))
	for id := range m.Features {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		out = append(out, m.Features[id])
	}
	return out
}

// Component finds a component by id, or returns nil.
func (m *Manifest) Component(id string) *Component {
	if m.Foundation != nil && m.Foundation.ID == id {
		return m.Foundation
	}
	return m.Features[id]
}

// Owner returns the component that owns the path, or nil.
func (m *Manifest) Owner(p string) *Component {
	for _, c := range m.Components() {
		if Under(p, c.Path) {
			return c
		}
	}
	return nil
}

// IsInterface reports whether p lies inside one of c's interface paths.
func (m *Manifest) IsInterface(c *Component, p string) bool {
	for _, ip := range c.Interfaces {
		if Under(p, ip) {
			return true
		}
	}
	return false
}

// IsProtocolOwner reports whether actor may change the manifest and protected paths.
func (m *Manifest) IsProtocolOwner(actor string) bool {
	return actor != "" && contains(m.ProtocolOwners, actor)
}

// IsOwner reports whether actor is listed as an owner of c.
func (c *Component) IsOwner(actor string) bool {
	return actor != "" && contains(c.Owners, actor)
}

// HasGrant reports whether actor holds an unexpired grant for the component.
func (m *Manifest) HasGrant(componentID, actor string, now time.Time) bool {
	if actor == "" {
		return false
	}
	for _, g := range m.Grants {
		if g.Component == componentID && g.To == actor && g.ActiveOn(now) {
			return true
		}
	}
	return false
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
