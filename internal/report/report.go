// Package report defines the validation report and its renderings.
package report

import (
	"fmt"
	"sort"
	"strings"
)

// ProtocolVersion is the SVP version this implementation follows.
const ProtocolVersion = "0.1.0"

// LevelNotice is the honest statement of what this tool enforces.
const LevelNotice = "enforcement level 1: detection at validation time; local writes are not prevented; not a security boundary"

const (
	StatusPass         = "pass"
	StatusPassUnknowns = "pass-with-unknowns"
	StatusFail         = "fail"
)

// Violation is a broken rule.
type Violation struct {
	Rule      string `json:"rule"`
	Component string `json:"component,omitempty"`
	Path      string `json:"path,omitempty"`
	Message   string `json:"message"`
}

// Unknown is something the analysis could not decide.
type Unknown struct {
	Component string `json:"component,omitempty"`
	Path      string `json:"path,omitempty"`
	Line      int    `json:"line,omitempty"`
	Message   string `json:"message"`
}

// Report is the result of `svp validate`.
type Report struct {
	SVP               string      `json:"svp"`
	Status            string      `json:"status"`
	EnforcementLevel  int         `json:"enforcement_level"`
	Notice            string      `json:"notice"`
	Actor             string      `json:"actor,omitempty"`
	Base              string      `json:"base,omitempty"`
	Strict            bool        `json:"strict"`
	ChangedComponents []string    `json:"changed_components"`
	OutsideRoot       int         `json:"outside_root"`
	Externals         int         `json:"external_imports"`
	Violations        []Violation `json:"violations"`
	Unknowns          []Unknown   `json:"unknowns"`
	Warnings          []string    `json:"warnings"`
}

// New returns an empty report with the fixed fields filled in.
func New() *Report {
	return &Report{
		SVP:               ProtocolVersion,
		EnforcementLevel:  1,
		Notice:            LevelNotice,
		ChangedComponents: []string{},
		Violations:        []Violation{},
		Unknowns:          []Unknown{},
		Warnings:          []string{},
	}
}

// Finalize sorts the findings and sets Status.
func (r *Report) Finalize(strict bool) {
	r.Strict = strict
	sort.SliceStable(r.Violations, func(i, j int) bool {
		a, b := r.Violations[i], r.Violations[j]
		if a.Rule != b.Rule {
			return a.Rule < b.Rule
		}
		return a.Path < b.Path
	})
	sort.SliceStable(r.Unknowns, func(i, j int) bool {
		a, b := r.Unknowns[i], r.Unknowns[j]
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		return a.Line < b.Line
	})
	sort.Strings(r.ChangedComponents)
	switch {
	case len(r.Violations) > 0:
		r.Status = StatusFail
	case len(r.Unknowns) > 0 && strict:
		r.Status = StatusFail
	case len(r.Unknowns) > 0:
		r.Status = StatusPassUnknowns
	default:
		r.Status = StatusPass
	}
}

// ExitCode is 1 for a failing report and 0 otherwise.
func (r *Report) ExitCode() int {
	if r.Status == StatusFail {
		return 1
	}
	return 0
}

// HasRule reports whether any violation carries the rule id.
func (r *Report) HasRule(rule string) bool {
	for _, v := range r.Violations {
		if v.Rule == rule {
			return true
		}
	}
	return false
}

// Text renders the report for people.
func (r *Report) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "SVP %s  status: %s\n", r.SVP, strings.ToUpper(r.Status))
	fmt.Fprintf(&b, "%s\n", r.Notice)
	if r.Base != "" {
		fmt.Fprintf(&b, "base: %s", r.Base)
	} else {
		fmt.Fprintf(&b, "base: HEAD (working tree changes)")
	}
	if r.Actor != "" {
		fmt.Fprintf(&b, "   actor: %s", r.Actor)
	} else {
		fmt.Fprintf(&b, "   actor: (none)")
	}
	b.WriteString("\n")
	if len(r.ChangedComponents) > 0 {
		fmt.Fprintf(&b, "changed components: %s\n", strings.Join(r.ChangedComponents, ", "))
	} else {
		b.WriteString("changed components: none\n")
	}
	if r.OutsideRoot > 0 {
		fmt.Fprintf(&b, "changes outside the governed root (ignored): %d\n", r.OutsideRoot)
	}
	if len(r.Violations) > 0 {
		fmt.Fprintf(&b, "\nViolations (%d)\n", len(r.Violations))
		for _, v := range r.Violations {
			fmt.Fprintf(&b, "  [%s] %s%s\n", v.Rule, where(v.Component, v.Path, 0), v.Message)
		}
	}
	if len(r.Unknowns) > 0 {
		label := "not failing; use --strict to fail"
		if r.Strict {
			label = "failing under --strict"
		}
		fmt.Fprintf(&b, "\nUnknowns (%d, %s)\n", len(r.Unknowns), label)
		for _, u := range r.Unknowns {
			fmt.Fprintf(&b, "  %s%s\n", where(u.Component, u.Path, u.Line), u.Message)
		}
	}
	if len(r.Warnings) > 0 {
		fmt.Fprintf(&b, "\nWarnings (%d)\n", len(r.Warnings))
		for _, w := range r.Warnings {
			fmt.Fprintf(&b, "  %s\n", w)
		}
	}
	return b.String()
}

func where(component, path string, line int) string {
	switch {
	case path != "" && line > 0:
		return fmt.Sprintf("%s:%d: ", path, line)
	case path != "":
		return path + ": "
	case component != "":
		return component + ": "
	}
	return ""
}
