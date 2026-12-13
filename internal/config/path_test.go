package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// setupSymlinkTree builds:
//
//	root/real/sub/          (directory)
//	root/real/prompt.txt    (file, "prompt")
//	root/linkRel -> real/sub        (relative symlink)
//	root/linkAbs -> root/real/sub   (absolute symlink)
//	root/fileLink -> real/prompt.txt (relative file symlink, dangling-free)
//	root/dangling -> real/missing.txt (dangling file symlink)
func setupSymlinkTree(t *testing.T) (root, realDir, subDir, prompt string) {
	t.Helper()
	root = t.TempDir()
	// Resolve prefixes such as macOS /var -> /private/var so expected
	// values below are already in canonical form.
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	realDir = filepath.Join(root, "real")
	subDir = filepath.Join(realDir, "sub")
	if err := os.MkdirAll(subDir, 0o750); err != nil {
		t.Fatal(err)
	}
	prompt = filepath.Join(realDir, "prompt.txt")
	if err := os.WriteFile(prompt, []byte("prompt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("real", "sub"), filepath.Join(root, "linkRel")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(subDir, filepath.Join(root, "linkAbs")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("real", "prompt.txt"), filepath.Join(root, "fileLink")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("real", "missing.txt"), filepath.Join(root, "dangling")); err != nil {
		t.Fatal(err)
	}
	return root, realDir, subDir, prompt
}

func TestCanonicalPathSymlinkTraversalDotDot(t *testing.T) {
	root, realDir, subDir, prompt := setupSymlinkTree(t)
	sep := string(filepath.Separator)
	linkRel := filepath.Join(root, "linkRel")
	linkAbs := filepath.Join(root, "linkAbs")

	tests := []struct {
		name string
		path string
		want string
	}{
		{
			// Astra case: link -> real/sub, so link/../prompt.txt
			// names real/prompt.txt once the symlink is resolved
			// before ".." is applied. filepath.Abs would clean it
			// lexically to root/prompt.txt instead.
			name: "relative symlink then dotdot",
			path: linkRel + sep + ".." + sep + "prompt.txt",
			want: prompt,
		},
		{
			name: "absolute symlink then dotdot",
			path: linkAbs + sep + ".." + sep + "prompt.txt",
			want: prompt,
		},
		{
			name: "missing leaf under symlinked dir",
			path: filepath.Join(linkRel, "out.json"),
			want: filepath.Join(subDir, "out.json"),
		},
		{
			name: "missing intermediate then dotdot",
			path: root + sep + "missing" + sep + ".." + sep + "real" + sep + "prompt.txt",
			want: prompt,
		},
		{
			name: "dot and empty components",
			path: root + sep + "." + sep + sep + "real" + sep + "prompt.txt",
			want: prompt,
		},
		{
			name: "dotdot at root stays at root",
			path: sep + ".." + sep + "..",
			want: sep,
		},
		{
			name: "final file symlink",
			path: filepath.Join(root, "fileLink"),
			want: prompt,
		},
		{
			name: "dangling file symlink",
			path: filepath.Join(root, "dangling"),
			want: filepath.Join(realDir, "missing.txt"),
		},
		{
			name: "traversal through file symlink then dotdot",
			path: filepath.Join(root, "fileLink") + sep + ".." + sep + "other.txt",
			want: filepath.Join(realDir, "other.txt"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := CanonicalPath(tt.path)
			if err != nil {
				t.Fatalf("CanonicalPath(%q) error = %v", tt.path, err)
			}
			if got != tt.want {
				t.Errorf("CanonicalPath(%q) = %q, want %q", tt.path, got, tt.want)
			}
		})
	}
}

func TestCanonicalPathRelativeAndErrors(t *testing.T) {
	root, _, _, prompt := setupSymlinkTree(t)
	sep := string(filepath.Separator)
	t.Chdir(root)

	got, err := CanonicalPath("linkRel" + sep + ".." + sep + "prompt.txt")
	if err != nil {
		t.Fatalf("CanonicalPath(relative) error = %v", err)
	}
	if got != prompt {
		t.Errorf("CanonicalPath(relative link/../prompt.txt) = %q, want %q", got, prompt)
	}

	// Symlink loop must fail with the expansion-limit error.
	if err := os.Symlink("loopB", filepath.Join(root, "loopA")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("loopA", filepath.Join(root, "loopB")); err != nil {
		t.Fatal(err)
	}
	if _, err := CanonicalPath(filepath.Join(root, "loopA")); err == nil || !strings.Contains(err.Error(), "too many levels of symbolic links") {
		t.Errorf("CanonicalPath(loop) err = %v, want too-many-links error", err)
	}

	// getwd failure propagates.
	origGetwd := getwd
	t.Cleanup(func() { getwd = origGetwd })
	getwd = func() (string, error) { return "", errors.New("getwd failed") }
	if _, err := CanonicalPath("relative.txt"); err == nil || !strings.Contains(err.Error(), "getwd failed") {
		t.Errorf("CanonicalPath() with failing getwd err = %v, want getwd failed", err)
	}
	if _, err := CollisionKey("relative.txt"); err == nil || !strings.Contains(err.Error(), "getwd failed") {
		t.Errorf("CollisionKey() with failing getwd err = %v, want getwd failed", err)
	}
	getwd = origGetwd

	// readlink failure propagates.
	origReadlink := readlinkPath
	t.Cleanup(func() { readlinkPath = origReadlink })
	readlinkPath = func(string) (string, error) { return "", errors.New("readlink failed") }
	if _, err := CanonicalPath(filepath.Join(root, "linkRel")); err == nil || !strings.Contains(err.Error(), "readlink failed") {
		t.Errorf("CanonicalPath() with failing readlink err = %v, want readlink failed", err)
	}
	readlinkPath = origReadlink
}

func TestCollisionKeyCaseSensitivity(t *testing.T) {
	dir := t.TempDir()
	prompt := filepath.Join(dir, "p.txt")
	if err := os.WriteFile(prompt, []byte("prompt"), 0o600); err != nil {
		t.Fatal(err)
	}

	origProbe := dirCaseInsensitive
	t.Cleanup(func() { dirCaseInsensitive = origProbe })

	t.Run("case-insensitive volume folds case", func(t *testing.T) {
		dirCaseInsensitive = func(string) bool { return true }
		lower, err := CollisionKey(filepath.Join(dir, "out.json"))
		if err != nil {
			t.Fatal(err)
		}
		upper, err := CollisionKey(filepath.Join(dir, "OUT.json"))
		if err != nil {
			t.Fatal(err)
		}
		if lower != upper {
			t.Errorf("keys differ on case-insensitive volume: %q vs %q", lower, upper)
		}
		jobs := []Job{
			{PromptFile: prompt, OutFile: filepath.Join(dir, "out.json")},
			{PromptFile: prompt, OutFile: filepath.Join(dir, "OUT.json")},
		}
		if err := ValidateJobs(jobs); err == nil || !strings.Contains(err.Error(), "duplicates") {
			t.Errorf("ValidateJobs(case pair) err = %v, want duplicates error", err)
		}
	})

	t.Run("case-sensitive volume keeps distinct names", func(t *testing.T) {
		dirCaseInsensitive = func(string) bool { return false }
		lower, err := CollisionKey(filepath.Join(dir, "out.json"))
		if err != nil {
			t.Fatal(err)
		}
		upper, err := CollisionKey(filepath.Join(dir, "OUT.json"))
		if err != nil {
			t.Fatal(err)
		}
		if lower == upper {
			t.Errorf("keys collide on case-sensitive volume: %q", lower)
		}
		jobs := []Job{
			{PromptFile: prompt, OutFile: filepath.Join(dir, "out.json")},
			{PromptFile: prompt, OutFile: filepath.Join(dir, "OUT.json")},
		}
		if err := ValidateJobs(jobs); err != nil {
			t.Errorf("ValidateJobs(case pair, sensitive) err = %v, want nil", err)
		}
	})
	dirCaseInsensitive = origProbe
}

func TestCollisionKeyHardLink(t *testing.T) {
	dir := t.TempDir()
	orig := filepath.Join(dir, "orig.txt")
	if err := os.WriteFile(orig, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	hard := filepath.Join(dir, "hard.txt")
	if err := os.Link(orig, hard); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	keyOrig, err := CollisionKey(orig)
	if err != nil {
		t.Fatal(err)
	}
	keyHard, err := CollisionKey(hard)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := fileIdentityOf(orig); ok {
		if keyOrig != keyHard {
			t.Errorf("hard links do not collide: %q vs %q", keyOrig, keyHard)
		}
	} else if keyOrig == keyHard {
		t.Errorf("hard links collide without inode identity: %q", keyOrig)
	}
	// Distinct files must not collide via identity.
	other := filepath.Join(dir, "other.txt")
	if err := os.WriteFile(other, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	keyOther, err := CollisionKey(other)
	if err != nil {
		t.Fatal(err)
	}
	if keyOther == keyOrig {
		t.Errorf("distinct files share collision key %q", keyOrig)
	}
}

func TestCollisionKeyMissingDirsAndProbeFallbacks(t *testing.T) {
	dir := t.TempDir()

	// Missing intermediate directories: probing falls back to the
	// nearest existing ancestor and the key still resolves.
	origProbe := dirCaseInsensitive
	t.Cleanup(func() { dirCaseInsensitive = origProbe })
	dirCaseInsensitive = func(string) bool { return false }
	key, err := CollisionKey(filepath.Join(dir, "missing", "sub", "out.json"))
	if err != nil {
		t.Fatalf("CollisionKey(missing dirs) error = %v", err)
	}
	if !strings.Contains(key, "out.json") {
		t.Errorf("CollisionKey(missing dirs) = %q, want it to name out.json", key)
	}
	dirCaseInsensitive = origProbe

	// stat always failing walks to the root and stops there.
	origStat := statPath
	t.Cleanup(func() { statPath = origStat })
	statPath = func(string) (os.FileInfo, error) { return nil, errors.New("stat failed") }
	dirCaseInsensitive = func(string) bool { return false }
	if _, err := CollisionKey(filepath.Join(dir, "out.json")); err != nil {
		t.Fatalf("CollisionKey(stat failing) error = %v, want root fallback", err)
	}
	statPath = origStat
	dirCaseInsensitive = origProbe

	// Real probe against a regular file as directory cannot create
	// the probe file and must conservatively report insensitive.
	regular := filepath.Join(dir, "regular.txt")
	if err := os.WriteFile(regular, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !probeDirCaseInsensitive(regular) {
		t.Error("probeDirCaseInsensitive(regular file) = false, want conservative true")
	}
	// Real probe against a real directory runs the lookup path; the
	// result is volume-dependent, so only assert it returns and
	// cleans up after itself.
	_ = probeDirCaseInsensitive(dir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "AgFbC-PrObE-") || strings.HasPrefix(e.Name(), "agfbc-probe-") {
			t.Errorf("probe file %q left behind in %s", e.Name(), dir)
		}
	}
}
