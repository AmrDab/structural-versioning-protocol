// Package export writes the public surface of a governed tree: public components in full,
// the published interfaces of private ones, and a manifest rewritten as a public view.
package export

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/bmatcuk/doublestar/v4"

	"github.com/AmrDab/structural-versioning-protocol/internal/gitx"
	"github.com/AmrDab/structural-versioning-protocol/internal/manifest"
	"github.com/AmrDab/structural-versioning-protocol/internal/report"
	"github.com/AmrDab/structural-versioning-protocol/internal/validate"
)

// isPublic decides whether one path of the full tree belongs to the public surface.
func isPublic(m *manifest.Manifest, p string) bool {
	if p == manifest.FileName {
		return true
	}
	if c := m.Owner(p); c != nil {
		return c.Visibility == manifest.Public || m.IsInterface(c, p)
	}
	for _, g := range m.PublicPaths {
		if ok, _ := doublestar.Match(g, p); ok {
			return true
		}
	}
	return false
}

// Run exports the committed tree at HEAD into out and returns the files written.
func Run(root, out string, now time.Time) ([]string, error) {
	repo, err := gitx.Open(root)
	if err != nil {
		return nil, err
	}
	if !repo.HasHead() {
		return nil, errors.New("nothing is committed yet; export publishes the committed tree")
	}
	if dirty, err := repo.DirtyUnder("."); err != nil {
		return nil, err
	} else if dirty {
		return nil, errors.New("the working tree has uncommitted changes; commit or stash them so the export matches a commit")
	}
	data, ok, err := repo.FileAt("HEAD", manifest.FileName)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("no %s committed in %s", manifest.FileName, root)
	}
	m, err := manifest.Parse(data)
	if err != nil {
		return nil, err
	}
	if m.View == manifest.ViewPublic {
		return nil, errors.New("this tree is already a public view; export runs on the full tree")
	}
	rep, err := validate.Run(validate.Options{Root: root, Now: now})
	if err != nil {
		return nil, err
	}
	if rep.Status == report.StatusFail {
		return nil, fmt.Errorf("validation fails (%d violation(s)); fix them before exporting — run `svp validate`", len(rep.Violations))
	}
	publicManifest, err := manifest.PublicView(data)
	if err != nil {
		return nil, err
	}

	absOut, err := filepath.Abs(out)
	if err != nil {
		return nil, err
	}
	if rel, err := filepath.Rel(repo.Root, absOut); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, errors.New("the output directory must be outside the governed root")
	}
	if entries, err := os.ReadDir(absOut); err == nil && len(entries) > 0 {
		return nil, fmt.Errorf("%s is not empty", out)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	files, err := repo.FilesAt("HEAD")
	if err != nil {
		return nil, err
	}
	var written []string
	for _, f := range files {
		if !isPublic(m, f) {
			continue
		}
		content := publicManifest
		if f != manifest.FileName {
			if content, _, err = repo.FileAt("HEAD", f); err != nil {
				return nil, err
			}
		}
		dst := filepath.Join(absOut, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(dst, content, 0o644); err != nil {
			return nil, err
		}
		written = append(written, f)
	}

	// Independent re-check of what actually landed on disk.
	err = filepath.WalkDir(absOut, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(absOut, p)
		if err != nil {
			return err
		}
		if rel = filepath.ToSlash(rel); !isPublic(m, rel) {
			return fmt.Errorf("private path %s reached the export", rel)
		}
		return nil
	})
	if err != nil {
		os.RemoveAll(absOut)
		return nil, fmt.Errorf("export aborted and removed: %w", err)
	}
	return written, nil
}
