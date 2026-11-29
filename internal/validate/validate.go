// Package validate runs every SVP check for a governed root and produces a report.
package validate

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Masterminds/semver/v3"

	"github.com/AmrDab/structural-versioning-protocol/internal/deps"
	"github.com/AmrDab/structural-versioning-protocol/internal/gitx"
	"github.com/AmrDab/structural-versioning-protocol/internal/manifest"
	"github.com/AmrDab/structural-versioning-protocol/internal/policy"
	"github.com/AmrDab/structural-versioning-protocol/internal/report"
)

// Options configure a validation run.
type Options struct {
	Root   string
	Base   string // git ref of the protected branch; empty compares the working tree with HEAD
	Actor  string
	Strict bool
	Now    time.Time
	// FirstAdoption allows --base to point at a ref that has no manifest yet. Without it
	// that is an error, because a missing policy would otherwise mean "nothing is checked".
	FirstAdoption bool
}

// Now returns the current time, or the day in SVP_NOW (YYYY-MM-DD) when set, for reproducible runs.
func Now() time.Time {
	if s := os.Getenv("SVP_NOW"); s != "" {
		if t, err := time.Parse("2006-01-02", s); err == nil {
			return t
		}
	}
	return time.Now().UTC()
}

// State is the head tree as the state checks see it.
type State struct {
	Repo     *gitx.Repo
	Manifest *manifest.Manifest
	Files    []string
	Deps     deps.Result
}

// LoadState reads the manifest and files on disk and analyses dependencies.
func LoadState(root string) (*State, error) {
	repo, err := gitx.Open(root)
	if err != nil {
		return nil, err
	}
	m, _, err := manifest.Load(root)
	if err != nil {
		return nil, err
	}
	return analyse(repo, m)
}

func analyse(repo *gitx.Repo, m *manifest.Manifest) (*State, error) {
	files, err := repo.WorktreeFiles()
	if err != nil {
		return nil, err
	}
	d := deps.Analyze(m, files, func(p string) ([]byte, error) {
		return os.ReadFile(filepath.Join(repo.Root, filepath.FromSlash(p)))
	})
	return &State{Repo: repo, Manifest: m, Files: files, Deps: d}, nil
}

// Run validates the root. A returned error is a usage or configuration problem (exit code 2);
// rule violations are in the report.
func Run(o Options) (*report.Report, error) {
	if o.Now.IsZero() {
		o.Now = Now()
	}
	repo, err := gitx.Open(o.Root)
	if err != nil {
		return nil, err
	}
	headData, err := os.ReadFile(filepath.Join(repo.Root, manifest.FileName))
	if err != nil {
		return nil, fmt.Errorf("no %s in %s (run `svp init`)", manifest.FileName, o.Root)
	}
	rep := report.New()
	rep.Actor, rep.Base = o.Actor, o.Base

	head, perr := manifest.Parse(headData)
	if perr != nil {
		rep.Violations = append(rep.Violations, report.Violation{Rule: "manifest.invalid", Path: manifest.FileName, Message: perr.Error()})
		rep.Finalize(o.Strict)
		return rep, nil
	}

	// Change checks.
	in := policy.Input{Head: head, Actor: o.Actor, Now: o.Now}
	var policyRef, baseRef string
	switch {
	case o.Base != "":
		tip, err := repo.Resolve(o.Base)
		if err != nil {
			return nil, err
		}
		if !repo.HasHead() {
			return nil, fmt.Errorf("the repository has no commits to compare with %q", o.Base)
		}
		mb, err := repo.MergeBase(tip, "HEAD")
		if err != nil {
			return nil, err
		}
		policyRef, baseRef = tip, mb
		if in.Changes, rep.OutsideRoot, err = repo.ChangesBetween(mb, "HEAD"); err != nil {
			return nil, err
		}
		if in.HeadFiles, err = repo.FilesAt("HEAD"); err != nil {
			return nil, err
		}
		if dirty, _ := repo.DirtyUnder("."); dirty {
			rep.Warnings = append(rep.Warnings, "the working tree has uncommitted changes; with --base only committed changes are judged")
		}
	default:
		if repo.HasHead() {
			policyRef, baseRef = "HEAD", "HEAD"
		}
		if in.Changes, rep.OutsideRoot, err = repo.ChangesWorktree(); err != nil {
			return nil, err
		}
		if in.HeadFiles, err = repo.WorktreeFiles(); err != nil {
			return nil, err
		}
	}
	if policyRef != "" {
		if in.Policy, err = manifestAt(repo, policyRef, o.Base); err != nil {
			return nil, err
		}
		if o.Base != "" && in.Policy == nil && !o.FirstAdoption {
			return nil, fmt.Errorf("%s has no %s under this root, so there is no policy to judge by; "+
				"if SVP is being adopted in this change, pass --first-adoption", o.Base, manifest.FileName)
		}
		if in.Base, err = manifestAt(repo, baseRef, "the merge base"); err != nil {
			// A broken manifest at the merge base must not disable the policy at the tip.
			in.Base = nil
		}
		if in.BaseFiles, err = repo.FilesAt(baseRef); err != nil {
			return nil, err
		}
	}
	res := policy.Check(in)
	rep.Violations = append(rep.Violations, res.Violations...)
	rep.ChangedComponents = append(rep.ChangedComponents, res.Changed...)
	rep.Warnings = append(rep.Warnings, res.Warnings...)

	// State checks.
	st, err := analyse(repo, head)
	if err != nil {
		return nil, err
	}
	rep.Violations = append(rep.Violations, st.Deps.Violations...)
	rep.Unknowns = append(rep.Unknowns, st.Deps.Unknowns...)
	rep.Externals = st.Deps.Externals
	rep.Violations = append(rep.Violations, stateChecks(head, st.Files)...)

	rep.Finalize(o.Strict)
	return rep, nil
}

func manifestAt(repo *gitx.Repo, ref, label string) (*manifest.Manifest, error) {
	data, ok, err := repo.FileAt(ref, manifest.FileName)
	if err != nil || !ok {
		return nil, err
	}
	m, err := manifest.Parse(data)
	if err != nil {
		if label == "" {
			label = "HEAD"
		}
		return nil, fmt.Errorf("the manifest at %s is invalid, so there is no trusted policy to judge by: %w", label, err)
	}
	return m, nil
}

// stateChecks covers compatibility ranges and licence declarations.
func stateChecks(m *manifest.Manifest, files []string) []report.Violation {
	var out []report.Violation
	set := map[string]bool{}
	for _, f := range files {
		set[f] = true
	}
	fv, _ := semver.StrictNewVersion(m.Foundation.Version)
	for _, c := range m.Components() {
		if c.FoundationCompat != "" && fv != nil {
			if k, err := semver.NewConstraint(c.FoundationCompat); err == nil && !k.Check(fv) {
				out = append(out, report.Violation{Rule: "compat.foundation", Component: c.ID, Path: manifest.FileName,
					Message: fmt.Sprintf("%q supports foundation %s, but the foundation is at %s", c.ID, c.FoundationCompat, m.Foundation.Version)})
			}
		}
		if c.Visibility != manifest.Public {
			continue
		}
		if c.License == manifest.Proprietary {
			out = append(out, report.Violation{Rule: "openness.license-required", Component: c.ID, Path: manifest.FileName,
				Message: fmt.Sprintf("public component %q must declare an SPDX licence, not %q", c.ID, c.License)})
			continue
		}
		if !set[c.Path+"/LICENSE"] && !set[c.Path+"/LICENSE.md"] && !set[c.Path+"/LICENSE.txt"] {
			out = append(out, report.Violation{Rule: "openness.license-required", Component: c.ID, Path: c.Path,
				Message: fmt.Sprintf("public component %q declares licence %s but has no LICENSE file at %s/", c.ID, c.License, c.Path)})
		}
	}
	return out
}
