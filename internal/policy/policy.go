// Package policy judges a set of changed paths against locks, owners, grants and the manifest diff.
package policy

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/bmatcuk/doublestar/v4"

	"github.com/AmrDab/structural-versioning-protocol/internal/gitx"
	"github.com/AmrDab/structural-versioning-protocol/internal/manifest"
	"github.com/AmrDab/structural-versioning-protocol/internal/report"
)

// Input is everything a change is judged by.
//
// Policy is the manifest at the tip of the base ref: it supplies locks, owners, grants and
// switches, and never comes from the change itself. Base is the manifest where the branch
// started and Head the manifest after the change; their difference is the manifest edit.
type Input struct {
	Policy    *manifest.Manifest
	Base      *manifest.Manifest
	Head      *manifest.Manifest
	Changes   []gitx.Change
	BaseFiles []string // files that existed where the branch started
	HeadFiles []string // files that exist after the change
	Actor     string
	Now       time.Time
}

// Result is what Check found.
type Result struct {
	Violations []report.Violation
	Changed    []string
	Warnings   []string
}

// CanModify applies the lock table.
func CanModify(m *manifest.Manifest, c *manifest.Component, actor string, now time.Time) bool {
	switch c.Lock {
	case manifest.LockUnlocked:
		return true
	case manifest.LockApproval:
		return c.IsOwner(actor) || m.HasGrant(c.ID, actor, now)
	default:
		return m.HasGrant(c.ID, actor, now)
	}
}

func lockMessage(c *manifest.Component, actor string) string {
	who := "no actor was given"
	if actor != "" {
		who = fmt.Sprintf("actor %q", actor)
	}
	if c.Lock == manifest.LockApproval {
		return fmt.Sprintf("component %q is approval-required; %s is not an owner and holds no active grant", c.ID, who)
	}
	return fmt.Sprintf("component %q is read-only; %s holds no active grant (owners need one too)", c.ID, who)
}

// Check runs the change checks.
func Check(in Input) Result {
	var res Result
	head := in.Head
	if in.Policy == nil {
		res.Warnings = append(res.Warnings, "no svp.yaml at the base; change checks were skipped (first adoption)")
		res.Changed = changedComponents(in.Changes, head, nil)
		return res
	}
	pol := in.Policy
	if in.Base == nil {
		// The branch started before the manifest existed. The policy still applies in full:
		// the manifest edit is measured against the policy manifest instead.
		in.Base = pol
		res.Warnings = append(res.Warnings, "the branch started before svp.yaml existed; its manifest is compared with the base branch's")
	}
	protoOwner := pol.IsProtocolOwner(in.Actor)
	add := func(rule, component, path, msg string) {
		res.Violations = append(res.Violations, report.Violation{Rule: rule, Component: component, Path: path, Message: msg})
	}

	// 1. The manifest edit.
	added := map[string]bool{}
	removed := map[string]bool{}        // every feature removed by this change
	removedAllowed := map[string]bool{} // those removed with authority
	for id := range head.Features {
		if in.Base.Features[id] == nil && pol.Features[id] == nil {
			added[id] = true
		}
	}
	for id := range in.Base.Features {
		if head.Features[id] == nil {
			removed[id] = true
		}
	}
	additionAllowed := pol.FeatureAddition == "open" || protoOwner
	for _, id := range sortedKeys(added) {
		c := head.Features[id]
		if !additionAllowed {
			add("manifest.unauthorized", id, manifest.FileName, fmt.Sprintf("adding feature %q needs a protocol owner (feature_addition: owner-approval)", id))
		}
		if !protoOwner {
			for _, f := range in.BaseFiles {
				if manifest.Under(f, c.Path) {
					add("manifest.unauthorized", id, manifest.FileName, fmt.Sprintf("new feature %q claims %q, which already holds files (for example %s)", id, c.Path, f))
					break
				}
			}
		}
	}
	for _, id := range sortedKeys(removed) {
		pc := pol.Features[id]
		switch {
		case protoOwner:
			removedAllowed[id] = true
		case pc != nil && pc.IsOwner(in.Actor) && pc.Lock != manifest.LockReadOnly:
			removedAllowed[id] = true
		default:
			add("manifest.unauthorized", id, manifest.FileName, fmt.Sprintf("removing feature %q needs a protocol owner, or one of its owners when it is not read-only", id))
		}
		if !protoOwner {
			for _, f := range in.HeadFiles {
				if manifest.Under(f, in.Base.Features[id].Path) && head.Owner(f) == nil {
					add("paths.unowned", id, f, fmt.Sprintf("feature %q was unregistered but its files remain", id))
					break
				}
			}
		}
	}
	if areas := protocolDiff(in.Base, head, added, removed); len(areas) > 0 {
		if !protoOwner {
			add("manifest.unauthorized", "", manifest.FileName, "only protocol owners may change: "+strings.Join(areas, ", "))
		}
	}
	for _, c := range head.Components() {
		bc := in.Base.Component(c.ID)
		if bc == nil {
			continue
		}
		if bc.Version != c.Version {
			pc := pol.Component(c.ID)
			if pc == nil || !CanModify(pol, pc, in.Actor, in.Now) {
				add("manifest.unauthorized", c.ID, manifest.FileName, fmt.Sprintf("changing the version of %q needs permission to modify it", c.ID))
			}
		}
		if bc.Visibility == manifest.Private && c.Visibility == manifest.Public {
			res.Warnings = append(res.Warnings, fmt.Sprintf("%q is becoming public: its git history may contain private material; publish from `svp export`, not from this repository", c.ID))
		}
	}
	if in.Base.ProjectVersion != head.ProjectVersion && !protoOwner {
		add("manifest.unauthorized", "", manifest.FileName, "changing the project version needs a protocol owner")
	}

	// 2. Every changed path.
	denied := map[string]bool{}
	for _, ch := range in.Changes {
		if ch.Symlink {
			add("paths.symlink", "", ch.Path, "symbolic links are not allowed inside the governed tree")
			continue
		}
		if ch.Gitlink {
			add("paths.gitlink", "", ch.Path, "submodules are not allowed inside the governed tree: their contents cannot be judged")
			continue
		}
		if c := caseShadow(ch.Path, pol, head); c != nil {
			add("paths.case-collision", c.ID, ch.Path, fmt.Sprintf("this path differs from component %q (%s) only by letter case or Unicode form; on some systems it is the same directory", c.ID, c.Path))
			continue
		}
		if ch.Path == manifest.FileName {
			continue
		}
		po, ho := pol.Owner(ch.Path), head.Owner(ch.Path)
		if head.View == manifest.ViewPublic && ho != nil && ho.Visibility == manifest.Private {
			add("openness.withheld", ho.ID, ch.Path, fmt.Sprintf("%q is a private component; in a public view its files change only through a new export", ho.ID))
			continue
		}
		if po == nil && ho == nil {
			switch {
			case protoOwner:
			case matches(pol.Protected, ch.Path):
				add("paths.protected", "", ch.Path, "this path is protected; only protocol owners may change it")
			case pol.UnownedPaths == "prohibited":
				add("paths.unowned", "", ch.Path, "no component owns this path (unowned_paths: prohibited)")
			}
			continue
		}
		judge := func(c *manifest.Component) {
			if CanModify(pol, c, in.Actor, in.Now) {
				return
			}
			key := c.ID + "\x00" + ch.Path
			if denied[key] {
				return
			}
			denied[key] = true
			add("lock."+c.Lock, c.ID, ch.Path, lockMessage(c, in.Actor))
		}
		if po != nil {
			if !(removedAllowed[po.ID] && ch.Status == 'D') {
				judge(po)
			}
		}
		if ho != nil && (po == nil || po.ID != ho.ID) {
			if added[ho.ID] {
				// Judged by the manifest edit above: an authorised addition covers its own files.
				continue
			}
			if pc := pol.Component(ho.ID); pc != nil {
				judge(pc)
			} else if !protoOwner && pol.UnownedPaths == "prohibited" {
				add("paths.unowned", "", ch.Path, "no component owned this path in the base policy")
			}
		}
	}

	folded := map[string]string{}
	for _, f := range in.HeadFiles {
		k := manifest.Fold(f)
		if other, ok := folded[k]; ok && other != f {
			add("paths.case-collision", "", f, fmt.Sprintf("collides with %s on case-insensitive or Unicode-normalising filesystems", other))
			continue
		}
		folded[k] = f
	}

	// 3. Notes.
	res.Changed = changedComponents(in.Changes, head, pol)
	for _, id := range res.Changed {
		bc, hc := in.Base.Component(id), head.Component(id)
		if bc != nil && hc != nil && bc.Version == hc.Version {
			res.Warnings = append(res.Warnings, fmt.Sprintf("%q has changed files but its version is still %s (svp version bump %s <major|minor|patch>)", id, hc.Version, id))
		}
	}
	return res
}

// caseShadow finds a component whose directory the path would land in on a case-insensitive
// filesystem although the names differ byte for byte.
func caseShadow(p string, manifests ...*manifest.Manifest) *manifest.Component {
	fp := manifest.Fold(p)
	for _, m := range manifests {
		for _, c := range m.Components() {
			if !manifest.Under(p, c.Path) && manifest.Under(fp, manifest.Fold(c.Path)) {
				return c
			}
		}
	}
	return nil
}

func matches(globs []string, path string) bool {
	for _, g := range globs {
		if ok, _ := doublestar.Match(g, path); ok {
			return true
		}
	}
	return false
}

func changedComponents(changes []gitx.Change, head, pol *manifest.Manifest) []string {
	seen := map[string]bool{}
	for _, ch := range changes {
		for _, m := range []*manifest.Manifest{head, pol} {
			if m == nil {
				continue
			}
			if c := m.Owner(ch.Path); c != nil {
				seen[c.ID] = true
			}
		}
	}
	return sortedKeys(seen)
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// protocolDiff names the protocol-level areas that differ between two manifests, ignoring
// component versions, the project version, added and removed features, and grants that
// named a removed feature.
func protocolDiff(base, head *manifest.Manifest, added, removed map[string]bool) []string {
	b, h := fingerprint(base, added, removed), fingerprint(head, added, removed)
	seen := map[string]bool{}
	for k, v := range b {
		if h[k] != v {
			seen[k] = true
		}
	}
	for k, v := range h {
		if b[k] != v {
			seen[k] = true
		}
	}
	return sortedKeys(seen)
}

func fingerprint(m *manifest.Manifest, added, removed map[string]bool) map[string]string {
	fp := map[string]string{
		"protocol version or view": fmt.Sprintf("%q %q %q", m.SVP, m.View, m.ProjectName),
		"protocol owners":          fmt.Sprintf("%q", m.ProtocolOwners),
		"protected paths":          fmt.Sprintf("%q %q", m.Protected, m.PublicPaths),
		"policies":                 fmt.Sprintf("%q %q", m.FeatureAddition, m.UnownedPaths),
	}
	var grants []string
	for _, g := range m.Grants {
		if !removed[g.Component] {
			grants = append(grants, fmt.Sprintf("%q", []string{g.Component, g.To, g.Expires, g.Reason}))
		}
	}
	sort.Strings(grants)
	fp["grants"] = strings.Join(grants, ";")
	for _, c := range m.Components() {
		if added[c.ID] || removed[c.ID] {
			continue
		}
		deps := make([]string, 0, len(c.DependsOn))
		for _, d := range c.DependsOn {
			if !removed[d] {
				deps = append(deps, d)
			}
		}
		fp["component "+c.ID+" (lock, owners, visibility, licence, paths or dependencies)"] = fmt.Sprintf("%q %q %q %q %q %q %q %q %v",
			c.Path, c.Lock, c.Visibility, c.License, c.FoundationCompat, c.Owners, c.Interfaces, deps, c.IsFoundation)
	}
	return fp
}
