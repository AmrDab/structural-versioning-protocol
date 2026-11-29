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
