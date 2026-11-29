package policy

import (
	"strings"
	"testing"
	"time"

	"github.com/AmrDab/structural-versioning-protocol/internal/gitx"
	"github.com/AmrDab/structural-versioning-protocol/internal/manifest"
)

const src = `svp: "0.1.0"
project: {name: demo, version: "1.0.0"}
protocol:
  owners: [alice]
  protected: ["README.md", "docs/**"]
foundation:
  id: core
  version: "1.0.0"
  path: core
  lock: read-only
  owners: [alice]
  interfaces: [core/interfaces]
features:
  greeting:
    version: "1.0.0"
    path: features/greeting
    visibility: public
    license: MIT
  clock:
    version: "1.0.0"
    path: features/clock
    lock: approval-required
    owners: [bob]
  notes:
    version: "1.0.0"
    path: features/notes
    lock: read-only
    owners: [carol]
grants:
  - {component: core, to: dave, expires: "2026-12-31", reason: "storage"}
  - {component: notes, to: dave, expires: "2026-01-31", reason: "old"}
`

var now = time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)

func parse(t *testing.T, s string) *manifest.Manifest {
	t.Helper()
	m, err := manifest.Parse([]byte(s))
	if err != nil {
		t.Fatalf("%v\n%s", err, s)
	}
	return m
}

func edit(t *testing.T, old, new string) string {
	t.Helper()
	if !strings.Contains(src, old) {
		t.Fatalf("fixture lacks %q", old)
	}
	return strings.Replace(src, old, new, 1)
}

type tc struct {
	head      string
	base      string
	policy    string
	actor     string
	now       time.Time
	changes   []gitx.Change
	baseFiles []string
	headFiles []string
}

func check(t *testing.T, c tc) Result {
	t.Helper()
	if c.head == "" {
		c.head = src
	}
	if c.base == "" {
		c.base = src
	}
	if c.policy == "" {
		c.policy = src
	}
	if c.now.IsZero() {
		c.now = now
	}
	if c.head != c.base {
		c.changes = append(c.changes, gitx.Change{Path: "svp.yaml", Status: 'M'})
	}
	return Check(Input{Policy: parse(t, c.policy), Base: parse(t, c.base), Head: parse(t, c.head), Changes: c.changes,
		BaseFiles: c.baseFiles, HeadFiles: c.headFiles, Actor: c.actor, Now: c.now})
}

func rules(r Result) string {
	var s []string
	for _, v := range r.Violations {
		s = append(s, v.Rule)
	}
	return strings.Join(s, ",")
}

func expect(t *testing.T, r Result, want string) {
	t.Helper()
	if got := rules(r); got != want {
		t.Errorf("violations = %q, want %q\n%+v", got, want, r.Violations)
	}
}

func mod(p string) []gitx.Change { return []gitx.Change{{Path: p, Status: 'M'}} }

func TestLockTable(t *testing.T) {
	expect(t, check(t, tc{changes: mod("features/greeting/src/index.ts")}), "")
	expect(t, check(t, tc{changes: mod("features/clock/src/index.ts")}), "lock.approval-required")
	expect(t, check(t, tc{changes: mod("features/clock/src/index.ts"), actor: "eve"}), "lock.approval-required")
	expect(t, check(t, tc{changes: mod("features/clock/src/index.ts"), actor: "bob"}), "")
	expect(t, check(t, tc{changes: mod("core/runtime/main.ts"), actor: "alice"}), "lock.read-only")
	expect(t, check(t, tc{changes: mod("features/notes/src/index.ts"), actor: "carol"}), "lock.read-only")
	expect(t, check(t, tc{changes: mod("core/runtime/main.ts"), actor: "dave"}), "")
}

func TestGrantExpiry(t *testing.T) {
	expect(t, check(t, tc{changes: mod("features/notes/a.ts"), actor: "dave"}), "lock.read-only")
	last := time.Date(2026, 12, 31, 23, 59, 0, 0, time.UTC)
	expect(t, check(t, tc{changes: mod("core/a.ts"), actor: "dave", now: last}), "")
	expect(t, check(t, tc{changes: mod("core/a.ts"), actor: "dave", now: last.Add(time.Hour)}), "lock.read-only")
}

func TestSameChangeCannotUnlock(t *testing.T) {
	head := edit(t, "path: core\n  lock: read-only", "path: core\n  lock: unlocked")
	expect(t, check(t, tc{head: head, actor: "eve", changes: mod("core/runtime/main.ts")}), "manifest.unauthorized,lock.read-only")
	// Even a protocol owner cannot unlock and modify in one change: locks come from the base.
	expect(t, check(t, tc{head: head, actor: "alice", changes: mod("core/runtime/main.ts")}), "lock.read-only")
	selfGrant := src + `  - {component: core, to: eve, expires: "2027-01-01", reason: "mine"}` + "\n"
	expect(t, check(t, tc{head: selfGrant, actor: "eve", changes: mod("core/runtime/main.ts")}), "manifest.unauthorized,lock.read-only")
}

func TestManifestClassification(t *testing.T) {
	// Version bump by someone who may modify the component.
	bump := edit(t, "path: features/greeting", "path: features/greeting-x")
	_ = bump
	v := strings.Replace(src, `greeting:
    version: "1.0.0"`, `greeting:
    version: "1.0.1"`, 1)
	expect(t, check(t, tc{head: v}), "")
	vc := strings.Replace(src, `clock:
    version: "1.0.0"`, `clock:
    version: "1.1.0"`, 1)
	expect(t, check(t, tc{head: vc, actor: "eve"}), "manifest.unauthorized")
	expect(t, check(t, tc{head: vc, actor: "bob"}), "")
	// Protocol-level edits.
	lock := edit(t, "lock: approval-required", "lock: unlocked")
	expect(t, check(t, tc{head: lock, actor: "bob"}), "manifest.unauthorized")
	expect(t, check(t, tc{head: lock, actor: "alice"}), "")
	owners := edit(t, "owners: [alice]\n  protected", "owners: [alice, eve]\n  protected")
	expect(t, check(t, tc{head: owners, actor: "eve"}), "manifest.unauthorized")
	proj := edit(t, `version: "1.0.0"}`, `version: "1.1.0"}`)
	expect(t, check(t, tc{head: proj, actor: "bob"}), "manifest.unauthorized")
	expect(t, check(t, tc{head: proj, actor: "alice"}), "")
}

const quotes = `  quotes:
    version: "0.1.0"
    path: features/quotes
    visibility: public
    license: MIT
`

func withQuotes() string { return strings.Replace(src, "grants:\n", quotes+"grants:\n", 1) }

func TestFeatureAddition(t *testing.T) {
	add := []gitx.Change{{Path: "features/quotes/src/index.ts", Status: 'A'}}
	r := check(t, tc{head: withQuotes(), changes: add})
	expect(t, r, "")
	if len(r.Changed) != 1 || r.Changed[0] != "quotes" {
		t.Errorf("changed = %v", r.Changed)
	}
	closed := src + "policies:\n  feature_addition: owner-approval\n"
	expect(t, check(t, tc{head: withQuotes() + "policies:\n  feature_addition: owner-approval\n", policy: closed, base: closed, changes: add}), "manifest.unauthorized")
	// Claiming a path that already holds files.
	grab := strings.Replace(withQuotes(), "path: features/quotes", "path: tools", 1)
	expect(t, check(t, tc{head: grab, baseFiles: []string{"tools/build.sh"}}), "manifest.unauthorized")
	// Adding a feature and touching something else is still judged path by path.
	expect(t, check(t, tc{head: withQuotes(), changes: append(add, mod("core/runtime/main.ts")...)}), "lock.read-only")
}

func remove(t *testing.T, id string) string {
	t.Helper()
	out, err := manifest.RemoveFeature([]byte(src), id)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestFeatureRemoval(t *testing.T) {
	del := func(id string) []gitx.Change {
		return []gitx.Change{{Path: "features/" + id + "/src/index.ts", Status: 'D'}}
	}
	expect(t, check(t, tc{head: remove(t, "clock"), actor: "bob", changes: del("clock")}), "")
	expect(t, check(t, tc{head: remove(t, "clock"), actor: "eve", changes: del("clock")}), "manifest.unauthorized,lock.approval-required")
	// Owner of a read-only feature may not remove it; a protocol owner may. The grant that named it goes too.
	expect(t, check(t, tc{head: remove(t, "notes"), actor: "carol", changes: del("notes")}), "manifest.unauthorized,lock.read-only")
	expect(t, check(t, tc{head: remove(t, "notes"), actor: "alice", changes: del("notes")}), "")
	// Unregistering while leaving files behind.
	expect(t, check(t, tc{head: remove(t, "clock"), actor: "bob", headFiles: []string{"features/clock/src/index.ts"}}), "paths.unowned")
}

func TestUnownedProtectedAndSymlink(t *testing.T) {
	expect(t, check(t, tc{changes: mod("stray.txt")}), "paths.unowned")
	expect(t, check(t, tc{changes: mod("stray.txt"), actor: "alice"}), "")
	expect(t, check(t, tc{changes: mod("README.md"), actor: "bob"}), "paths.protected")
	expect(t, check(t, tc{changes: mod("docs/a/b.md"), actor: "bob"}), "paths.protected")
	expect(t, check(t, tc{changes: mod("README.md"), actor: "alice"}), "")
	allowed := src + "policies:\n  unowned_paths: allowed\n"
	expect(t, check(t, tc{head: allowed, policy: allowed, base: allowed, changes: mod("stray.txt")}), "")
	expect(t, check(t, tc{changes: []gitx.Change{{Path: "features/greeting/link", Status: 'A', Symlink: true}}}), "paths.symlink")
}

func TestVisibilityChange(t *testing.T) {
	flip := edit(t, "owners: [carol]", "owners: [carol]\n    visibility: public\n    license: MIT")
	expect(t, check(t, tc{head: flip, actor: "carol"}), "manifest.unauthorized")
	r := check(t, tc{head: flip, actor: "alice"})
	expect(t, r, "")
	if len(r.Warnings) == 0 || !strings.Contains(strings.Join(r.Warnings, " "), "becoming public") {
		t.Errorf("expected a warning about history: %v", r.Warnings)
	}
}

func TestPathMoveNeedsBothOwners(t *testing.T) {
	// A protocol owner may edit the manifest but still needs a grant to move a read-only component.
	moved := edit(t, "path: features/notes", "path: features/notes2")
	changes := []gitx.Change{{Path: "features/notes/a.ts", Status: 'D'}, {Path: "features/notes2/a.ts", Status: 'A'}}
	expect(t, check(t, tc{head: moved, actor: "alice", changes: changes}), "lock.read-only,lock.read-only")
}

func TestPublicViewWithheld(t *testing.T) {
	view := strings.Replace(src, `svp: "0.1.0"`, "svp: \"0.1.0\"\nview: public", 1)
	in := Input{Policy: parse(t, view), Base: parse(t, view), Head: parse(t, view), Actor: "dave", Now: now,
		Changes: mod("core/interfaces/feature.ts")}
	expect(t, Check(in), "openness.withheld")
}

func TestGitlinkAndCaseCollision(t *testing.T) {
	expect(t, check(t, tc{changes: []gitx.Change{{Path: "features/greeting/vendor", Status: 'A', Gitlink: true}}}), "paths.gitlink")
	// "Core/..." is unowned byte for byte, but lands inside the locked foundation on Windows and macOS.
	expect(t, check(t, tc{actor: "alice", changes: []gitx.Change{{Path: "Core/runtime/main.ts", Status: 'A'}}}), "paths.case-collision")
	expect(t, check(t, tc{headFiles: []string{"features/greeting/a.ts", "features/greeting/A.ts"}}), "paths.case-collision")
}

// A branch cut from a commit older than the manifest is still judged by the policy.
func TestBranchOlderThanManifest(t *testing.T) {
	takeover := edit(t, "owners: [alice]\n  protected", "owners: [mallory]\n  protected")
	r := Check(Input{Policy: parse(t, src), Base: nil, Head: parse(t, takeover), Actor: "mallory", Now: now,
		Changes: append(mod("core/runtime/main.ts"), gitx.Change{Path: "svp.yaml", Status: 'A'})})
	expect(t, r, "manifest.unauthorized,lock.read-only")
}

func TestFirstAdoptionAndVersionWarning(t *testing.T) {
	r := Check(Input{Head: parse(t, src), Changes: mod("core/a.ts"), Now: now})
	if len(r.Violations) != 0 || len(r.Warnings) != 1 {
		t.Errorf("first adoption: %+v", r)
	}
	r = check(t, tc{changes: mod("features/greeting/src/index.ts")})
	if len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "version") {
		t.Errorf("expected a version warning: %v", r.Warnings)
	}
}

func TestStaleBranchIsNotBlamed(t *testing.T) {
	// main gained "quotes" after this branch started: base and head lack it, policy has it.
	r := Check(Input{Policy: parse(t, withQuotes()), Base: parse(t, src), Head: parse(t, src), Now: now,
		Changes: mod("features/greeting/src/index.ts")})
	expect(t, r, "")
}
