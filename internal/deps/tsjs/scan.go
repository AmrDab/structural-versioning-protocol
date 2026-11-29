// Package tsjs extracts module specifiers from TypeScript and JavaScript source.
//
// It is a small lexer, not a parser: it skips comments, strings, template literals and
// regular expressions, then recognises import, export-from, import() and require() forms.
// What it cannot determine statically is returned with Computed set.
package tsjs

import "strings"

// Extensions are the file extensions this adapter handles.
var Extensions = []string{".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs"}

// Handles reports whether the adapter analyses the file.
func Handles(path string) bool {
	if strings.HasSuffix(path, ".d.ts") {
		return true
	}
	for _, e := range Extensions {
		if strings.HasSuffix(path, e) {
			return true
		}
	}
	return false
}

// Import is one module reference.
type Import struct {
	Spec     string // the module specifier; empty when Computed
	Line     int    // 1-based
	Computed bool   // the target cannot be determined statically
	Note     string // why, when Computed
}

type kind int

const (
	ident kind = iota
	str
	num
	punct
	suspect // a region the lexer skipped that mentions import or require
)

// mentionsLoading reports whether skipped text could hide a module reference.
func mentionsLoading(text string) bool {
	return strings.Contains(text, "import") || strings.Contains(text, "require")
}

type token struct {
	kind kind
	text string
	line int
}

func isIdentStart(c byte) bool {
	return c == '_' || c == '$' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= 0x80
}

func isIdentPart(c byte) bool { return isIdentStart(c) || (c >= '0' && c <= '9') }

// regexAllowed reports whether a '/' at this point starts a regular expression rather than a division.
func regexAllowed(prev *token) bool {
	if prev == nil {
		return true
	}
	switch prev.kind {
	case str, num:
		return false
	case ident:
		switch prev.text {
		case "return", "typeof", "case", "in", "of", "delete", "void", "throw", "new", "else", "do", "yield", "await":
			return true
		}
		return false
	}
	return !strings.ContainsAny(prev.text, ")]}")
}

func lex(src []byte) []token {
	var toks []token
	line := 1
	n := len(src)
	var last *token
	push := func(k kind, text string, ln int) {
		toks = append(toks, token{k, text, ln})
		last = &toks[len(toks)-1]
	}
	// skipTemplate consumes a template literal starting after the opening backtick.
	var skipTemplate func(i int) int
	skipTemplate = func(i int) int {
		for i < n {
			switch c := src[i]; {
			case c == '\\':
				i += 2
				continue
			case c == '\n':
				line++
			case c == '`':
				return i + 1
			case c == '$' && i+1 < n && src[i+1] == '{':
				depth := 1
				i += 2
				for i < n && depth > 0 {
					switch src[i] {
					case '\n':
						line++
					case '{':
						depth++
					case '}':
						depth--
					case '`':
						i = skipTemplate(i+1) - 1
					case '\'', '"':
						q := src[i]
						i++
						for i < n && src[i] != q && src[i] != '\n' {
							if src[i] == '\\' {
								i++
							}
							i++
						}
					}
					i++
				}
				continue
			}
			i++
		}
		return i
	}
	for i := 0; i < n; {
		c := src[i]
		switch {
		case c == '\n':
			line++
			i++
		case c == ' ' || c == '\t' || c == '\r':
			i++
		case c == '/' && i+1 < n && src[i+1] == '/':
			for i < n && src[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < n && src[i+1] == '*':
			i += 2
			for i < n && !(src[i] == '*' && i+1 < n && src[i+1] == '/') {
				if src[i] == '\n' {
					line++
				}
				i++
			}
			i += 2
		case c == '\'' || c == '"':
			start := line
			var b strings.Builder
			i++
			for i < n && src[i] != c && src[i] != '\n' {
				if src[i] == '\\' && i+1 < n {
					i++
				}
				b.WriteByte(src[i])
				i++
			}
			closed := i < n && src[i] == c
			i++
			push(str, b.String(), start)
			if !closed && mentionsLoading(b.String()) {
				// Probably not a string at all (an apostrophe in JSX text, for example).
				push(suspect, "text the lexer could not classify", start)
			}
		case c == '`':
			start, from := line, i
			i = skipTemplate(i + 1)
			// A template literal is never a usable specifier; record it as punctuation.
			push(punct, "`", start)
			if text := string(src[from:min(i, n)]); strings.Contains(text, "${") && mentionsLoading(text) {
				push(suspect, "code inside a template literal", start)
			}
		case c == '/' && regexAllowed(last):
			from := i
			i++
			inClass := false
			for i < n && src[i] != '\n' {
				if src[i] == '\\' {
					i += 2
					continue
				}
				if src[i] == '[' {
					inClass = true
				} else if src[i] == ']' {
					inClass = false
				} else if src[i] == '/' && !inClass {
					break
				}
				i++
			}
			i++
			push(punct, "/re/", line)
			if mentionsLoading(string(src[from:min(i, n)])) {
				// Division and regular expressions are ambiguous without a parser.
				push(suspect, "a regular expression or division the lexer could not classify", line)
			}
		case c >= '0' && c <= '9':
			j := i
			for j < n && (isIdentPart(src[j]) || src[j] == '.') {
				j++
			}
			push(num, string(src[i:j]), line)
			i = j
		case isIdentStart(c):
			j := i
			for j < n && isIdentPart(src[j]) {
				j++
			}
			push(ident, string(src[i:j]), line)
			i = j
		default:
			push(punct, string(c), line)
			i++
		}
	}
	return toks
}

// Scan returns every module reference found in src.
func Scan(src []byte) []Import {
	toks := lex(src)
	var out []Import
	at := func(i int) token {
		if i < 0 || i >= len(toks) {
			return token{kind: punct, text: ""}
		}
		return toks[i]
	}
	is := func(i int, k kind, text string) bool { t := at(i); return t.kind == k && t.text == text }
	// fromClause looks for `from "x"` after a binding list starting at i.
	fromClause := func(i int) (string, bool) {
		for ; i < len(toks); i++ {
			t := toks[i]
			if t.kind == ident && t.text == "from" && at(i+1).kind == str {
				return at(i + 1).text, true
			}
			if t.kind == ident || t.kind == str || (t.kind == punct && strings.Contains("{},*", t.text)) {
				continue
			}
			return "", false
		}
		return "", false
	}
	call := func(i int, line int) {
		// toks[i] is "(".
		if at(i+1).kind == str && (is(i+2, punct, ")") || is(i+2, punct, ",")) {
			out = append(out, Import{Spec: at(i + 1).text, Line: line})
			return
		}
		out = append(out, Import{Line: line, Computed: true, Note: "dynamic import or require with a computed path"})
	}
	for i, t := range toks {
		if t.kind == suspect {
			out = append(out, Import{Line: t.line, Computed: true, Note: t.text + " mentions import or require"})
			continue
		}
		if t.kind != ident {
			continue
		}
		// A property access such as obj.import is not a module reference; a spread (...) is not a property access.
		property := is(i-1, punct, ".") && !is(i-2, punct, ".")
		switch t.text {
		case "import":
			if property {
				continue
			}
			next := at(i + 1)
			switch {
			case next.kind == str:
				out = append(out, Import{Spec: next.text, Line: t.line})
			case next.kind == punct && next.text == "(":
				call(i+1, t.line)
			case next.kind == punct && next.text == ".":
				// import.meta
			default:
				if spec, ok := fromClause(i + 1); ok {
					out = append(out, Import{Spec: spec, Line: t.line})
				}
			}
		case "export":
			if property {
				continue
			}
			j := i + 1
			if is(j, ident, "type") {
				j++
			}
			if is(j, punct, "*") || is(j, punct, "{") {
				if spec, ok := fromClause(j); ok {
					out = append(out, Import{Spec: spec, Line: t.line})
				}
			}
		case "require":
			switch {
			case is(i-1, ident, "function"):
			case is(i+1, punct, "("):
				call(i+1, t.line) // module.require("x") counts too
			default:
				out = append(out, Import{Line: t.line, Computed: true, Note: "require is used as a value, so what it loads cannot be followed"})
			}
		case "createRequire":
			out = append(out, Import{Line: t.line, Computed: true, Note: "createRequire builds a loader whose calls cannot be followed"})
		}
	}
	return out
}
