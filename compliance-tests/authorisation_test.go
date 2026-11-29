package compliance

import (
	"os/exec"
	"strings"
	"testing"
)

// Controlled unlocking: a protocol owner merges a dated grant, the grantee works inside it, and it expires on its own.
func TestAuth_GrantLifecycle(t *testing.T) {
	d := newDemo(t)
	d.mustSvp("unlock", "core", "--to", "dave", "--expires", "2026-12-31", "--reason", "add a storage method")
	if r, _ := d.validate("--actor", "bob"); !r.has("manifest.unauthorized") {
		t.Errorf("only a protocol owner may add a grant: %s", r.rules())
	}
	r, _ := d.validate("--actor", "alice")
	notFail(t, r)
	d.commit("grant dave access to core")

	d.git("checkout", "-q", "-b", "pr/core-change")
	d.appendTo("core/runtime/storage.ts", "\n// granted change\n")
	d.commit("change core under a grant")

	r, _ = d.validate("--base", "main", "--actor", "dave")
	notFail(t, r)
	r, _ = d.validate("--base", "main", "--actor", "eve")
	failsWith(t, r, "lock.read-only")
	r, _ = d.validate("--base", "main") // no actor
	failsWith(t, r, "lock.read-only")

	d.now = "2026-12-31" // the last valid day
	r, _ = d.validate("--base", "main", "--actor", "dave")
	notFail(t, r)
	d.now = "2027-01-01" // protection is back without anyone restoring it
	r, _ = d.validate("--base", "main", "--actor", "dave")
	failsWith(t, r, "lock.read-only")
}

// A change cannot rewrite the rules it is judged by.
func TestAuth_SameChangeCannotUnlock(t *testing.T) {
	d := newDemo(t)
	d.git("checkout", "-q", "-b", "pr/self-unlock")
	d.mustSvp("lock", "core", "--mode", "unlocked")
	d.mustSvp("unlock", "core", "--to", "mallory", "--expires", "2099-01-01", "--reason", "trust me")
	d.replace("svp.yaml", "protocol:\n  owners: [alice]", "protocol:\n  owners: [alice, mallory]")
	d.appendTo("core/runtime/main.ts", "\n// sneaky\n")
	d.commit("unlock and modify in one go")
	r, _ := d.validate("--base", "main", "--actor", "mallory")
	failsWith(t, r, "manifest.unauthorized", "lock.read-only")
}

func TestAuth_ApprovalRequired(t *testing.T) {
	d := newDemo(t)
	d.appendTo("features/clock/src/index.ts", "\n// patch\n")
	r, _ := d.validate("--actor", "eve")
	failsWith(t, r, "lock.approval-required")
	r, _ = d.validate("--actor", "bob")
	notFail(t, r)
}

func TestAuth_UnownedAndProtectedPaths(t *testing.T) {
	d := newDemo(t)
	d.write("scripts/deploy.sh", "echo deploy\n")
	r, _ := d.validate("--actor", "bob")
	failsWith(t, r, "paths.unowned")
	r, _ = d.validate("--actor", "alice")
	notFail(t, r)

	d = newDemo(t)
	d.appendTo("README.md", "\nedited\n")
	r, _ = d.validate("--actor", "bob")
	failsWith(t, r, "paths.protected")
}

func TestAuth_SymbolicLinkRejected(t *testing.T) {
	d := newDemo(t)
	cmd := exec.Command("git", "hash-object", "-w", "--stdin")
	cmd.Dir = d.dir
	cmd.Stdin = strings.NewReader("../../core/runtime")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	d.git("checkout", "-q", "-b", "pr/link")
	d.git("update-index", "--add", "--cacheinfo", "120000,"+strings.TrimSpace(string(out))+",features/greeting/shortcut")
	d.git("commit", "-q", "-m", "add a link into the foundation")
	out2, _, code := d.svp("validate", "--json", "--base", "main")
	if code != 1 || !strings.Contains(out2, "paths.symlink") {
		t.Errorf("a symbolic link must be rejected, exit %d:\n%s", code, out2)
	}
}

// A branch that is merely behind the base is not blamed for what was merged since.
func TestAuth_StaleBranchNotBlamed(t *testing.T) {
	d := newDemo(t)
	d.git("checkout", "-q", "-b", "pr/old")
	d.replace("features/greeting/src/index.ts", "world", "there")
	d.commit("patch greeting")
	d.git("checkout", "-q", "main")
	d.addQuotes()
	d.mustSvp("unlock", "clock", "--to", "dave", "--expires", "2026-12-31", "--reason", "x")
	d.commit("main moves on: new feature and a grant")
	d.git("checkout", "-q", "pr/old")
	r, _ := d.validate("--base", "main", "--actor", "eve")
	notFail(t, r)
}

func TestAuth_ConfigurationErrorsExitTwo(t *testing.T) {
	d := newDemo(t)
	if _, errOut, code := d.svp("validate", "--base", "no-such-branch"); code != 2 || !strings.Contains(errOut, "no-such-branch") {
		t.Errorf("a missing base ref must exit 2 and name it, got %d: %s", code, errOut)
	}
	if _, _, code := d.svp("version", "bump", "nope", "patch"); code != 2 {
		t.Errorf("unknown component must exit 2, got %d", code)
	}
	if _, _, code := d.svp("init"); code != 2 {
		t.Errorf("init must refuse to overwrite, got %d", code)
	}
	d.write("svp.yaml", "svp: \"0.1.0\"\nnonsense: true\n")
	r, code := d.validate()
	if code != 1 || !r.has("manifest.invalid") {
		t.Errorf("an invalid manifest must fail with manifest.invalid, got %d %s", code, r.rules())
	}
}

func TestAuth_FeatureRemoveGuards(t *testing.T) {
	d := newDemo(t)
	d.appendTo("features/greeting/src/index.ts", "\n// unsaved work\n")
	if _, errOut, code := d.svp("feature", "remove", "greeting"); code != 2 || !strings.Contains(errOut, "uncommitted") {
		t.Errorf("removal must refuse to lose uncommitted work, got %d: %s", code, errOut)
	}
	if !d.exists("features/greeting/src/index.ts") {
		t.Errorf("the feature was deleted anyway")
	}
}
