// Package gitx reads what SVP needs from git: changed paths and file contents at a ref.
package gitx

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// Change is one changed path, relative to the governed root.
type Change struct {
	Path    string
	Status  byte // 'A', 'M' or 'D'
	Symlink bool
	Gitlink bool // a submodule entry: code that lives in another repository
}

// Repo is a git repository seen from a governed root, which may be a subdirectory.
type Repo struct {
	Root   string // absolute path of the governed root
	Top    string // absolute path of the repository top level
	Prefix string // Root relative to Top with a trailing slash, or "" when they are the same
}

// Open finds the repository that contains root.
func Open(root string) (*Repo, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	out, err := run(abs, "rev-parse", "--show-toplevel", "--show-prefix")
	if err != nil {
		return nil, fmt.Errorf("%s is not inside a git repository", root)
	}
	lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	r := &Repo{Root: abs, Top: filepath.FromSlash(strings.TrimSpace(lines[0]))}
	if len(lines) > 1 {
		r.Prefix = strings.TrimSpace(lines[1])
	}
	// git reports the prefix after resolving links. If the root is reached through a link
	// inside the repository, the tree being judged is not the one the path names, and the
	// policy for that path would silently not apply.
	if lex, ok := lexicalPrefix(abs); ok && !strings.EqualFold(strings.Trim(lex, "/"), strings.Trim(r.Prefix, "/")) {
		return nil, fmt.Errorf("%s is reached through a symbolic link or junction inside the repository (git sees it as %q); refusing to validate a redirected root", root, strings.Trim(r.Prefix, "/"))
	}
	return r, nil
}

// lexicalPrefix finds the repository top by walking up from abs without resolving links,
// and returns abs relative to it.
func lexicalPrefix(abs string) (string, bool) {
	dir := abs
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			rel, err := filepath.Rel(dir, abs)
			if err != nil {
				return "", false
			}
			if rel == "." {
				rel = ""
			}
			return filepath.ToSlash(rel), true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

func run(dir string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-c", "core.quotepath=false"}, args...)...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %s", strings.Join(args, " "), strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

func (r *Repo) git(args ...string) ([]byte, error) { return run(r.Top, args...) }

// HasHead reports whether the repository has at least one commit.
func (r *Repo) HasHead() bool {
	_, err := r.git("rev-parse", "--verify", "--quiet", "HEAD^{commit}")
	return err == nil
}

// Resolve turns a ref into a commit id.
func (r *Repo) Resolve(ref string) (string, error) {
	out, err := r.git("rev-parse", "--verify", "--quiet", ref+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("git ref %q does not exist", ref)
	}
	return strings.TrimSpace(string(out)), nil
}

// MergeBase returns the common ancestor of two refs.
func (r *Repo) MergeBase(a, b string) (string, error) {
	out, err := r.git("merge-base", a, b)
	if err != nil {
		return "", fmt.Errorf("%q and %q share no history", a, b)
	}
	return strings.TrimSpace(string(out)), nil
}

// local maps a repository path to a root-relative one; ok is false outside the root.
func (r *Repo) local(p string) (string, bool) {
	if r.Prefix == "" {
		return p, true
	}
	if strings.HasPrefix(p, r.Prefix) {
		return p[len(r.Prefix):], true
	}
	return "", false
}

// parseRaw reads `git diff --raw -z --no-renames` output.
func (r *Repo) parseRaw(out []byte) ([]Change, int) {
	var changes []Change
	outside := 0
	fields := strings.Split(string(out), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		meta := strings.Fields(strings.TrimPrefix(fields[i], ":"))
		if len(meta) < 5 {
			continue
		}
		p, ok := r.local(fields[i+1])
		if !ok {
			outside++
			continue
		}
		status := meta[4][0]
		if status != 'A' && status != 'D' {
			status = 'M'
		}
		changes = append(changes, Change{Path: p, Status: status,
			Symlink: meta[0] == "120000" || meta[1] == "120000",
			Gitlink: meta[0] == "160000" || meta[1] == "160000"})
	}
	return changes, outside
}

// ChangesBetween lists paths that differ between two commits.
func (r *Repo) ChangesBetween(base, head string) ([]Change, int, error) {
	out, err := r.git("diff", "--raw", "-z", "--no-renames", "--no-abbrev", base, head)
	if err != nil {
		return nil, 0, err
	}
	c, outside := r.parseRaw(out)
	return sorted(c), outside, nil
}

// ChangesWorktree lists staged, unstaged and untracked (not ignored) changes against HEAD.
func (r *Repo) ChangesWorktree() ([]Change, int, error) {
	var changes []Change
	outside := 0
	if r.HasHead() {
		out, err := r.git("diff", "--raw", "-z", "--no-renames", "--no-abbrev", "HEAD")
		if err != nil {
			return nil, 0, err
		}
		changes, outside = r.parseRaw(out)
	} else {
		out, err := r.git("ls-files", "-z", "--cached")
		if err != nil {
			return nil, 0, err
		}
		for _, f := range splitZ(out) {
			if p, ok := r.local(f); ok {
				changes = append(changes, Change{Path: p, Status: 'A'})
			} else {
				outside++
			}
		}
	}
	out, err := r.git("ls-files", "-z", "--others", "--exclude-standard")
	if err != nil {
		return nil, 0, err
	}
	for _, f := range splitZ(out) {
		if p, ok := r.local(f); ok {
			changes = append(changes, Change{Path: p, Status: 'A'})
		} else {
			outside++
		}
	}
	return sorted(changes), outside, nil
}

func sorted(c []Change) []Change {
	sort.Slice(c, func(i, j int) bool { return c[i].Path < c[j].Path })
	return c
}

func splitZ(out []byte) []string {
	var res []string
	for _, f := range strings.Split(string(out), "\x00") {
		if f != "" {
			res = append(res, f)
		}
	}
	return res
}

// FileAt returns a root-relative file's content at a ref; ok is false when it does not exist there.
func (r *Repo) FileAt(ref, path string) ([]byte, bool, error) {
	full := r.Prefix + path
	if _, err := r.git("cat-file", "-e", ref+":"+full); err != nil {
		return nil, false, nil
	}
	out, err := r.git("show", ref+":"+full)
	if err != nil {
		return nil, false, err
	}
	return out, true, nil
}

// FilesAt lists root-relative files in the tree of a ref.
func (r *Repo) FilesAt(ref string) ([]string, error) {
	args := []string{"ls-tree", "-r", "-z", "--name-only", "--full-tree", ref}
	if r.Prefix != "" {
		args = append(args, "--", strings.TrimSuffix(r.Prefix, "/"))
	}
	out, err := r.git(args...)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, f := range splitZ(out) {
		if p, ok := r.local(f); ok {
			files = append(files, p)
		}
	}
	sort.Strings(files)
	return files, nil
}

// WorktreeFiles lists root-relative files on disk that git tracks or would track (not ignored).
func (r *Repo) WorktreeFiles() ([]string, error) {
	out, err := run(r.Root, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return nil, err
	}
	deleted, err := run(r.Root, "ls-files", "-z", "--deleted")
	if err != nil {
		return nil, err
	}
	gone := map[string]bool{}
	for _, f := range splitZ(deleted) {
		gone[f] = true
	}
	seen := map[string]bool{}
	var files []string
	for _, f := range splitZ(out) {
		if !gone[f] && !seen[f] {
			seen[f] = true
			files = append(files, f)
		}
	}
	sort.Strings(files)
	return files, nil
}

// DirtyUnder reports whether a root-relative path has uncommitted or untracked changes.
func (r *Repo) DirtyUnder(path string) (bool, error) {
	out, err := run(r.Root, "status", "--porcelain", "-z", "--", path)
	if err != nil {
		return false, err
	}
	return len(out) > 0, nil
}

// ErrNoRepo is returned by callers that need a repository and have none.
var ErrNoRepo = errors.New("not a git repository")
