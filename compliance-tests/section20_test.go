package compliance

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// Row 1: Add a feature -> foundation files remain unchanged.
func TestS20_AddFeature(t *testing.T) {
	d := newDemo(t)
	d.addQuotes()
	r, _ := d.validate() // no actor at all: an anonymous contributor or agent
	notFail(t, r)
	if !reflect.DeepEqual(r.ChangedComponents, []string{"quotes"}) {
		t.Errorf("only quotes should have changed, got %v", r.ChangedComponents)
	}
	for _, line := range strings.Split(d.git("status", "--porcelain", "--untracked-files=all"), "\n") {
		p := strings.TrimSpace(line[2:])
		if p != "svp.yaml" && !strings.HasPrefix(p, "features/quotes/") {
			t.Errorf("adding a feature touched %s", p)
		}
	}
	out, _, code := d.node("core/runtime/main.ts", "quote", "1")
	if code != 0 || !strings.Contains(out, "Simplicity") {
		t.Errorf("the new feature does not run: %q (exit %d)", out, code)
	}
}

// Row 2: Modify an unlocked feature -> authorised modifications pass validation.
func TestS20_ModifyUnlockedFeature(t *testing.T) {
	d := newDemo(t)
	d.replace("features/greeting/src/index.ts", "Hello, ", "Good day, ")
	r, code := d.validate()
	notFail(t, r)
	if code != 0 {
		t.Errorf("exit code %d", code)
	}
}

// Row 3: Modify a locked foundation -> change fails validation.
func TestS20_ModifyLockedFoundation(t *testing.T) {
	d := newDemo(t)
	d.appendTo("core/runtime/main.ts", "\n// a small tweak\n")
	// Even the foundation's own owner and protocol owner needs a grant for a read-only component.
	r, code := d.validate("--actor", "alice")
	failsWith(t, r, "lock.read-only")
	if code != 1 {
		t.Errorf("exit code %d, want 1", code)
	}
}

// Row 4: Modify a protected manifest without authorisation -> change fails validation.
func TestS20_ModifyManifestWithoutAuthorisation(t *testing.T) {
	d := newDemo(t)
	d.mustSvp("lock", "core", "--mode", "unlocked")
	r, _ := d.validate("--actor", "bob")
	failsWith(t, r, "manifest.unauthorized")
	r, _ = d.validate("--actor", "alice")
	notFail(t, r)
}

// Row 5: Introduce a prohibited dependency -> supported analyzer detects the violation.
func TestS20_ProhibitedDependency(t *testing.T) {
	d := newDemo(t)
	d.appendTo("features/greeting/src/index.ts", "import clock from \"../../clock/src/index.ts\";\nvoid clock;\n")
	r, _ := d.validate()
	failsWith(t, r, "deps.undeclared")

	d = newDemo(t)
	d.appendTo("features/notes/src/index.ts", "import { Registry } from \"../../../core/runtime/registry.ts\";\nvoid Registry;\n")
	r, _ = d.validate()
	failsWith(t, r, "deps.interface-boundary")

	d = newDemo(t)
	d.appendTo("core/runtime/main.ts", "import greeting from \"../../features/greeting/src/index.ts\";\nvoid greeting;\n")
	r, _ = d.validate()
	failsWith(t, r, "deps.foundation-independence")
}

// Row 6: Introduce a circular dependency -> validation fails.
func TestS20_CircularDependency(t *testing.T) {
	d := newDemo(t)
	d.replace("svp.yaml", "license: MIT\n    interfaces: []\n    depends_on: []", "license: MIT\n    interfaces: [features/greeting/api]\n    depends_on: [clock]")
	d.replace("svp.yaml", "license: Apache-2.0\n    interfaces: []\n    depends_on: []", "license: Apache-2.0\n    interfaces: [features/clock/api]\n    depends_on: [greeting]")
	d.write("features/greeting/api/index.ts", "export const greetingApi = 1;\n")
	d.write("features/clock/api/index.ts", "export const clockApi = 1;\n")
	d.appendTo("features/greeting/src/index.ts", "import { clockApi } from \"../../clock/api/index.ts\";\nvoid clockApi;\n")
	d.appendTo("features/clock/src/index.ts", "import { greetingApi } from \"../../greeting/api/index.ts\";\nvoid greetingApi;\n")
	r, _ := d.validate("--actor", "alice")
	failsWith(t, r, "deps.cycle")
}

// Row 7: Remove an optional feature -> foundation continues operating.
func TestS20_RemoveFeature(t *testing.T) {
	commands := map[string]string{"greeting": "greet", "clock": "time", "notes": "note", "dice": "roll"}
	for id, command := range commands {
		t.Run(id, func(t *testing.T) {
			d := newDemo(t)
			d.mustSvp("feature", "remove", id)
			if d.exists("features/" + id) {
				t.Errorf("features/%s still exists", id)
			}
			out, errOut, code := d.node("core/runtime/main.ts", "help")
			if code != 0 || errOut != "" {
				t.Errorf("foundation did not run cleanly without %s: exit %d, %s", id, code, errOut)
			}
			if strings.Contains(out, command+" ") {
				t.Errorf("help still lists %q", command)
			}
			_, errOut, code = d.node("core/runtime/main.ts", command)
			if code != 1 || !strings.Contains(errOut, "not available") {
				t.Errorf("a command of the removed feature should degrade gracefully, got exit %d: %s", code, errOut)
			}
			if out, errOut, code := d.node("--test", "core/tests/core.test.ts"); code != 0 {
				t.Errorf("foundation tests fail without %s:\n%s%s", id, out, errOut)
			}
			r, _ := d.validate("--actor", "alice")
			notFail(t, r)
		})
	}
	t.Run("all of them", func(t *testing.T) {
		d := newDemo(t)
		for id := range commands {
			d.mustSvp("feature", "remove", id)
		}
		out, _, code := d.node("core/runtime/main.ts", "features")
		if code != 0 || strings.TrimSpace(out) != "no features installed" {
			t.Errorf("foundation alone: exit %d, %q", code, out)
		}
		r, _ := d.validate("--actor", "alice")
		notFail(t, r)
	})
}

// Row 8: Submit a noncompliant pull request -> required CI check fails.
// This runs the same command the svp-validate workflow runs: policy from the base branch, actor = PR author.
func TestS20_NoncompliantPullRequest(t *testing.T) {
	d := newDemo(t)
	d.git("checkout", "-q", "-b", "pr/touch-core")
	d.appendTo("core/runtime/main.ts", "\n// sneaky\n")
	d.commit("tweak the foundation")
	out, _, code := d.svp("validate", "--base", "main", "--actor", "mallory")
	if code != 1 || !strings.Contains(out, "lock.read-only") {
		t.Errorf("a noncompliant pull request must exit 1, got %d:\n%s", code, out)
	}

	d.git("checkout", "-q", "main")
	d.git("checkout", "-q", "-b", "pr/greeting-fix")
	d.replace("features/greeting/src/index.ts", "world", "everyone")
	d.commit("patch greeting")
	if out, _, code := d.svp("validate", "--base", "main", "--actor", "mallory"); code != 0 {
		t.Errorf("a compliant pull request must exit 0, got %d:\n%s", code, out)
	}
}

// Row 9: Update a component version -> unrelated component versions remain unchanged.
func TestS20_VersionBumpIsIsolated(t *testing.T) {
	d := newDemo(t)
	versions := func() map[string]string {
		var s struct {
			ProjectVersion string `json:"project_version"`
			Components     []struct{ ID, Version string }
		}
		if err := json.Unmarshal([]byte(d.mustSvp("status", "--json")), &s); err != nil {
			t.Fatal(err)
		}
		m := map[string]string{"project": s.ProjectVersion}
		for _, c := range s.Components {
			m[c.ID] = c.Version
		}
		return m
	}
	before := versions()
	d.mustSvp("version", "bump", "greeting", "patch")
	after := versions()
	if after["greeting"] != "1.0.1" {
		t.Errorf("greeting is %s, want 1.0.1", after["greeting"])
	}
	after["greeting"] = before["greeting"]
	if !reflect.DeepEqual(before, after) {
		t.Errorf("another version changed: before %v, after %v", before, after)
	}
	if diff := d.git("diff", "--numstat"); !strings.HasPrefix(diff, "1\t1\tsvp.yaml") || strings.Contains(diff, "\n") {
		t.Errorf("the bump should change exactly one line of svp.yaml, got: %s", diff)
	}
	r, _ := d.validate()
	notFail(t, r)
	// Bumping a component you may not modify is refused.
	d.mustSvp("version", "bump", "core", "minor")
	r, _ = d.validate("--actor", "bob")
	failsWith(t, r, "manifest.unauthorized")
}

// Row 10: Run validation on an unsupported dependency -> uncertainty is explicitly reported.
func TestS20_UncertaintyIsReported(t *testing.T) {
	d := newDemo(t)
	base, _ := d.validate()
	if base.Status != "pass-with-unknowns" || len(base.Unknowns) != 1 || base.Unknowns[0].Path != "core/runtime/loader.ts" {
		t.Fatalf("the baseline should report exactly the loader's computed import, got %q %+v", base.Status, base.Unknowns)
	}
	d.write("features/greeting/tools/gen.py", "import os\n")
	d.appendTo("features/greeting/src/index.ts", "export const lazy = (name: string) => import(\"./\" + name);\n")
	r, code := d.validate()
	if r.Status != "pass-with-unknowns" || code != 0 {
		t.Errorf("status %q exit %d, want pass-with-unknowns and 0: %s", r.Status, code, r.rules())
	}
	var python, computed bool
	for _, u := range r.Unknowns {
		python = python || strings.Contains(u.Message, "Python")
		computed = computed || (u.Path == "features/greeting/src/index.ts" && strings.Contains(u.Message, "computed"))
	}
	if !python || !computed {
		t.Errorf("unknowns must name the Python file and the computed import: %+v", r.Unknowns)
	}
	if r, code := d.validate("--strict"); r.Status != "fail" || code != 1 {
		t.Errorf("--strict must fail on unknowns, got %q exit %d", r.Status, code)
	}
}

// Import forms that once slipped past the analyzer must be a violation or an explicit unknown.
func TestS20_EvasiveImportsAreNeverSilent(t *testing.T) {
	target := `"../../../core/runtime/registry.ts"`
	violations := map[string]string{
		"division before import": "const half = 1 / 2; import { Registry } from " + target + "; void Registry; void half;\n",
		"string-named binding":   "import { \"Registry\" as R } from " + target + "; void R;\n",
		"module.require":         "const r = module.require(" + target + "); void r;\n",
		"spread require":         "const o = { ...require(" + target + ") }; void o;\n",
	}
	for name, code := range violations {
		t.Run(name, func(t *testing.T) {
			d := newDemo(t)
			d.write("features/greeting/src/extra.ts", code)
			r, _ := d.validate()
			failsWith(t, r, "openness.public-depends-on-private")
		})
	}
	unknowns := map[string]string{
		"createRequire":   "import { createRequire } from \"node:module\";\nconst r = createRequire(import.meta.url)(" + target + "); void r;\n",
		"aliased require": "const load = require; load(" + target + ");\n",
		"percent escapes": "import \"./%2e%2e/%2e%2e/%2e%2e/core/runtime/registry.ts\";\n",
	}
	for name, code := range unknowns {
		t.Run(name, func(t *testing.T) {
			d := newDemo(t)
			d.write("features/greeting/src/extra.ts", code)
			r, _ := d.validate("--strict")
			found := false
			for _, u := range r.Unknowns {
				found = found || u.Path == "features/greeting/src/extra.ts"
			}
			if !found || r.Status != "fail" {
				t.Errorf("expected an unknown for extra.ts that fails under --strict, got %q %+v", r.Status, r.Unknowns)
			}
		})
	}
}
