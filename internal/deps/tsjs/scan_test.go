package tsjs

import (
	"fmt"
	"strings"
	"testing"
)

func show(imps []Import) string {
	var s []string
	for _, i := range imps {
		if i.Computed {
			s = append(s, fmt.Sprintf("?@%d", i.Line))
		} else {
			s = append(s, fmt.Sprintf("%s@%d", i.Spec, i.Line))
		}
	}
	return strings.Join(s, " ")
}

func TestScanForms(t *testing.T) {
	src := `import a from "./a";
import { b, c as d } from './b.ts';
import * as ns from "./ns";
import "./side";
import type { T } from "../types";
import def, { x } from "./mixed";
import {
  one,
  two,
} from "./multi";
export { e } from "./e";
export * from "./star";
export * as all from "./all";
export type { U } from "./u";
const lazy = await import("./lazy");
const req = require("./req");
const pkg = require('node:fs');
`
	want := "./a@1 ./b.ts@2 ./ns@3 ./side@4 ../types@5 ./mixed@6 ./multi@7 ./e@11 ./star@12 ./all@13 ./u@14 ./lazy@15 ./req@16 node:fs@17"
	if got := show(Scan([]byte(src))); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestScanIgnoresNonCode(t *testing.T) {
	src := `// import x from "./comment";
/* import y from "./block";
   require("./block2") */
const s = "import z from './string'";
const s2 = 'require("./string2")';
const tpl = ` + "`import q from \"./template\"; ${ call(\"}\") } require('./tpl2')`" + `;
const re = /require\("\.\/regex"\)/g;
const half = a / b; const r2 = require("./real");
const meta = import.meta.url;
obj.require("./method");
obj.import("./method2");
export const from = "./notanimport";
export function require2() {}
const from2 = from;
`
	want := "./real@8"
	if got := show(Scan([]byte(src))); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestScanComputed(t *testing.T) {
	src := "const a = await import(path);\nconst b = require(base + \"/x\");\nconst c = import(`./${name}.ts`);\nconst d = import(\"./ok\", { with: { type: \"json\" } });\n"
	want := "?@1 ?@2 ?@3 ./ok@4"
	if got := show(Scan([]byte(src))); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestScanCRLFLines(t *testing.T) {
	src := "// header\r\n\r\nimport a from \"./a\";\r\n/* multi\r\n line */\r\nimport b from \"./b\";\r\n"
	want := "./a@3 ./b@6"
	if got := show(Scan([]byte(src))); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestHandles(t *testing.T) {
	for p, want := range map[string]bool{"a.ts": true, "a.d.ts": true, "a.mjs": true, "a.py": false, "README.md": false, "ats": false} {
		if Handles(p) != want {
			t.Errorf("Handles(%q) != %v", p, want)
		}
	}
}
