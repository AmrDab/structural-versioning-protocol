package gitx

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "config", "core.autocrlf", "false")
	return dir
}

func commit(t *testing.T, dir, msg string) string {
	t.Helper()
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", msg)
	return git(t, dir, "rev-parse", "HEAD")
}

func find(changes []Change, path string) *Change {
	for i := range changes {
		if changes[i].Path == path {
			return &changes[i]
		}
	}
	return nil
}

func TestChangesBetween(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "keep.txt", "1")
	write(t, dir, "mod.txt", "1")
	write(t, dir, "del.txt", "1")
	write(t, dir, "old name.txt", "same content that is long enough to be detected as a rename")
	base := commit(t, dir, "base")
	write(t, dir, "mod.txt", "2")
	write(t, dir, "add.txt", "1")
	write(t, dir, "sub/a b é.ts", "x")
	os.Remove(filepath.Join(dir, "del.txt"))
	os.Rename(filepath.Join(dir, "old name.txt"), filepath.Join(dir, "new name.txt"))
	head := commit(t, dir, "head")

	r, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	changes, outside, err := r.ChangesBetween(base, head)
	if err != nil {
		t.Fatal(err)
	}
	if outside != 0 {
		t.Errorf("outside = %d", outside)
	}
	want := map[string]byte{"mod.txt": 'M', "add.txt": 'A', "del.txt": 'D', "sub/a b é.ts": 'A', "old name.txt": 'D', "new name.txt": 'A'}
	if len(changes) != len(want) {
		t.Errorf("got %d changes: %+v", len(changes), changes)
	}
	for p, s := range want {
		c := find(changes, p)
		if c == nil || c.Status != s {
			t.Errorf("%s: got %+v, want status %c", p, c, s)
		}
	}
	data, ok, err := r.FileAt(base, "mod.txt")
	if err != nil || !ok || string(data) != "1" {
		t.Errorf("FileAt base: %q %v %v", data, ok, err)
	}
	if _, ok, _ := r.FileAt(base, "add.txt"); ok {
		t.Errorf("add.txt must not exist at base")
	}
	if _, err := r.Resolve("no-such-ref"); err == nil {
		t.Errorf("Resolve of a missing ref must fail")
	}
}

func TestNestedRoot(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "tool/main.go", "1")
	write(t, dir, "app/core/a.ts", "1")
	base := commit(t, dir, "base")
	write(t, dir, "tool/main.go", "2")
	write(t, dir, "app/core/a.ts", "2")
	head := commit(t, dir, "head")

	r, err := Open(filepath.Join(dir, "app"))
	if err != nil {
		t.Fatal(err)
	}
	changes, outside, err := r.ChangesBetween(base, head)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 1 || changes[0].Path != "core/a.ts" || outside != 1 {
		t.Errorf("changes %+v outside %d", changes, outside)
	}
	files, err := r.FilesAt(head)
	if err != nil || len(files) != 1 || files[0] != "core/a.ts" {
		t.Errorf("FilesAt: %v %v", files, err)
	}
	if _, ok, _ := r.FileAt(head, "core/a.ts"); !ok {
		t.Errorf("FileAt with prefix failed")
	}
}

func TestWorktree(t *testing.T) {
	dir := newRepo(t)
	r, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if r.HasHead() {
		t.Errorf("a new repository has no HEAD")
	}
	write(t, dir, ".gitignore", "ignored.txt\n")
	write(t, dir, "a.txt", "1")
	write(t, dir, "gone.txt", "1")
	commit(t, dir, "base")
	write(t, dir, "a.txt", "2")
	write(t, dir, "untracked.txt", "1")
	write(t, dir, "ignored.txt", "1")
	write(t, dir, "staged.txt", "1")
	git(t, dir, "add", "staged.txt")
	os.Remove(filepath.Join(dir, "gone.txt"))

	changes, _, err := r.ChangesWorktree()
	if err != nil {
		t.Fatal(err)
	}
	for p, s := range map[string]byte{"a.txt": 'M', "untracked.txt": 'A', "staged.txt": 'A', "gone.txt": 'D'} {
		if c := find(changes, p); c == nil || c.Status != s {
			t.Errorf("%s: got %+v", p, c)
		}
	}
	if find(changes, "ignored.txt") != nil {
		t.Errorf("ignored files are not changes")
	}
	files, err := r.WorktreeFiles()
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(files, ",")
	if strings.Contains(joined, "ignored.txt") || strings.Contains(joined, "gone.txt") || !strings.Contains(joined, "untracked.txt") {
		t.Errorf("WorktreeFiles: %v", files)
	}
	if dirty, _ := r.DirtyUnder("a.txt"); !dirty {
		t.Errorf("a.txt is dirty")
	}
	if dirty, _ := r.DirtyUnder(".gitignore"); dirty {
		t.Errorf(".gitignore is clean")
	}
}

func TestSymlinkMode(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "a.txt", "1")
	base := commit(t, dir, "base")
	// Record a symlink entry directly so the test does not need OS symlink support.
	cmd := exec.Command("git", "hash-object", "-w", "--stdin")
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader("../outside")
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	git(t, dir, "update-index", "--add", "--cacheinfo", "120000,"+strings.TrimSpace(string(out))+",link")
	git(t, dir, "commit", "-q", "-m", "link")
	r, _ := Open(dir)
	changes, _, err := r.ChangesBetween(base, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if c := find(changes, "link"); c == nil || !c.Symlink {
		t.Errorf("symlink not detected: %+v", changes)
	}
}

func TestOpenOutsideRepo(t *testing.T) {
	if _, err := Open(t.TempDir()); err == nil {
		t.Skip("temp dir is inside a git repository on this machine")
	}
}

func TestMergeBase(t *testing.T) {
	dir := newRepo(t)
	write(t, dir, "a.txt", "1")
	base := commit(t, dir, "base")
	git(t, dir, "checkout", "-q", "-b", "feature")
	write(t, dir, "b.txt", "1")
	commit(t, dir, "feature")
	git(t, dir, "checkout", "-q", "main")
	write(t, dir, "c.txt", "1")
	commit(t, dir, "main moves on")
	r, _ := Open(dir)
	mb, err := r.MergeBase("main", "feature")
	if err != nil || mb != base {
		t.Errorf("merge base %q, want %q (%v)", mb, base, err)
	}
}
