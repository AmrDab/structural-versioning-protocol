package manifest

import (
	"strings"
	"testing"
	"time"
)

const base = `svp: "0.1.0"
project:
  name: demo
  version: "1.0.0"
protocol:
  owners: [alice]
  protected: ["README.md"]
foundation:
  id: core
  version: "1.0.0"
  path: ./core
  locked: true
  owners: [alice]
  interfaces: [core/interfaces]
  depends_on: []
features:
  greeting:
    version: "1.0.0"
    path: features/greeting/
    foundation_compatibility: ">=1.0.0 <2.0.0"
    visibility: public
    license: MIT
    permissions:
      network: ["api.example.com"]
    resources:
      memory_mb: 256
  clock:
    version: "1.2.0"
    path: features/clock
    lock: approval-required
    owners: [bob]
    depends_on: [greeting]
grants:
  - component: core
    to: bob
    expires: 2026-12-31
    reason: "storage interface"
policies:
  foundation_independence: required
  feature_addition: owner-approval
`

func TestParseValid(t *testing.T) {
	m, err := Parse([]byte(base))
	if err != nil {
		t.Fatal(err)
	}
	if m.Foundation.Path != "core" || m.Features["greeting"].Path != "features/greeting" {
		t.Errorf("paths not normalised: %q %q", m.Foundation.Path, m.Features["greeting"].Path)
	}
	if m.Foundation.Lock != LockReadOnly {
		t.Errorf("locked: true should mean read-only, got %q", m.Foundation.Lock)
	}
	g := m.Features["greeting"]
	if g.Lock != LockUnlocked || g.Visibility != Public || g.License != "MIT" {
		t.Errorf("greeting: %+v", g)
	}
	c := m.Features["clock"]
	if c.Visibility != Private || c.License != Proprietary {
		t.Errorf("defaults: %+v", c)
	}
	if m.FeatureAddition != "owner-approval" || m.UnownedPaths != "prohibited" {
		t.Errorf("policies: %q %q", m.FeatureAddition, m.UnownedPaths)
	}
	if got := m.Components(); len(got) != 3 || got[0].ID != "core" || got[1].ID != "clock" || got[2].ID != "greeting" {
		t.Errorf("component order wrong")
	}
	if o := m.Owner("core/runtime/a.ts"); o == nil || o.ID != "core" {
		t.Errorf("owner of core file: %v", o)
	}
	if m.Owner("README.md") != nil || m.Owner("corex/a.ts") != nil {
		t.Errorf("unowned paths must have no owner")
	}
	if !m.IsInterface(m.Foundation, "core/interfaces/feature.ts") || m.IsInterface(m.Foundation, "core/runtime/x.ts") {
		t.Errorf("IsInterface wrong")
	}
	if !m.IsProtocolOwner("alice") || m.IsProtocolOwner("bob") || m.IsProtocolOwner("") {
		t.Errorf("IsProtocolOwner wrong")
	}
	day := func(s string) time.Time { d, _ := time.Parse("2006-01-02", s); return d }
	if !m.HasGrant("core", "bob", day("2026-12-31")) || m.HasGrant("core", "bob", day("2027-01-01")) || m.HasGrant("core", "alice", day("2026-01-01")) {
		t.Errorf("grant expiry wrong")
	}
}

func TestParseDefaultsFeatureAdditionOpen(t *testing.T) {
	m, err := Parse([]byte(strings.Replace(base, "  feature_addition: owner-approval\n", "", 1)))
	if err != nil {
		t.Fatal(err)
	}
	if m.FeatureAddition != "open" {
		t.Errorf("got %q", m.FeatureAddition)
	}
}

func TestParseRejects(t *testing.T) {
	cases := map[string][2]string{
		"absolute path":        {"path: ./core", "path: /core"},
		"dotdot":               {"path: ./core", "path: ../core"},
		"root path":            {"path: ./core", "path: ./"},
		"overlap":              {"path: features/clock", "path: features/greeting/sub"},
		"bad id":               {"  clock:", "  Clock_1:"},
		"unknown key":          {"    lock: approval-required", "    lock: approval-required\n    colour: red"},
		"fixed policy":         {"foundation_independence: required", "foundation_independence: optional"},
		"interface outside":    {"interfaces: [core/interfaces]", "interfaces: [features/greeting]"},
		"missing dependency":   {"depends_on: [greeting]", "depends_on: [nope]"},
		"bad version":          {`version: "1.2.0"`, `version: "banana"`},
		"bad lock":             {"lock: approval-required", "lock: frozen"},
		"bad range":            {`">=1.0.0 <2.0.0"`, `"not a range"`},
		"grant unknown":        {"- component: core", "- component: nope"},
		"foundation depends":   {"depends_on: []", "depends_on: [greeting]"},
		"backslash path":       {"path: features/clock", `path: features\clock`},
		"reserved id":          {"  clock:", "  project:"},
		"case-variant overlap": {"path: features/clock", "path: Core/shadow"},
		"trailing dot":         {"path: features/clock", "path: features/clock."},
		"foundation id reused": {"  clock:", "  core:"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if !strings.Contains(base, c[0]) {
				t.Fatalf("fixture does not contain %q", c[0])
			}
			if _, err := Parse([]byte(strings.Replace(base, c[0], c[1], 1))); err == nil {
				t.Errorf("expected an error")
			}
		})
	}
	if _, err := Parse([]byte("")); err == nil {
		t.Errorf("empty manifest must fail")
	}
	if _, err := Parse([]byte(": : :")); err == nil {
		t.Errorf("invalid YAML must fail")
	}
}
