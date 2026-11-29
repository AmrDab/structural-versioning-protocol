// Package deps builds the component dependency graph and judges every import against the manifest.
package deps

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/AmrDab/structural-versioning-protocol/internal/deps/tsjs"
	"github.com/AmrDab/structural-versioning-protocol/internal/manifest"
	"github.com/AmrDab/structural-versioning-protocol/internal/report"
)

// Edge is a dependency between two components.
type Edge struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Declared bool   `json:"declared"`
	Detected bool   `json:"detected"`
}

// Result is the outcome of dependency analysis.
type Result struct {
	Edges      []Edge
	Violations []report.Violation
	Unknowns   []report.Unknown
	Externals  int
}

// unsupported maps extensions of programming languages that have no adapter to a language name.
var unsupported = map[string]string{
	".py": "Python", ".go": "Go", ".rs": "Rust", ".java": "Java", ".kt": "Kotlin", ".c": "C", ".h": "C/C++",
	".cc": "C++", ".cpp": "C++", ".hpp": "C++", ".cs": "C#", ".rb": "Ruby", ".php": "PHP", ".swift": "Swift",
	".scala": "Scala", ".sh": "shell", ".ps1": "PowerShell", ".lua": "Lua", ".dart": "Dart", ".ex": "Elixir",
	".vue": "Vue", ".svelte": "Svelte", ".astro": "Astro", ".coffee": "CoffeeScript", ".wasm": "WebAssembly",
	".node": "native addon",
}

// jsToTs lets `./x.js` find `./x.ts`, the convention TypeScript projects use for ES modules.
var jsToTs = map[string]string{".js": ".ts", ".mjs": ".mts", ".cjs": ".cts", ".jsx": ".tsx"}

func resolve(files map[string]bool, target string) (string, bool) {
	if files[target] {
		return target, true
	}
	for from, to := range jsToTs {
		if strings.HasSuffix(target, from) {
			if p := strings.TrimSuffix(target, from) + to; files[p] {
				return p, true
			}
		}
	}
	for _, e := range tsjs.Extensions {
		if files[target+e] {
			return target + e, true
		}
	}
	for _, e := range tsjs.Extensions {
		if p := target + "/index" + e; files[p] {
			return p, true
		}
	}
	return "", false
}

// Analyze judges every import in the given files (all files under the governed root).
func Analyze(m *manifest.Manifest, files []string, read func(string) ([]byte, error)) Result {
	var res Result
	set := map[string]bool{}
	for _, f := range files {
		set[f] = true
	}
	edges := map[[2]string]*Edge{}
	edge := func(from, to string) *Edge {
		k := [2]string{from, to}
		if edges[k] == nil {
			edges[k] = &Edge{From: from, To: to}
		}
		return edges[k]
	}
	for _, c := range m.Components() {
		for _, d := range c.DependsOn {
			edge(c.ID, d).Declared = true
		}
	}
	violate := func(rule string, c *manifest.Component, file string, line int, msg string) {
		res.Violations = append(res.Violations, report.Violation{Rule: rule, Component: c.ID, Path: file,
			Message: fmt.Sprintf("line %d: %s", line, msg)})
	}
	type langKey struct{ component, lang string }
	langCount := map[langKey]int{}
	langFirst := map[langKey]string{}

	for _, f := range files {
		from := m.Owner(f)
		if from == nil {
			continue
		}
		if strings.Contains("/"+f, "/node_modules/") {
			// Vendored packages are not analysed, so a tracked one could tunnel to anything.
			k := langKey{from.ID, "vendored node_modules"}
			if langCount[k] == 0 {
				langFirst[k] = f
			}
			langCount[k]++
			continue
		}
		if lang, ok := unsupported[path.Ext(f)]; ok {
			k := langKey{from.ID, lang}
			if langCount[k] == 0 {
				langFirst[k] = f
			}
			langCount[k]++
			continue
		}
		if !tsjs.Handles(f) {
			continue
		}
		src, err := read(f)
		if err != nil {
			res.Unknowns = append(res.Unknowns, report.Unknown{Component: from.ID, Path: f, Message: "could not be read: " + err.Error()})
			continue
		}
		fromInterface := m.IsInterface(from, f)
		for _, imp := range tsjs.Scan(src) {
			if imp.Computed {
				note := imp.Note
				if note == "" {
					note = "dynamic import or require with a computed path"
				}
				res.Unknowns = append(res.Unknowns, report.Unknown{Component: from.ID, Path: f, Line: imp.Line,
					Message: note + "; its target cannot be checked"})
				continue
			}
			spec := imp.Spec
			if strings.ContainsAny(spec, "%\\") {
				// Node decodes percent-escapes in specifiers, so the file on disk is not what loads.
				res.Unknowns = append(res.Unknowns, report.Unknown{Component: from.ID, Path: f, Line: imp.Line,
					Message: fmt.Sprintf("import %q contains an escape or backslash; its target cannot be checked", spec)})
				continue
			}
			if strings.HasPrefix(spec, "/") {
				res.Unknowns = append(res.Unknowns, report.Unknown{Component: from.ID, Path: f, Line: imp.Line,
					Message: fmt.Sprintf("absolute import %q cannot be checked", spec)})
				continue
			}
			if !(spec == "." || spec == ".." || strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../")) {
				res.Externals++
				continue
			}
			target := path.Join(path.Dir(f), spec)
			if target == ".." || strings.HasPrefix(target, "../") {
				violate("deps.undeclared", from, f, imp.Line, fmt.Sprintf("import %q leaves the governed root", spec))
				continue
			}
			resolved, found := resolve(set, target)
			if !found {
				// In a public view the internals of private components are absent by design;
				// an import that points into them is still a violation, not an unknown.
				if o := m.Owner(target); m.View == manifest.ViewPublic && o != nil && o.ID != from.ID && o.Visibility == manifest.Private && !m.IsInterface(o, target) {
					resolved = target
				} else {
					res.Unknowns = append(res.Unknowns, report.Unknown{Component: from.ID, Path: f, Line: imp.Line,
						Message: fmt.Sprintf("import %q does not resolve to a file", spec)})
					continue
				}
			}
			to := m.Owner(resolved)
			switch {
			case to == nil:
				violate("deps.undeclared", from, f, imp.Line, fmt.Sprintf("import %q reaches %s, which no component owns", spec, resolved))
			case to.ID == from.ID:
				if fromInterface && from.Visibility == manifest.Private && !m.IsInterface(from, resolved) {
					violate("openness.interface-self-contained", from, f, imp.Line,
						fmt.Sprintf("published interface imports %s, which is private to %q and would be withheld from the public tree", resolved, from.ID))
				}
			case from.IsFoundation:
				violate("deps.foundation-independence", from, f, imp.Line,
					fmt.Sprintf("the foundation imports feature %q (%s); it must not depend on any feature", to.ID, resolved))
			default:
				declared := to.IsFoundation || contains(from.DependsOn, to.ID)
				iface := m.IsInterface(to, resolved)
				leak := from.Visibility == manifest.Public && to.Visibility == manifest.Private
				switch {
				case declared && iface:
					edge(from.ID, to.ID).Detected = true
				case leak:
					violate("openness.public-depends-on-private", from, f, imp.Line,
						fmt.Sprintf("public component %q imports %s from private component %q; only its published interfaces may be used", from.ID, resolved, to.ID))
				case declared:
					violate("deps.interface-boundary", from, f, imp.Line,
						fmt.Sprintf("import of %s bypasses the published interfaces of %q", resolved, to.ID))
				default:
					violate("deps.undeclared", from, f, imp.Line,
						fmt.Sprintf("%q imports %s from feature %q without declaring it in depends_on", from.ID, resolved, to.ID))
				}
			}
		}
	}

	for k, n := range langCount {
		res.Unknowns = append(res.Unknowns, report.Unknown{Component: k.component, Path: langFirst[k],
			Message: fmt.Sprintf("%d %s file(s) in %q: no dependency analyzer for this language, so its imports are unchecked", n, k.lang, k.component)})
	}
	for _, e := range edges {
		res.Edges = append(res.Edges, *e)
	}
	sort.Slice(res.Edges, func(i, j int) bool {
		if res.Edges[i].From != res.Edges[j].From {
			return res.Edges[i].From < res.Edges[j].From
		}
		return res.Edges[i].To < res.Edges[j].To
	})
	for _, cyc := range Cycles(res.Edges) {
		res.Violations = append(res.Violations, report.Violation{Rule: "deps.cycle", Component: strings.Join(cyc, ","),
			Message: "circular dependency between components: " + strings.Join(cyc, " -> ") + " -> " + cyc[0]})
	}
	return res
}

// Cycles returns each group of components that depend on one another, in a stable order.
func Cycles(edges []Edge) [][]string {
	adj := map[string][]string{}
	nodes := map[string]bool{}
	for _, e := range edges {
		adj[e.From] = append(adj[e.From], e.To)
		nodes[e.From], nodes[e.To] = true, true
	}
	var order []string
	for n := range nodes {
		order = append(order, n)
	}
	sort.Strings(order)

	// Tarjan's strongly connected components.
	index, low := map[string]int{}, map[string]int{}
	onStack := map[string]bool{}
	var stack []string
	var out [][]string
	next := 0
	var visit func(v string)
	visit = func(v string) {
		index[v], low[v] = next, next
		next++
		stack = append(stack, v)
		onStack[v] = true
		self := false
		for _, w := range adj[v] {
			if w == v {
				self = true
			}
			if _, seen := index[w]; !seen {
				visit(w)
				if low[w] < low[v] {
					low[v] = low[w]
				}
			} else if onStack[w] && index[w] < low[v] {
				low[v] = index[w]
			}
		}
		if low[v] == index[v] {
			var comp []string
			for {
				w := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				onStack[w] = false
				comp = append(comp, w)
				if w == v {
					break
				}
			}
			if len(comp) > 1 || self {
				sort.Strings(comp)
				out = append(out, comp)
			}
		}
	}
	for _, n := range order {
		if _, seen := index[n]; !seen {
			visit(n)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i][0] < out[j][0] })
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
