package manifest

import (
	"reflect"
	"strings"
	"testing"
)

const editable = `# top comment
svp: "0.1.0"
project:
  name: demo
  version: "1.0.0"
foundation:
  id: core
  version: "1.0.0" # foundation version
  path: core
  locked: true
features:
  greeting:
    version: "1.0.0"
    path: features/greeting
  clock:
    version: "1.2.3"
    path: features/clock
grants: []
`

func mustParse(t *testing.T, data []byte) *Manifest {
	t.Helper()
	m, err := Parse(data)
	if err != nil {
		t.Fatalf("%v\n%s", err, data)
	}
	return m
}

func TestSetVersionTouchesOnlyTarget(t *testing.T) {
	before := mustParse(t, []byte(editable))
	out, err := SetVersion([]byte(editable), "clock", "1.2.4")
	if err != nil {
		t.Fatal(err)
	}
	after := mustParse(t, out)
	if after.Features["clock"].Version != "1.2.4" {
		t.Errorf("clock version %q", after.Features["clock"].Version)
	}
	after.Features["clock"].Version = "1.2.3"
	if !reflect.DeepEqual(before, after) {
		t.Errorf("something other than clock's version changed")
	}
	for _, want := range []string{"# top comment", "# foundation version"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("comment %q lost:\n%s", want, out)
		}
	}
	if strings.Index(string(out), "greeting") > strings.Index(string(out), "clock:") {
		t.Errorf("key order changed")
	}
}

func TestSetVersionProjectAndFoundation(t *testing.T) {
	out, err := SetVersion([]byte(editable), "project", "2.0.0")
	if err != nil {
		t.Fatal(err)
	}
	out, err = SetVersion(out, "core", "1.1.0")
	if err != nil {
		t.Fatal(err)
	}
	m := mustParse(t, out)
	if m.ProjectVersion != "2.0.0" || m.Foundation.Version != "1.1.0" || m.Features["clock"].Version != "1.2.3" {
		t.Errorf("%+v", m)
	}
	if _, err := SetVersion([]byte(editable), "nope", "1.0.0"); err == nil {
		t.Errorf("unknown id must fail")
	}
	if _, err := SetVersion([]byte(editable), "clock", "one"); err == nil {
		t.Errorf("bad version must fail")
	}
}

func TestBumpVersion(t *testing.T) {
	for part, want := range map[string]string{"major": "2.0.0", "minor": "1.3.0", "patch": "1.2.4"} {
		got, err := BumpVersion("1.2.3", part)
		if err != nil || got != want {
			t.Errorf("%s: got %q, %v", part, got, err)
		}
	}
	if _, err := BumpVersion("1.2.3", "huge"); err == nil {
		t.Errorf("unknown part must fail")
	}
}

func TestSetLockReplacesLocked(t *testing.T) {
	out, err := SetLock([]byte(editable), "core", LockApproval)
	if err != nil {
		t.Fatal(err)
	}
	if m := mustParse(t, out); m.Foundation.Lock != LockApproval {
		t.Errorf("lock %q", m.Foundation.Lock)
	}
	if _, err := SetLock([]byte(editable), "core", "frozen"); err == nil {
		t.Errorf("bad mode must fail")
	}
}

func TestAddGrantAndFeatureAndRemove(t *testing.T) {
	out, err := AddGrant([]byte(editable), Grant{Component: "clock", To: "bob", Expires: "2026-12-31", Reason: "fix: the bug"})
	if err != nil {
		t.Fatal(err)
	}
	m := mustParse(t, out)
	if len(m.Grants) != 1 || m.Grants[0].Reason != "fix: the bug" || m.Grants[0].Expires != "2026-12-31" {
		t.Errorf("grants %+v", m.Grants)
	}
	out, err = AddFeature(out, Component{ID: "quotes", Version: "0.1.0", Path: "features/quotes", Lock: LockUnlocked,
		Visibility: Public, License: "MIT", FoundationCompat: ">=1.0.0 <2.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	m = mustParse(t, out)
	q := m.Features["quotes"]
	if q == nil || q.Visibility != Public || q.License != "MIT" || q.Path != "features/quotes" {
		t.Fatalf("quotes %+v", q)
	}
	if _, err := AddFeature(out, Component{ID: "quotes", Version: "0.1.0", Path: "x", Lock: LockUnlocked, Visibility: Private, License: Proprietary}); err == nil {
		t.Errorf("duplicate id must fail")
	}
	if _, err := AddFeature(out, Component{ID: "other", Version: "0.1.0", Path: "features/quotes/x", Lock: LockUnlocked, Visibility: Private, License: Proprietary}); err == nil {
		t.Errorf("overlapping path must fail")
	}
	out, err = RemoveFeature(out, "clock")
	if err != nil {
		t.Fatal(err)
	}
	m = mustParse(t, out)
	if m.Features["clock"] != nil || len(m.Grants) != 0 || m.Features["quotes"] == nil {
		t.Errorf("remove wrong: %+v", m)
	}
	if _, err := RemoveFeature(out, "clock"); err == nil {
		t.Errorf("removing twice must fail")
	}
}

func TestAddFeatureWithoutFeaturesKey(t *testing.T) {
	src := "svp: \"0.1.0\"\nproject: {name: a, version: \"1.0.0\"}\nfoundation: {id: core, version: \"1.0.0\", path: core}\n"
	out, err := AddFeature([]byte(src), Component{ID: "x", Version: "0.1.0", Path: "features/x", Lock: LockUnlocked, Visibility: Private, License: Proprietary})
	if err != nil {
		t.Fatal(err)
	}
	if mustParse(t, out).Features["x"] == nil {
		t.Errorf("feature not added")
	}
}

func TestPublicView(t *testing.T) {
	src := `svp: "0.1.0"
project: {name: demo, version: "1.0.0"}
protocol: {owners: [alice]}
# secret-plan: the foundation hides the pricing engine
foundation:
  id: core
  version: "1.0.0" # secret-plan inline
  path: core
  lock: read-only
  owners: [alice]
  interfaces: [core/interfaces]
features:
  # public-note: anyone may patch this
  open:
    version: "1.0.0"
    path: features/open
    visibility: public
    license: MIT
    owners: [bob]
    depends_on: [hidden, sdk]
  # secret-plan: hidden feature notes
  hidden:
    version: "1.0.0"
    path: features/hidden
    owners: [carol]
  sdk:
    version: "2.0.0"
    path: features/sdk
    lock: read-only
    owners: [carol]
    interfaces: [features/sdk/api]
    # trailing-secret: written after a private block
# trailing-secret: and after the features block
grants:
  - {component: core, to: dave, expires: "2026-12-31", reason: "x"}
  - {component: open, to: dave, expires: "2026-12-31", reason: "y"}
`
	out, err := PublicView([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	m := mustParse(t, out)
	if m.View != ViewPublic {
		t.Errorf("view %q", m.View)
	}
	if m.Features["hidden"] != nil {
		t.Errorf("private feature without interfaces must be dropped")
	}
	if got := m.Features["open"]; len(got.DependsOn) != 1 || got.DependsOn[0] != "sdk" || len(got.Owners) != 1 {
		t.Errorf("open: %+v", got)
	}
	sdk := m.Features["sdk"]
	if sdk == nil || len(sdk.Owners) != 0 || sdk.Version != "2.0.0" || len(sdk.Interfaces) != 1 || sdk.Visibility != Private {
		t.Errorf("sdk: %+v", sdk)
	}
	if len(m.Foundation.Owners) != 0 || len(m.Foundation.Interfaces) != 1 || m.Foundation.License != Proprietary {
		t.Errorf("foundation: %+v", m.Foundation)
	}
	if len(m.Grants) != 1 || m.Grants[0].Component != "open" {
		t.Errorf("grants: %+v", m.Grants)
	}
	for _, leak := range []string{"carol", "hidden", "read-only", "secret-plan", "public-note", "trailing-secret", "#"} {
		if strings.Contains(string(out), leak) {
			t.Errorf("public manifest still mentions %q:\n%s", leak, out)
		}
	}
	if _, err := PublicView(out); err == nil {
		t.Errorf("a public view cannot be exported again")
	}
}

const formatted = `# header

svp: "0.1.0"

project:
  name: demo
  version: "1.0.0"

# the plate
foundation:
  id: core
  version: "1.0.0"   # aligned comment
  path: core
  lock: read-only

features:
  greeting:
    version: '1.0.0'
    path: features/greeting

  clock:
    version: 1.2.3
    path: features/clock

grants: []
`

func changedLines(a, b string) int {
	la, lb := strings.Split(a, "\n"), strings.Split(b, "\n")
	if len(la) != len(lb) {
		return -1
	}
	n := 0
	for i := range la {
		if la[i] != lb[i] {
			n++
		}
	}
	return n
}

func TestScalarEditsChangeExactlyOneLine(t *testing.T) {
	for _, id := range []string{"core", "greeting", "clock", "project"} {
		out, err := SetVersion([]byte(formatted), id, "9.9.9")
		if err != nil {
			t.Fatal(err)
		}
		if n := changedLines(formatted, string(out)); n != 1 {
			t.Errorf("bumping %s changed %d lines:\n%s", id, n, out)
		}
		if v, _ := CurrentVersion(out, id); v != "9.9.9" {
			t.Errorf("%s version is %q", id, v)
		}
	}
	out, err := SetLock([]byte(formatted), "core", LockApproval)
	if err != nil {
		t.Fatal(err)
	}
	if n := changedLines(formatted, string(out)); n != 1 {
		t.Errorf("SetLock changed %d lines:\n%s", n, out)
	}
	crlf := strings.ReplaceAll(formatted, "\n", "\r\n")
	out, err = SetVersion([]byte(crlf), "clock", "2.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "version: \"2.0.0\"\r\n") || strings.Count(string(out), "\r\n") != strings.Count(crlf, "\r\n") {
		t.Errorf("CRLF line endings were not preserved")
	}
}

func TestStructuralEditsKeepBlankLinesAndComments(t *testing.T) {
	out, err := AddFeature([]byte(formatted), Component{ID: "quotes", Version: "0.1.0", Path: "features/quotes", Lock: LockUnlocked, Visibility: Private, License: Proprietary})
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	for _, want := range []string{"# header\n\nsvp:", "\n\n# the plate\nfoundation:", "path: features/greeting\n\n  clock:", "# aligned comment", "\n\ngrants: []"} {
		if !strings.Contains(got, want) {
			t.Errorf("lost formatting %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "svp_blank") {
		t.Errorf("marker leaked:\n%s", got)
	}
}
