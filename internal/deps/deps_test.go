package deps

import (
	"errors"
	"sort"
	"strings"
	"testing"

	"github.com/AmrDab/structural-versioning-protocol/internal/manifest"
)

const src = `svp: "0.1.0"
project: {name: demo, version: "1.0.0"}
foundation:
  id: core
  version: "1.0.0"
  path: core
  interfaces: [core/interfaces]
features:
  alpha:
    version: "1.0.0"
    path: features/alpha
    visibility: public
    license: MIT
    interfaces: [features/alpha/api]
    depends_on: [beta]
  beta:
    version: "1.0.0"
    path: features/beta
    visibility: public
    license: MIT
    interfaces: [features/beta/api]
  secret:
    version: "1.0.0"
    path: features/secret
    interfaces: [features/secret/api]
`

func analyze(t *testing.T, manifestSrc string, files map[string]string) Result {
	t.Helper()
	m, err := manifest.Parse([]byte(manifestSrc))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for f := range files {
		names = append(names, f)
	}
	sort.Strings(names)
	return Analyze(m, names, func(p string) ([]byte, error) {
		if s, ok := files[p]; ok {
			return []byte(s), nil
		}
		return nil, errors.New("missing")
	})
}

func rules(r Result) string {
	var s []string
	for _, v := range r.Violations {
		s = append(s, v.Rule)
	}
	sort.Strings(s)
	return strings.Join(s, ",")
}

func TestAllowedImports(t *testing.T) {
	r := analyze(t, src, map[string]string{
		"core/interfaces/feature.ts":  `export interface Feature {}`,
		"core/interfaces/index.ts":    `export * from "./feature.ts";`,
		"core/runtime/main.ts":        `import { x } from "./util"; import fs from "node:fs"; import y from "left-pad";`,
		"core/runtime/util.ts":        `import type { Feature } from "../interfaces";`,
		"features/alpha/src/a.ts":     `import type { Feature } from "../../../core/interfaces/feature.ts"; import { b } from "../../beta/api/index.js"; import "./local";`,
		"features/alpha/src/local.ts": ``,
		"features/alpha/README.md":    `import nothing from "./nowhere"`,
		"features/beta/api/index.ts":  `export const b = 1;`,
	})
	if got := rules(r); got != "" {
		t.Errorf("violations: %s %+v", got, r.Violations)
	}
	if len(r.Unknowns) != 0 {
		t.Errorf("unknowns: %+v", r.Unknowns)
	}
	if r.Externals != 2 {
		t.Errorf("externals = %d", r.Externals)
	}
	var got []string
	for _, e := range r.Edges {
		got = append(got, e.From+">"+e.To)
		if e.From == "alpha" && e.To == "beta" && !(e.Declared && e.Detected) {
			t.Errorf("alpha>beta should be declared and detected: %+v", e)
		}
	}
	if strings.Join(got, " ") != "alpha>beta alpha>core" {
		t.Errorf("edges: %v", got)
	}
}

func TestViolations(t *testing.T) {
	cases := []struct {
		name, file, code, want string
	}{
		{"feature into foundation internals", "features/secret/src/s.ts", `import { r } from "../../../core/runtime/main.ts";`, "deps.interface-boundary"},
		{"undeclared feature dependency", "features/beta/src/b.ts", `import { a } from "../../alpha/api/index.ts";`, "deps.undeclared"},
		{"declared but bypassing interface", "features/alpha/src/a.ts", `import { x } from "../../beta/src/internal.ts";`, "deps.interface-boundary"},
		{"foundation imports a feature", "core/runtime/main.ts", `import a from "../../features/alpha/api/index.ts";`, "deps.foundation-independence"},
		{"import of an unowned file", "features/beta/src/b.ts", `import s from "../../../shared/util.ts";`, "deps.undeclared"},
		{"leaving the root", "features/beta/src/b.ts", `import s from "../../../../elsewhere.ts";`, "deps.undeclared"},
		{"public into private internals", "features/beta/src/b.ts", `import s from "../../secret/src/s.ts";`, "openness.public-depends-on-private"},
		{"public into private interface, undeclared", "features/beta/src/b.ts", `import s from "../../secret/api/index.ts";`, "openness.public-depends-on-private"},
		{"interface importing internals", "core/interfaces/feature.ts", `import { r } from "../runtime/main.ts";`, "openness.interface-self-contained"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			files := map[string]string{
				"core/interfaces/feature.ts":    ``,
				"core/runtime/main.ts":          ``,
				"features/alpha/api/index.ts":   ``,
				"features/beta/api/index.ts":    ``,
				"features/beta/src/internal.ts": ``,
				"features/secret/api/index.ts":  ``,
				"features/secret/src/s.ts":      ``,
				"shared/util.ts":                ``,
			}
			files[c.file] = c.code
			if got := rules(analyze(t, src, files)); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestUnknowns(t *testing.T) {
	r := analyze(t, src, map[string]string{
		"core/runtime/loader.ts":   "const m = await import(dir + name);",
		"features/beta/src/b.ts":   `import x from "./missing";`,
		"features/beta/tool.py":    "import os",
		"features/beta/other.py":   "import sys",
		"features/beta/build.sh":   "echo",
		"features/beta/data.json":  "{}",
		"features/beta/notes.md":   "x",
		"features/alpha/abs.ts":    `import x from "/etc/x";`,
		"features/beta/api/x.ts":   ``,
		"features/alpha/api/x.ts":  ``,
		"features/secret/api/x.ts": ``,
	})
	if got := rules(r); got != "" {
		t.Errorf("violations: %s", got)
	}
	var msgs []string
	for _, u := range r.Unknowns {
		msgs = append(msgs, u.Message)
	}
	joined := strings.Join(msgs, "\n")
	for _, want := range []string{"computed path", "does not resolve", "2 Python file(s)", "1 shell file(s)", "absolute import"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing unknown %q in:\n%s", want, joined)
		}
	}
	if len(r.Unknowns) != 5 {
		t.Errorf("expected 5 unknowns, got %d:\n%s", len(r.Unknowns), joined)
	}
}

func TestCycles(t *testing.T) {
	both := strings.Replace(src, "    interfaces: [features/beta/api]\n", "    interfaces: [features/beta/api]\n    depends_on: [alpha]\n", 1)
	r := analyze(t, both, map[string]string{
		"features/alpha/src/a.ts":     `import { b } from "../../beta/api/index.ts";`,
		"features/beta/src/b.ts":      `import { a } from "../../alpha/api/index.ts";`,
		"features/alpha/api/index.ts": ``,
		"features/beta/api/index.ts":  ``,
	})
	if got := rules(r); got != "deps.cycle" {
		t.Errorf("got %q", got)
	}
	// A declared-only cycle is still a cycle.
	if got := rules(analyze(t, both, map[string]string{})); got != "deps.cycle" {
		t.Errorf("declared-only: got %q", got)
	}
	if c := Cycles([]Edge{{From: "a", To: "b"}, {From: "b", To: "c"}, {From: "c", To: "a"}, {From: "c", To: "d"}}); len(c) != 1 || strings.Join(c[0], "") != "abc" {
		t.Errorf("three-way cycle: %v", c)
	}
	if c := Cycles([]Edge{{From: "a", To: "b"}, {From: "b", To: "c"}}); len(c) != 0 {
		t.Errorf("no cycle expected: %v", c)
	}
}

func TestPublicViewMissingInternals(t *testing.T) {
	view := strings.Replace(src, `svp: "0.1.0"`, "svp: \"0.1.0\"\nview: public", 1)
	r := analyze(t, view, map[string]string{
		"core/interfaces/feature.ts": ``,
		"features/beta/src/b.ts":     `import { r } from "../../../core/runtime/main.ts";`,
	})
	if got := rules(r); got != "deps.interface-boundary" && got != "openness.public-depends-on-private" {
		t.Errorf("got %q (%+v)", got, r.Unknowns)
	}
}

func TestSilentTunnelsAreReported(t *testing.T) {
	r := analyze(t, src, map[string]string{
		"features/beta/src/b.ts":                       `import "./%2e%2e/%2e%2e/%2e%2e/core/runtime/main.ts"; import "shim";`,
		"features/beta/src/%2e%2e/x.ts":                ``,
		"features/beta/node_modules/shim/index.js":     `module.exports = require("../../../../core/runtime/main.ts");`,
		"features/beta/node_modules/shim/package.json": `{}`,
		"features/beta/widget.vue":                     `<script>import x from "../../core/runtime/main.ts"</script>`,
		"core/runtime/main.ts":                         ``,
	})
	var msgs []string
	for _, u := range r.Unknowns {
		msgs = append(msgs, u.Message)
	}
	joined := strings.Join(msgs, "\n")
	for _, want := range []string{"contains an escape", "vendored node_modules", "Vue file(s)"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing unknown %q in:\n%s", want, joined)
		}
	}
}
