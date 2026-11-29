package manifest

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/Masterminds/semver/v3"
	"gopkg.in/yaml.v3"
)

// The edit functions work on the YAML node tree so comments and key order survive.

// blankMarker stands in for an empty line while the YAML library, which drops them, has the document.
const blankMarker = "#__svp_blank_line__"

func decode(data []byte) (*yaml.Node, *yaml.Node, error) {
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) == "" && i != len(lines)-1 {
			lines[i] = blankMarker
		}
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(strings.Join(lines, "\n")), &doc); err != nil {
		return nil, nil, err
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, nil, fmt.Errorf("svp.yaml must be a mapping")
	}
	return &doc, doc.Content[0], nil
}

func encode(doc *yaml.Node) ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	lines := strings.Split(buf.String(), "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) == blankMarker {
			lines[i] = ""
		}
	}
	out := []byte(strings.Join(lines, "\n"))
	if _, err := Parse(out); err != nil {
		return nil, fmt.Errorf("the edit would make svp.yaml invalid: %w", err)
	}
	return out, nil
}

// replaceScalar swaps one scalar's text in place, leaving every other byte of the file alone.
// ok is false when the node cannot be located exactly, and the caller re-encodes instead.
func replaceScalar(data []byte, n *yaml.Node, text string) ([]byte, bool) {
	if n == nil || n.Kind != yaml.ScalarNode || n.Line < 1 || n.Column < 1 {
		return nil, false
	}
	lines := strings.SplitAfter(string(data), "\n")
	if n.Line > len(lines) {
		return nil, false
	}
	line := lines[n.Line-1]
	start := n.Column - 1
	var old string
	switch n.Style {
	case yaml.DoubleQuotedStyle:
		old = `"` + n.Value + `"`
	case yaml.SingleQuotedStyle:
		old = "'" + n.Value + "'"
	case 0:
		old = n.Value
	default:
		return nil, false
	}
	if start > len(line) || !strings.HasPrefix(line[start:], old) {
		return nil, false
	}
	lines[n.Line-1] = line[:start] + text + line[start+len(old):]
	out := []byte(strings.Join(lines, ""))
	if _, err := Parse(out); err != nil {
		return nil, false
	}
	return out, true
}

func get(m *yaml.Node, key string) *yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

func scalar(v string, quoted bool) *yaml.Node {
	n := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v}
	if quoted {
		n.Style = yaml.DoubleQuotedStyle
	}
	return n
}

func set(m *yaml.Node, key string, value *yaml.Node) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content[i+1] = value
			return
		}
	}
	m.Content = append(m.Content, scalar(key, false), value)
}

func remove(m *yaml.Node, key string) bool {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content = append(m.Content[:i], m.Content[i+2:]...)
			return true
		}
	}
	return false
}

func list(items []string) *yaml.Node {
	n := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Style: yaml.FlowStyle}
	for _, s := range items {
		n.Content = append(n.Content, scalar(s, false))
	}
	return n
}

// componentNode finds the mapping for a component id ("project" included).
func componentNode(root *yaml.Node, id string) (*yaml.Node, error) {
	if id == "project" {
		if n := get(root, "project"); n != nil {
			return n, nil
		}
	}
	if f := get(root, "foundation"); f != nil {
		if idn := get(f, "id"); idn != nil && idn.Value == id {
			return f, nil
		}
	}
	if n := get(get(root, "features"), id); n != nil {
		return n, nil
	}
	return nil, fmt.Errorf("no component with id %q", id)
}

// SetVersion sets the version of one component, or of the project when id is "project".
func SetVersion(data []byte, id, version string) ([]byte, error) {
	if _, err := semver.StrictNewVersion(version); err != nil {
		return nil, fmt.Errorf("%q is not a semantic version", version)
	}
	doc, root, err := decode(data)
	if err != nil {
		return nil, err
	}
	n, err := componentNode(root, id)
	if err != nil {
		return nil, err
	}
	// Positions in the node tree refer to the text decode saw, which has the same line count.
	if out, ok := replaceScalar(data, get(n, "version"), `"`+version+`"`); ok {
		return out, nil
	}
	set(n, "version", scalar(version, true))
	return encode(doc)
}

// CurrentVersion reads the version of one component, or of the project.
func CurrentVersion(data []byte, id string) (string, error) {
	_, root, err := decode(data)
	if err != nil {
		return "", err
	}
	n, err := componentNode(root, id)
	if err != nil {
		return "", err
	}
	v := get(n, "version")
	if v == nil {
		return "", fmt.Errorf("%q has no version", id)
	}
	return v.Value, nil
}

// BumpVersion increments one part of a semantic version.
func BumpVersion(v, part string) (string, error) {
	sv, err := semver.StrictNewVersion(v)
	if err != nil {
		return "", fmt.Errorf("%q is not a semantic version", v)
	}
	var next semver.Version
	switch part {
	case "major":
		next = sv.IncMajor()
	case "minor":
		next = sv.IncMinor()
	case "patch":
		next = sv.IncPatch()
	default:
		return "", fmt.Errorf("unknown version part %q (use major, minor or patch)", part)
	}
	return next.String(), nil
}

// SetLock sets a component's lock mode.
func SetLock(data []byte, id, mode string) ([]byte, error) {
	if mode != LockUnlocked && mode != LockReadOnly && mode != LockApproval {
		return nil, fmt.Errorf("unknown lock mode %q", mode)
	}
	doc, root, err := decode(data)
	if err != nil {
		return nil, err
	}
	if id == "project" {
		return nil, fmt.Errorf("the project is not a component and cannot be locked")
	}
	n, err := componentNode(root, id)
	if err != nil {
		return nil, err
	}
	if get(n, "locked") == nil {
		if out, ok := replaceScalar(data, get(n, "lock"), mode); ok {
			return out, nil
		}
	}
	remove(n, "locked")
	set(n, "lock", scalar(mode, false))
	return encode(doc)
}

// AddGrant appends a grant.
func AddGrant(data []byte, g Grant) ([]byte, error) {
	doc, root, err := decode(data)
	if err != nil {
		return nil, err
	}
	entry := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	set(entry, "component", scalar(g.Component, false))
	set(entry, "to", scalar(g.To, false))
	set(entry, "expires", scalar(g.Expires, true))
	set(entry, "reason", scalar(g.Reason, true))
	grants := get(root, "grants")
	if grants == nil || grants.Kind != yaml.SequenceNode {
		grants = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		set(root, "grants", grants)
	}
	grants.Style = 0
	grants.Content = append(grants.Content, entry)
	return encode(doc)
}

// AddFeature registers a new feature.
func AddFeature(data []byte, c Component) ([]byte, error) {
	doc, root, err := decode(data)
	if err != nil {
		return nil, err
	}
	if _, err := componentNode(root, c.ID); err == nil {
		return nil, fmt.Errorf("a component with id %q already exists", c.ID)
	}
	entry := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	set(entry, "version", scalar(c.Version, true))
	set(entry, "path", scalar(c.Path, false))
	if c.FoundationCompat != "" {
		set(entry, "foundation_compatibility", scalar(c.FoundationCompat, true))
	}
	set(entry, "lock", scalar(c.Lock, false))
	if len(c.Owners) > 0 {
		set(entry, "owners", list(c.Owners))
	}
	set(entry, "visibility", scalar(c.Visibility, false))
	set(entry, "license", scalar(c.License, false))
	set(entry, "interfaces", list(nil))
	set(entry, "depends_on", list(nil))
	features := get(root, "features")
	if features == nil || features.Kind != yaml.MappingNode {
		features = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		set(root, "features", features)
	}
	features.Style = 0
	set(features, c.ID, entry)
	return encode(doc)
}

// RemoveFeature unregisters a feature and drops grants that name it.
func RemoveFeature(data []byte, id string) ([]byte, error) {
	doc, root, err := decode(data)
	if err != nil {
		return nil, err
	}
	if !remove(get(root, "features"), id) {
		return nil, fmt.Errorf("no feature with id %q", id)
	}
	if grants := get(root, "grants"); grants != nil && grants.Kind == yaml.SequenceNode {
		kept := grants.Content[:0]
		for _, g := range grants.Content {
			if c := get(g, "component"); c == nil || c.Value != id {
				kept = append(kept, g)
			}
		}
		grants.Content = kept
	}
	return encode(doc)
}

// PublicView rewrites a manifest for the exported public tree: it is marked `view: public`,
// private components keep only what a contributor needs to build against them, and private
// features that publish no interfaces disappear.
func PublicView(data []byte) ([]byte, error) {
	m, err := Parse(data)
	if err != nil {
		return nil, err
	}
	if m.View == ViewPublic {
		return nil, fmt.Errorf("this is already a public view")
	}
	doc, root, err := decode(data)
	if err != nil {
		return nil, err
	}
	// view: public goes right after the protocol version.
	remove(root, "view")
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "svp" {
			rest := append([]*yaml.Node{scalar("view", false), scalar(ViewPublic, false)}, root.Content[i+2:]...)
			root.Content = append(root.Content[:i+2:i+2], rest...)
			break
		}
	}
	dropped := map[string]bool{}
	private := map[string]bool{}
	// Comments written next to a private component may describe it, so they are withheld too.
	// Blank-line markers are comments as well and are kept.
	var uncomment func(n *yaml.Node)
	uncomment = func(n *yaml.Node) {
		clean := func(c string) string {
			var kept []string
			for _, l := range strings.Split(c, "\n") {
				if strings.TrimSpace(l) == blankMarker {
					kept = append(kept, l)
				}
			}
			return strings.Join(kept, "\n")
		}
		n.HeadComment, n.LineComment, n.FootComment = clean(n.HeadComment), "", clean(n.FootComment)
		for _, c := range n.Content {
			uncomment(c)
		}
	}
	keyOf := func(m *yaml.Node, key string) *yaml.Node {
		for i := 0; m != nil && i+1 < len(m.Content); i += 2 {
			if m.Content[i].Value == key {
				return m.Content[i]
			}
		}
		return nil
	}
	// Comments are removed everywhere, not only next to private components: the YAML library
	// attaches a comment to the node that follows it, so one written after a private block
	// would otherwise travel with its public neighbour.
	uncomment(doc)
	strip := func(n *yaml.Node, keep ...string) {
		uncomment(n)
		allowed := map[string]bool{}
		for _, k := range keep {
			allowed[k] = true
		}
		kept := n.Content[:0]
		for i := 0; i+1 < len(n.Content); i += 2 {
			if allowed[n.Content[i].Value] {
				kept = append(kept, n.Content[i], n.Content[i+1])
			}
		}
		n.Content = kept
		set(n, "visibility", scalar(Private, false))
		set(n, "license", scalar(Proprietary, false))
	}
	if m.Foundation.Visibility == Private {
		private[m.Foundation.ID] = true
		uncomment(keyOf(root, "foundation"))
		strip(get(root, "foundation"), "id", "version", "path", "interfaces")
	}
	features := get(root, "features")
	for id, c := range m.Features {
		if c.Visibility != Private {
			continue
		}
		private[id] = true
		if len(c.Interfaces) == 0 {
			dropped[id] = true
			remove(features, id)
			continue
		}
		uncomment(keyOf(features, id))
		strip(get(features, id), "version", "path", "interfaces", "foundation_compatibility")
	}
	if features != nil {
		for i := 1; i < len(features.Content); i += 2 {
			if d := get(features.Content[i], "depends_on"); d != nil && d.Kind == yaml.SequenceNode {
				kept := d.Content[:0]
				for _, x := range d.Content {
					if !dropped[x.Value] {
						kept = append(kept, x)
					}
				}
				d.Content = kept
			}
		}
	}
	if grants := get(root, "grants"); grants != nil && grants.Kind == yaml.SequenceNode {
		kept := grants.Content[:0]
		for _, g := range grants.Content {
			if c := get(g, "component"); c != nil && !private[c.Value] {
				kept = append(kept, g)
			}
		}
		grants.Content = kept
		if len(kept) == 0 {
			grants.Style = yaml.FlowStyle
		}
	}
	return encode(doc)
}
