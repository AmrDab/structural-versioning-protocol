// Package compliance runs the built svp binary against copies of the demo application.
// Each test demonstrates one guarantee from the proposal's acceptance table (section 20),
// the authorisation model, or selective component openness.
package compliance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

var svpBin string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "svp-bin-")
	if err != nil {
		panic(err)
	}
	svpBin = filepath.Join(dir, "svp")
	if runtime.GOOS == "windows" {
		svpBin += ".exe"
	}
	build := exec.Command("go", "build", "-o", svpBin, "../cmd/svp")
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "building svp failed: %v\n%s", err, out)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

type report struct {
	Status            string   `json:"status"`
	EnforcementLevel  int      `json:"enforcement_level"`
	ChangedComponents []string `json:"changed_components"`
	Violations        []struct {
		Rule, Component, Path, Message string
	} `json:"violations"`
	Unknowns []struct {
		Component, Path, Message string
		Line                     int
	} `json:"unknowns"`
	Warnings []string `json:"warnings"`
}

func (r report) has(rule string) bool {
	for _, v := range r.Violations {
		if v.Rule == rule {
			return true
		}
	}
	return false
}

func (r report) rules() string {
	var s []string
	for _, v := range r.Violations {
		s = append(s, v.Rule+" "+v.Path)
	}
	return strings.Join(s, "; ")
}

// demo is a throwaway git repository holding a copy of the demo application.
type demo struct {
	t   *testing.T
	dir string
	now string
}

func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if d.IsDir() {
			if d.Name() == ".data" || d.Name() == "node_modules" || d.Name() == ".git" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func newDemo(t *testing.T) *demo {
	t.Helper()
	d := &demo{t: t, dir: t.TempDir(), now: "2026-11-28"}
	copyTree(t, filepath.Join("..", "examples", "demo-app"), d.dir)
	d.initRepo()
	return d
}

func (d *demo) initRepo() {
	d.git("init", "-q", "-b", "main")
	d.git("config", "core.autocrlf", "false")
	d.git("config", "user.name", "tester")
	d.git("config", "user.email", "tester@example.com")
	d.commit("baseline")
}

func (d *demo) exec(name string, args ...string) (string, string, int) {
	d.t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = d.dir
	cmd.Env = append(os.Environ(), "SVP_NOW="+d.now, "SVP_ACTOR=",
		"SVP_DEMO_DATA="+filepath.Join(d.dir, ".data", "store.json"), "SVP_DEMO_FEATURES=")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			d.t.Fatalf("%s %v: %v", name, args, err)
		}
		code = ee.ExitCode()
	}
	return stdout.String(), stderr.String(), code
}

func (d *demo) git(args ...string) string {
	d.t.Helper()
	out, errOut, code := d.exec("git", args...)
	if code != 0 {
		d.t.Fatalf("git %v failed: %s%s", args, out, errOut)
	}
	return strings.TrimSpace(out)
}

func (d *demo) commit(msg string) {
	d.t.Helper()
	d.git("add", "-A")
	d.git("commit", "-q", "-m", msg)
}

// svp runs the binary and returns stdout, stderr and the exit code.
func (d *demo) svp(args ...string) (string, string, int) {
	d.t.Helper()
	return d.exec(svpBin, args...)
}

// mustSvp runs a command that is expected to succeed.
func (d *demo) mustSvp(args ...string) string {
	d.t.Helper()
	out, errOut, code := d.svp(args...)
	if code != 0 {
		d.t.Fatalf("svp %v exited %d: %s%s", args, code, out, errOut)
	}
	return out
}

// validate runs `svp validate --json` with extra arguments and returns the report and exit code.
func (d *demo) validate(args ...string) (report, int) {
	d.t.Helper()
	out, errOut, code := d.svp(append([]string{"validate", "--json"}, args...)...)
	var r report
	if err := json.Unmarshal([]byte(out), &r); err != nil || r.Status == "" {
		d.t.Fatalf("svp validate %v did not print a report (exit %d): %s%s", args, code, out, errOut)
	}
	if r.EnforcementLevel != 1 {
		d.t.Errorf("every report must state enforcement level 1, got %d", r.EnforcementLevel)
	}
	if (r.Status == "fail") != (code == 1) {
		d.t.Errorf("status %q does not match exit code %d", r.Status, code)
	}
	return r, code
}

func (d *demo) path(rel string) string { return filepath.Join(d.dir, filepath.FromSlash(rel)) }

func (d *demo) write(rel, content string) {
	d.t.Helper()
	if err := os.MkdirAll(filepath.Dir(d.path(rel)), 0o755); err != nil {
		d.t.Fatal(err)
	}
	if err := os.WriteFile(d.path(rel), []byte(content), 0o644); err != nil {
		d.t.Fatal(err)
	}
}

func (d *demo) read(rel string) string {
	d.t.Helper()
	data, err := os.ReadFile(d.path(rel))
	if err != nil {
		d.t.Fatal(err)
	}
	return string(data)
}

func (d *demo) exists(rel string) bool {
	_, err := os.Stat(d.path(rel))
	return err == nil
}

func (d *demo) appendTo(rel, content string) { d.write(rel, d.read(rel)+content) }

// replace edits a file, failing if the old text is not there.
func (d *demo) replace(rel, old, new string) {
	d.t.Helper()
	s := d.read(rel)
	if !strings.Contains(s, old) {
		d.t.Fatalf("%s does not contain %q", rel, old)
	}
	d.write(rel, strings.Replace(s, old, new, 1))
}

// node runs Node in the demo, skipping the test when Node is not installed.
func (d *demo) node(args ...string) (string, string, int) {
	d.t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		d.t.Skip("node is not installed; skipping the part of this guarantee that runs the demo")
	}
	return d.exec("node", args...)
}

const quotesSource = `import type { Feature } from "../../../core/interfaces/feature.ts";

const quotes = ["Make it work, make it right, make it fast.", "Simplicity is prerequisite for reliability."];

const feature: Feature = {
  id: "quotes",
  register(api) {
    api.command("quote", (args) => quotes[Number(args[0] ?? 0) % quotes.length]);
  },
};

export default feature;
`

// addQuotes adds the fourth feature the way a contributor or agent would.
func (d *demo) addQuotes() {
	d.t.Helper()
	d.mustSvp("feature", "add", "quotes", "--visibility", "public", "--license", "MIT")
	d.write("features/quotes/src/index.ts", quotesSource)
}

func notFail(t *testing.T, r report) {
	t.Helper()
	if r.Status == "fail" {
		t.Errorf("expected the change to pass, got: %s", r.rules())
	}
}

func failsWith(t *testing.T, r report, rules ...string) {
	t.Helper()
	if r.Status != "fail" {
		t.Errorf("expected a failure with %v, got status %q", rules, r.Status)
	}
	for _, rule := range rules {
		if !r.has(rule) {
			t.Errorf("expected rule %s among: %s", rule, r.rules())
		}
	}
}
