package compliance

import (
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// export runs `svp export` and returns a demo rooted at the public tree.
func (d *demo) export() *demo {
	d.t.Helper()
	out := filepath.Join(d.t.TempDir(), "public")
	d.mustSvp("export", "--out", out)
	return &demo{t: d.t, dir: out, now: d.now}
}

func (d *demo) files() []string {
	d.t.Helper()
	var files []string
	err := filepath.WalkDir(d.dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() {
			if e.Name() == ".git" || e.Name() == ".data" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(d.dir, p)
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		d.t.Fatal(err)
	}
	sort.Strings(files)
	return files
}

// The public tree holds public components, published interfaces, and nothing private.
func TestOpen_ExportContainsOnlyThePublicSurface(t *testing.T) {
	pub := newDemo(t).export()
	want := []string{
		".gitignore",
		"core/interfaces/feature.ts",
		"features/clock/LICENSE",
		"features/clock/src/index.ts",
		"features/clock/tests/clock.test.ts",
		"features/dice/LICENSE",
		"features/dice/src/index.ts",
		"features/greeting/LICENSE",
		"features/greeting/src/index.ts",
		"features/greeting/tests/greeting.test.ts",
		"package.json",
		"svp.yaml",
	}
	if got := pub.files(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("exported files:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	m := pub.read("svp.yaml")
	if !strings.Contains(m, "view: public") {
		t.Errorf("the exported manifest must be marked as a public view")
	}
	for _, private := range []string{"notes", "carol", "read-only"} {
		if strings.Contains(m, private) {
			t.Errorf("the exported manifest still mentions %q", private)
		}
	}
	if !strings.Contains(m, "core/interfaces") || !strings.Contains(m, "proprietary") {
		t.Errorf("the foundation should remain as a withheld, proprietary component with its interfaces:\n%s", m)
	}
}

// An outside contributor can test, validate and extend with no foundation source.
func TestOpen_ContributorWorksWithoutFoundationSource(t *testing.T) {
	pub := newDemo(t).export()
	if out, errOut, code := pub.node("--test"); code != 0 || !strings.Contains(out, "pass 2") {
		t.Errorf("public feature tests must pass without the foundation: exit %d\n%s%s", code, out, errOut)
	}
	pub.initRepo()
	r, _ := pub.validate()
	notFail(t, r)
	if len(r.Unknowns) != 0 {
		t.Errorf("the public tree has nothing dynamic to report: %+v", r.Unknowns)
	}

	pub.addQuotes()
	r, _ = pub.validate()
	notFail(t, r)
	pub.replace("features/greeting/src/index.ts", "Hello, ", "Hi, ")
	r, _ = pub.validate()
	notFail(t, r)
}

func TestOpen_WithheldComponentCannotChangeInPublicView(t *testing.T) {
	pub := newDemo(t).export()
	pub.initRepo()
	pub.appendTo("core/interfaces/feature.ts", "\nexport interface Extra {}\n")
	r, _ := pub.validate("--actor", "alice")
	failsWith(t, r, "openness.withheld")

	// Reaching for withheld internals is a violation, not an unresolved import.
	pub = newDemo(t).export()
	pub.initRepo()
	pub.appendTo("features/greeting/src/index.ts", "import { Registry } from \"../../../core/runtime/registry.ts\";\nvoid Registry;\n")
	r, _ = pub.validate()
	failsWith(t, r, "openness.public-depends-on-private")
}

func TestOpen_PublishedInterfaceMustBeSelfContained(t *testing.T) {
	d := newDemo(t)
	d.appendTo("core/interfaces/feature.ts", "export type { Registry } from \"../runtime/registry.ts\";\n")
	r, _ := d.validate()
	failsWith(t, r, "openness.interface-self-contained")
}

func TestOpen_PublicCannotDependOnPrivateInternals(t *testing.T) {
	d := newDemo(t)
	d.appendTo("features/greeting/src/index.ts", "import notes from \"../../notes/src/index.ts\";\nvoid notes;\n")
	r, _ := d.validate()
	failsWith(t, r, "openness.public-depends-on-private")

	d = newDemo(t)
	d.appendTo("features/greeting/src/index.ts", "import { FileStore } from \"../../../core/runtime/storage.ts\";\nvoid FileStore;\n")
	r, _ = d.validate()
	failsWith(t, r, "openness.public-depends-on-private")
}

func TestOpen_PublicComponentNeedsALicence(t *testing.T) {
	d := newDemo(t)
	d.git("rm", "-q", "features/greeting/LICENSE")
	r, _ := d.validate()
	failsWith(t, r, "openness.license-required")

	d = newDemo(t)
	d.replace("svp.yaml", "license: MIT", "license: proprietary")
	r, _ = d.validate("--actor", "alice")
	failsWith(t, r, "openness.license-required")

	if _, errOut, code := d.svp("feature", "add", "open", "--visibility", "public"); code != 2 || !strings.Contains(errOut, "license") {
		t.Errorf("a public feature without a licence must be refused, got %d: %s", code, errOut)
	}
}

func TestOpen_VisibilityIsAProtocolDecision(t *testing.T) {
	d := newDemo(t)
	d.replace("svp.yaml", "visibility: private\n    license: proprietary\n    interfaces: []", "visibility: public\n    license: MIT\n    interfaces: []")
	d.write("features/notes/LICENSE", "MIT\n")
	r, _ := d.validate("--actor", "carol") // the feature's own owner
	failsWith(t, r, "manifest.unauthorized")
	r, _ = d.validate("--actor", "alice")
	if r.has("manifest.unauthorized") {
		t.Errorf("a protocol owner may change visibility: %s", r.rules())
	}
	if !strings.Contains(strings.Join(r.Warnings, " "), "history") {
		t.Errorf("opening a component should warn about private history: %v", r.Warnings)
	}
}

func TestOpen_ExportRefusals(t *testing.T) {
	d := newDemo(t)
	out := filepath.Join(t.TempDir(), "public")

	d.appendTo("features/greeting/src/index.ts", "\n// uncommitted\n")
	if _, errOut, code := d.svp("export", "--out", out); code != 2 || !strings.Contains(errOut, "uncommitted") {
		t.Errorf("export of a dirty tree must be refused, got %d: %s", code, errOut)
	}
	d.git("checkout", "-q", "--", ".")

	d.appendTo("features/greeting/src/index.ts", "import notes from \"../../notes/src/index.ts\";\nvoid notes;\n")
	d.commit("leak")
	if _, errOut, code := d.svp("export", "--out", out); code != 2 || !strings.Contains(errOut, "validation fails") {
		t.Errorf("export must be refused while validation fails, got %d: %s", code, errOut)
	}
	if (&demo{t: t, dir: out}).exists(".") {
		t.Errorf("a refused export must not create the output directory")
	}

	d = newDemo(t)
	if _, _, code := d.svp("export", "--out", d.path("features")); code != 2 {
		t.Errorf("export into the governed root must be refused, got %d", code)
	}
	full := newDemo(t)
	if _, errOut, code := d.svp("export", "--out", full.dir); code != 2 || !strings.Contains(errOut, "not empty") {
		t.Errorf("export into a non-empty directory must be refused, got %d: %s", code, errOut)
	}
	pub := d.export()
	pub.initRepo()
	if _, errOut, code := pub.svp("export", "--out", filepath.Join(t.TempDir(), "again")); code != 2 || !strings.Contains(errOut, "public view") {
		t.Errorf("a public view cannot be exported again, got %d: %s", code, errOut)
	}
}
