package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Masterminds/semver/v3"
	"github.com/spf13/cobra"

	"github.com/AmrDab/structural-versioning-protocol/internal/export"
	"github.com/AmrDab/structural-versioning-protocol/internal/gitx"
	"github.com/AmrDab/structural-versioning-protocol/internal/manifest"
	"github.com/AmrDab/structural-versioning-protocol/internal/report"
	"github.com/AmrDab/structural-versioning-protocol/internal/validate"
)

const starter = `svp: "0.1.0"

project:
  name: %s
  version: "0.1.0"

# Protocol owners may change this file and the protected paths.
# public_paths lists unowned files that svp export includes.
protocol:
  owners: []
  protected: []
  public_paths: []

# lock: unlocked | approval-required | read-only
# visibility: public | private
foundation:
  id: core
  version: "0.1.0"
  path: core
  lock: unlocked
  owners: []
  visibility: private
  license: proprietary
  interfaces: [core/interfaces]

features: {}

grants: []

# feature_addition: open | owner-approval
# unowned_paths: allowed | prohibited
policies:
  foundation_independence: required
  circular_dependencies: prohibited
  undeclared_dependencies: prohibited
  cross_component_writes: prohibited
  feature_removability: required
  unauthorized_manifest_changes: prohibited
  feature_addition: open
  unowned_paths: prohibited
`

func manifestPath() string { return filepath.Join(rootDir, manifest.FileName) }

// rewrite applies an edit to svp.yaml on disk.
func rewrite(edit func([]byte) ([]byte, error)) error {
	data, err := os.ReadFile(manifestPath())
	if err != nil {
		return fmt.Errorf("no %s in %s (run `svp init`)", manifest.FileName, rootDir)
	}
	if _, err := manifest.Parse(data); err != nil {
		return err
	}
	out, err := edit(data)
	if err != nil {
		return err
	}
	return os.WriteFile(manifestPath(), out, 0o644)
}

func initCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "init",
		Short: "Write a starter svp.yaml",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := os.Stat(manifestPath()); err == nil {
				return fmt.Errorf("%s already exists", manifestPath())
			}
			abs, err := filepath.Abs(rootDir)
			if err != nil {
				return err
			}
			name := strings.ToLower(filepath.Base(abs))
			if err := os.MkdirAll(filepath.Join(rootDir, "core", "interfaces"), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(manifestPath(), []byte(fmt.Sprintf(starter, name)), 0o644); err != nil {
				return err
			}
			emit(map[string]string{"created": manifest.FileName},
				"Created svp.yaml with a foundation at core/.\nNext: add owners, then `svp feature add <id>` and `svp validate`.\n")
			return nil
		},
	}
}

func validateCmd() *cobra.Command {
	var base, actor string
	var strict, firstAdoption bool
	cmd := &cobra.Command{
		Use:   "validate",
		Short: "Run every structural check and print a report",
		Long: "Without --base, the working tree is compared with HEAD and policy is read from HEAD.\n" +
			"With --base <ref>, the commits since the merge base are judged and policy is read from <ref>,\n" +
			"so a change cannot alter the rules it is judged by.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if actor == "" {
				actor = os.Getenv("SVP_ACTOR")
			}
			rep, err := validate.Run(validate.Options{Root: rootDir, Base: base, Actor: actor, Strict: strict, FirstAdoption: firstAdoption})
			if err != nil {
				return err
			}
			emit(rep, rep.Text())
			if code := rep.ExitCode(); code != 0 {
				return exitError{code}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&base, "base", "", "git ref of the protected branch to judge against")
	cmd.Flags().StringVar(&actor, "actor", "", "identity making the change (default $SVP_ACTOR)")
	cmd.Flags().BoolVar(&strict, "strict", false, "treat unknowns as failures")
	cmd.Flags().BoolVar(&firstAdoption, "first-adoption", false, "allow --base to have no svp.yaml yet (change checks are then skipped)")
	return cmd
}

type componentStatus struct {
	ID         string   `json:"id"`
	Kind       string   `json:"kind"`
	Version    string   `json:"version"`
	Path       string   `json:"path"`
	Lock       string   `json:"lock"`
	Visibility string   `json:"visibility"`
	License    string   `json:"license"`
	Owners     []string `json:"owners"`
}

func statusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show components, versions, locks, visibility and active grants",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			m, _, err := manifest.Load(rootDir)
			if err != nil {
				return err
			}
			now := validate.Now()
			out := struct {
				SVP              string            `json:"svp"`
				Project          string            `json:"project"`
				ProjectVersion   string            `json:"project_version"`
				View             string            `json:"view,omitempty"`
				EnforcementLevel int               `json:"enforcement_level"`
				Notice           string            `json:"notice"`
				NotEnforced      []string          `json:"not_enforced"`
				Components       []componentStatus `json:"components"`
				ActiveGrants     []manifest.Grant  `json:"active_grants"`
			}{SVP: m.SVP, Project: m.ProjectName, ProjectVersion: m.ProjectVersion, View: m.View, EnforcementLevel: 1,
				Notice:      report.LevelNotice,
				NotEnforced: []string{"permissions", "resources"}, Components: []componentStatus{}, ActiveGrants: []manifest.Grant{}}
			var b strings.Builder
			fmt.Fprintf(&b, "%s %s  (SVP %s)\n%s\n", m.ProjectName, m.ProjectVersion, m.SVP, report.LevelNotice)
			if m.View == manifest.ViewPublic {
				b.WriteString("This is a PUBLIC VIEW: private components are withheld and change only through a new export.\n")
			}
			fmt.Fprintf(&b, "\n%-14s %-11s %-9s %-18s %-8s %-12s %s\n", "COMPONENT", "KIND", "VERSION", "LOCK", "VISIBLE", "LICENCE", "OWNERS")
			for _, c := range m.Components() {
				kind := "feature"
				if c.IsFoundation {
					kind = "foundation"
				}
				owners := c.Owners
				if owners == nil {
					owners = []string{}
				}
				out.Components = append(out.Components, componentStatus{c.ID, kind, c.Version, c.Path, c.Lock, c.Visibility, c.License, owners})
				fmt.Fprintf(&b, "%-14s %-11s %-9s %-18s %-8s %-12s %s\n", c.ID, kind, c.Version, c.Lock, c.Visibility, c.License, strings.Join(owners, ", "))
			}
			for _, g := range m.Grants {
				if g.ActiveOn(now) {
					out.ActiveGrants = append(out.ActiveGrants, g)
				}
			}
			if len(out.ActiveGrants) > 0 {
				b.WriteString("\nActive grants\n")
				for _, g := range out.ActiveGrants {
					fmt.Fprintf(&b, "  %s may modify %s until %s: %s\n", g.To, g.Component, g.Expires, g.Reason)
				}
			}
			fmt.Fprintf(&b, "\nProtocol owners: %s\n", strings.Join(m.ProtocolOwners, ", "))
			b.WriteString("Declared but not enforced in this version: permissions, resources.\n")
			emit(out, b.String())
			return nil
		},
	}
}

func diffCmd() *cobra.Command {
	var base string
	cmd := &cobra.Command{
		Use:   "diff",
		Short: "List changed files grouped by the component that owns them",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			m, _, err := manifest.Load(rootDir)
			if err != nil {
				return err
			}
			repo, err := gitx.Open(rootDir)
			if err != nil {
				return err
			}
			var changes []gitx.Change
			outside := 0
			if base != "" {
				tip, err := repo.Resolve(base)
				if err != nil {
					return err
				}
				mb, err := repo.MergeBase(tip, "HEAD")
				if err != nil {
					return err
				}
				if changes, outside, err = repo.ChangesBetween(mb, "HEAD"); err != nil {
					return err
				}
			} else if changes, outside, err = repo.ChangesWorktree(); err != nil {
				return err
			}
			groups := map[string][]string{}
			for _, c := range changes {
				key := "(unowned)"
				if c.Path == manifest.FileName {
					key = "(manifest)"
				} else if o := m.Owner(c.Path); o != nil {
					key = o.ID
				}
				groups[key] = append(groups[key], fmt.Sprintf("%c %s", c.Status, c.Path))
			}
			keys := make([]string, 0, len(groups))
			for k := range groups {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			var b strings.Builder
			for _, k := range keys {
				fmt.Fprintf(&b, "%s\n", k)
				for _, l := range groups[k] {
					fmt.Fprintf(&b, "  %s\n", l)
				}
			}
			if len(keys) == 0 {
				b.WriteString("no changes\n")
			}
			if outside > 0 {
				fmt.Fprintf(&b, "(%d change(s) outside the governed root are not shown)\n", outside)
			}
			emit(map[string]any{"components": groups, "outside_root": outside}, b.String())
			return nil
		},
	}
	cmd.Flags().StringVar(&base, "base", "", "git ref to compare with (default: working tree against HEAD)")
	return cmd
}

func graphCmd() *cobra.Command {
	var format string
	cmd := &cobra.Command{
		Use:   "graph",
		Short: "Show the component dependency graph (declared and detected)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			st, err := validate.LoadState(rootDir)
			if err != nil {
				return err
			}
			var b strings.Builder
			switch format {
			case "mermaid":
				b.WriteString("graph TD\n")
				for _, c := range st.Manifest.Components() {
					fmt.Fprintf(&b, "  %s[\"%s %s\"]\n", strings.ReplaceAll(c.ID, "-", "_"), c.ID, c.Version)
				}
				for _, e := range st.Deps.Edges {
					arrow := "-->"
					if !e.Detected {
						arrow = "-.->"
					}
					fmt.Fprintf(&b, "  %s %s %s\n", strings.ReplaceAll(e.From, "-", "_"), arrow, strings.ReplaceAll(e.To, "-", "_"))
				}
			case "text":
				for _, c := range st.Manifest.Components() {
					var to []string
					for _, e := range st.Deps.Edges {
						if e.From == c.ID {
							note := ""
							if !e.Detected {
								note = " (declared, not used)"
							}
							to = append(to, e.To+note)
						}
					}
					if len(to) == 0 {
						fmt.Fprintf(&b, "%s  (no dependencies)\n", c.ID)
					} else {
						fmt.Fprintf(&b, "%s -> %s\n", c.ID, strings.Join(to, ", "))
					}
				}
			default:
				return fmt.Errorf("unknown format %q (use text or mermaid)", format)
			}
			ids := []string{}
			for _, c := range st.Manifest.Components() {
				ids = append(ids, c.ID)
			}
			emit(map[string]any{"components": ids, "edges": st.Deps.Edges}, b.String())
			return nil
		},
	}
	cmd.Flags().StringVar(&format, "format", "text", "text or mermaid")
	return cmd
}

func lockCmd() *cobra.Command {
	var mode string
	cmd := &cobra.Command{
		Use:   "lock <component>",
		Short: "Set a component's lock mode in svp.yaml",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := rewrite(func(d []byte) ([]byte, error) { return manifest.SetLock(d, args[0], mode) }); err != nil {
				return err
			}
			emit(map[string]string{"component": args[0], "lock": mode},
				fmt.Sprintf("%s is now %s in svp.yaml.\nThis is a manifest change: it takes effect once a protocol owner merges it.\n", args[0], mode))
			return nil
		},
	}
	cmd.Flags().StringVar(&mode, "mode", manifest.LockReadOnly, "read-only, approval-required or unlocked")
	return cmd
}

func unlockCmd() *cobra.Command {
	var to, expires, reason string
	cmd := &cobra.Command{
		Use:   "unlock <component>",
		Short: "Request a dated grant that lets one actor modify a locked component",
		Long: "Adds a grant to svp.yaml. The lock mode does not change, and the grant ends on its own\n" +
			"after the expiry date. It takes effect once a protocol owner merges it.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if to == "" || expires == "" || reason == "" {
				return errors.New("--to, --expires and --reason are all required")
			}
			if _, err := time.Parse("2006-01-02", expires); err != nil {
				return fmt.Errorf("--expires %q must be a date like 2026-12-31", expires)
			}
			g := manifest.Grant{Component: args[0], To: to, Expires: expires, Reason: reason}
			if err := rewrite(func(d []byte) ([]byte, error) { return manifest.AddGrant(d, g) }); err != nil {
				return err
			}
			emit(g, fmt.Sprintf("Grant written: %s may modify %s until %s.\nIt takes effect once a protocol owner merges this manifest change.\n", to, args[0], expires))
			return nil
		},
	}
	cmd.Flags().StringVar(&to, "to", "", "actor receiving the grant")
	cmd.Flags().StringVar(&expires, "expires", "", "last valid day, YYYY-MM-DD")
	cmd.Flags().StringVar(&reason, "reason", "", "why the modification is needed")
	return cmd
}

func featureCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "feature", Short: "Register or remove features"}
	var path, visibility, license string
	add := &cobra.Command{
		Use:   "add <id>",
		Short: "Create a feature directory and register it",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := args[0]
			m, _, err := manifest.Load(rootDir)
			if err != nil {
				return err
			}
			if path == "" {
				path = "features/" + id
			}
			p, err := manifest.NormalizePath(path)
			if err != nil {
				return fmt.Errorf("--path %q: %w", path, err)
			}
			if visibility != manifest.Public && visibility != manifest.Private {
				return fmt.Errorf("--visibility must be public or private")
			}
			if license == "" {
				license = manifest.Proprietary
			}
			if visibility == manifest.Public && license == manifest.Proprietary {
				return errors.New("a public feature needs --license <SPDX identifier>, for example MIT or Apache-2.0")
			}
			c := manifest.Component{ID: id, Version: "0.1.0", Path: p, Lock: manifest.LockUnlocked, Visibility: visibility, License: license}
			if fv, err := semver.StrictNewVersion(m.Foundation.Version); err == nil {
				c.FoundationCompat = fmt.Sprintf(">=%s <%d.0.0", fv.String(), fv.Major()+1)
			}
			if err := rewrite(func(d []byte) ([]byte, error) { return manifest.AddFeature(d, c) }); err != nil {
				return err
			}
			dir := filepath.Join(rootDir, filepath.FromSlash(p))
			if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
				return err
			}
			if visibility == manifest.Public {
				lic := filepath.Join(dir, "LICENSE")
				if _, err := os.Stat(lic); errors.Is(err, os.ErrNotExist) {
					text := fmt.Sprintf("SPDX-License-Identifier: %s\n\nReplace this placeholder with the full text of the %s licence.\n", license, license)
					if err := os.WriteFile(lic, []byte(text), 0o644); err != nil {
						return err
					}
				}
			}
			emit(map[string]string{"id": id, "path": p, "version": c.Version, "visibility": visibility, "license": license},
				fmt.Sprintf("Registered feature %q at %s (%s, %s).\nWrite its code under %s/, importing only published interfaces, then run `svp validate`.\n", id, p, visibility, license, p))
			return nil
		},
	}
	add.Flags().StringVar(&path, "path", "", "feature directory (default features/<id>)")
	add.Flags().StringVar(&visibility, "visibility", manifest.Private, "public or private")
	add.Flags().StringVar(&license, "license", "", "SPDX licence identifier (required when public)")

	remove := &cobra.Command{
		Use:   "remove <id>",
		Short: "Check nothing depends on a feature, then delete and unregister it",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := args[0]
			st, err := validate.LoadState(rootDir)
			if err != nil {
				return err
			}
			c := st.Manifest.Features[id]
			if c == nil {
				return fmt.Errorf("no feature with id %q", id)
			}
			var dependents []string
			for _, e := range st.Deps.Edges {
				if e.To == id {
					dependents = append(dependents, e.From)
				}
			}
			if len(dependents) > 0 {
				return fmt.Errorf("cannot remove %q: %s depend(s) on it", id, strings.Join(dependents, ", "))
			}
			if dirty, err := st.Repo.DirtyUnder(c.Path); err != nil {
				return err
			} else if dirty {
				return fmt.Errorf("cannot remove %q: %s has uncommitted changes that would be lost", id, c.Path)
			}
			if err := rewrite(func(d []byte) ([]byte, error) { return manifest.RemoveFeature(d, id) }); err != nil {
				return err
			}
			if err := os.RemoveAll(filepath.Join(rootDir, filepath.FromSlash(c.Path))); err != nil {
				return err
			}
			emit(map[string]string{"removed": id, "path": c.Path},
				fmt.Sprintf("Removed feature %q and deleted %s (recoverable from git).\nRun `svp validate` and the foundation's tests to confirm it still operates.\n", id, c.Path))
			return nil
		},
	}
	cmd.AddCommand(add, remove)
	return cmd
}

func versionCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "version", Short: "Manage component versions"}
	cmd.AddCommand(&cobra.Command{
		Use:   "bump <component|project> <major|minor|patch>",
		Short: "Increment one component's version and nothing else",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			var from, to string
			err := rewrite(func(d []byte) ([]byte, error) {
				cur, err := manifest.CurrentVersion(d, args[0])
				if err != nil {
					return nil, err
				}
				next, err := manifest.BumpVersion(cur, args[1])
				if err != nil {
					return nil, err
				}
				from, to = cur, next
				return manifest.SetVersion(d, args[0], next)
			})
			if err != nil {
				return err
			}
			emit(map[string]string{"component": args[0], "from": from, "to": to}, fmt.Sprintf("%s: %s -> %s\n", args[0], from, to))
			return nil
		},
	})
	return cmd
}

func exportCmd() *cobra.Command {
	var out string
	cmd := &cobra.Command{
		Use:   "export",
		Short: "Write the public surface: public components plus the interfaces of private ones",
		Long: "Writes the tree that is safe to publish: every public component in full, the published\n" +
			"interface paths of private components, files matching protocol.public_paths, and a manifest\n" +
			"rewritten as a public view.\n\n" +
			"Marking a component private does not hide it inside a repository that is itself public.\n" +
			"Privacy comes from publishing this export instead of the full tree.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if out == "" {
				return errors.New("--out <dir> is required")
			}
			files, err := export.Run(rootDir, out, validate.Now())
			if err != nil {
				return err
			}
			emit(map[string]any{"out": out, "files": files},
				fmt.Sprintf("Exported %d file(s) to %s.\nPrivate components are represented only by their published interfaces.\n", len(files), out))
			return nil
		},
	}
	cmd.Flags().StringVar(&out, "out", "", "empty directory outside the governed root")
	return cmd
}
