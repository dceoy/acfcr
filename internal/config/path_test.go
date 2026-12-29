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

func TestCanonicalParentPathRetainsLeaf(t *testing.T) {
	root, realDir, subDir, prompt := setupSymlinkTree(t)
	sep := string(filepath.Separator)

	tests := []struct {
		name string
		path string
		want string
	}{
		{
			name: "final file symlink retained",
			path: filepath.Join(root, "fileLink"),
			want: filepath.Join(root, "fileLink"),
		},
		{
			name: "dangling file symlink retained",
			path: filepath.Join(root, "dangling"),
			want: filepath.Join(root, "dangling"),
		},
		{
			name: "final symlink with trailing dot retained",
			path: filepath.Join(root, "fileLink") + sep + ".",
			want: filepath.Join(root, "fileLink"),
		},
		{
			name: "missing leaf under symlinked dir",
			path: filepath.Join(root, "linkRel", "out.json"),
			want: filepath.Join(subDir, "out.json"),
		},
		{
			name: "symlink then dotdot parent before leaf",
			path: root + sep + "linkRel" + sep + ".." + sep + "prompt.txt",
			want: prompt,
		},
		{
			name: "traversal through file symlink then dotdot",
			path: filepath.Join(root, "fileLink") + sep + ".." + sep + "other.txt",
			want: filepath.Join(realDir, "other.txt"),
		},
		{
			name: "regular file leaf",
			path: prompt,
			want: prompt,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := CanonicalParentPath(tt.path)
			if err != nil {
				t.Fatalf("CanonicalParentPath(%q) error = %v", tt.path, err)
			}
			if got != tt.want {
				t.Errorf("CanonicalParentPath(%q) = %q, want %q", tt.path, got, tt.want)
			}
		})
	}

	t.Run("relative final symlink retained", func(t *testing.T) {
		t.Chdir(root)
		got, err := CanonicalParentPath("fileLink")
		if err != nil {
			t.Fatalf("CanonicalParentPath(relative) error = %v", err)
		}
		if want := filepath.Join(root, "fileLink"); got != want {
			t.Errorf("CanonicalParentPath(fileLink) = %q, want %q", got, want)
		}
	})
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

func TestCollisionKeyUnicodeNormalization(t *testing.T) {
	dir := t.TempDir()
	prompt := filepath.Join(dir, "p.txt")
	if err := os.WriteFile(prompt, []byte("prompt"), 0o600); err != nil {
		t.Fatal(err)
	}

	origCase := dirCaseInsensitive
	origNorm := dirNormalizationInsensitive
	origFull := dirFullCaseFold
	t.Cleanup(func() {
		dirCaseInsensitive = origCase
		dirNormalizationInsensitive = origNorm
		dirFullCaseFold = origFull
	})
	setModes := func(caseInsensitive, normalizationInsensitive bool) {
		dirCaseInsensitive = func(string) bool { return caseInsensitive }
		dirNormalizationInsensitive = func(string) bool { return normalizationInsensitive }
		// Full folding also decomposes in foldName, so stub it too:
		// otherwise the host volume's real probe (positive on APFS)
		// leaks in and normalization folds even when disabled here.
		dirFullCaseFold = func(string) bool { return false }
	}
	keysCollide := func(a, b string) bool {
		t.Helper()
		keyA, err := CollisionKey(a)
		if err != nil {
			t.Fatal(err)
		}
		keyB, err := CollisionKey(b)
		if err != nil {
			t.Fatal(err)
		}
		return keyA == keyB
	}

	composed := filepath.Join(dir, "caf\u00e9.json")
	decomposed := filepath.Join(dir, "cafe\u0301.json")

	t.Run("normalization-insensitive volume folds composed and decomposed", func(t *testing.T) {
		setModes(false, true)
		if !keysCollide(composed, decomposed) {
			t.Error("composed and decomposed absent names do not collide on normalization-insensitive volume")
		}
		jobs := []Job{
			{PromptFile: prompt, OutFile: composed},
			{PromptFile: prompt, OutFile: decomposed},
		}
		if err := ValidateJobs(jobs); err == nil || !strings.Contains(err.Error(), "duplicates") {
			t.Errorf("ValidateJobs(unicode pair) err = %v, want duplicates error", err)
		}
	})

	t.Run("normalization-sensitive volume keeps names distinct", func(t *testing.T) {
		setModes(false, false)
		if keysCollide(composed, decomposed) {
			t.Error("composed and decomposed absent names collide on normalization-sensitive volume")
		}
		jobs := []Job{
			{PromptFile: prompt, OutFile: composed},
			{PromptFile: prompt, OutFile: decomposed},
		}
		if err := ValidateJobs(jobs); err != nil {
			t.Errorf("ValidateJobs(unicode pair, sensitive) err = %v, want nil", err)
		}
	})

	t.Run("case-insensitive only volume folds case but not normalization", func(t *testing.T) {
		setModes(true, false)
		if keysCollide(composed, decomposed) {
			t.Error("composed and decomposed names collide without normalization folding")
		}
		if !keysCollide(filepath.Join(dir, "caf\u00e9.json"), filepath.Join(dir, "CAF\u00c9.json")) {
			t.Error("case variants do not collide on case-insensitive volume")
		}
	})

	t.Run("case and normalization insensitive volume folds both", func(t *testing.T) {
		setModes(true, true)
		if !keysCollide(filepath.Join(dir, "CAF\u00c9.json"), decomposed) {
			t.Error("upper composed and lower decomposed names do not collide")
		}
	})

	t.Run("absent intermediate component folds", func(t *testing.T) {
		setModes(false, true)
		a := filepath.Join(dir, "caf\u00e9", "out.json")
		b := filepath.Join(dir, "cafe\u0301", "out.json")
		if !keysCollide(a, b) {
			t.Error("absent intermediate normalization variants do not collide")
		}
	})

	t.Run("hangul syllable and jamo spellings fold", func(t *testing.T) {
		setModes(false, true)
		if !keysCollide(filepath.Join(dir, "\uac00.json"), filepath.Join(dir, "\u1100\u1161.json")) {
			t.Error("hangul syllable and jamo absent names do not collide")
		}
	})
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
	// Same conservative fallback for the normalization probe, whose
	// probe file cannot be created inside a regular file.
	if !probeDirNormalizationInsensitive(regular) {
		t.Error("probeDirNormalizationInsensitive(regular file) = false, want conservative true")
	}
	// Same conservative fallback for the full-fold probe.
	if !probeDirFullCaseFold(regular) {
		t.Error("probeDirFullCaseFold(regular file) = false, want conservative true")
	}
	// Real probes against a real directory run the lookup paths; the
	// results are volume-dependent, so only assert they return and
	// clean up after themselves.
	_ = probeDirCaseInsensitive(dir)
	_ = probeDirNormalizationInsensitive(dir)
	_ = probeDirFullCaseFold(dir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "EcLaIr-PrObE-") || strings.HasPrefix(e.Name(), "eclair-probe-") {
			t.Errorf("probe file %q left behind in %s", e.Name(), dir)
		}
	}
}

func TestCollisionKeyBindMountAlias(t *testing.T) {
	root := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	dirA := filepath.Join(root, "work", "out")
	dirB := filepath.Join(root, "exports")
	for _, d := range []string{dirA, dirB} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	prompt := filepath.Join(root, "p.txt")
	if err := os.WriteFile(prompt, []byte("prompt"), 0o600); err != nil {
		t.Fatal(err)
	}

	origIdentity := fileIdentityOf
	origCase := dirCaseInsensitive
	origNorm := dirNormalizationInsensitive
	t.Cleanup(func() {
		fileIdentityOf = origIdentity
		dirCaseInsensitive = origCase
		dirNormalizationInsensitive = origNorm
	})
	// Two parent paths with the same directory identity, as when
	// /work/out is also bind-mounted at /exports.
	fileIdentityOf = func(path string) (string, bool) {
		if path == dirA || path == dirB {
			return "99:1", true
		}
		return "", false
	}
	dirCaseInsensitive = func(string) bool { return false }
	dirNormalizationInsensitive = func(string) bool { return false }

	keysCollide := func(a, b string) bool {
		t.Helper()
		keyA, err := CollisionKey(a)
		if err != nil {
			t.Fatal(err)
		}
		keyB, err := CollisionKey(b)
		if err != nil {
			t.Fatal(err)
		}
		return keyA == keyB
	}

	// Missing leaf under bind-mounted prefixes collides.
	if !keysCollide(filepath.Join(dirA, "a.json"), filepath.Join(dirB, "a.json")) {
		t.Error("missing leaf under bind-mounted prefixes does not collide")
	}
	// Missing intermediate directories under bind-mounted prefixes collide.
	if !keysCollide(filepath.Join(dirA, "sub", "a.json"), filepath.Join(dirB, "sub", "a.json")) {
		t.Error("missing suffix under bind-mounted prefixes does not collide")
	}
	// Distinct leaves under the same directory stay distinct.
	if keysCollide(filepath.Join(dirA, "a.json"), filepath.Join(dirB, "b.json")) {
		t.Error("distinct leaves under bind-mounted prefixes collide")
	}
	// Both checks that consume CollisionKey reject the pair: duplicate
	// job outputs and (through the shared key) result-vs-output overlap.
	jobs := []Job{
		{PromptFile: prompt, OutFile: filepath.Join(dirA, "a.json")},
		{PromptFile: prompt, OutFile: filepath.Join(dirB, "a.json")},
	}
	if err := ValidateJobs(jobs); err == nil || !strings.Contains(err.Error(), "duplicates") {
		t.Errorf("ValidateJobs(bind pair) err = %v, want duplicates error", err)
	}
}

func TestCollisionKeyNoAncestorIdentityFallback(t *testing.T) {
	dir := t.TempDir()
	origIdentity := fileIdentityOf
	origCase := dirCaseInsensitive
	origNorm := dirNormalizationInsensitive
	origFull := dirFullCaseFold
	t.Cleanup(func() {
		fileIdentityOf = origIdentity
		dirCaseInsensitive = origCase
		dirNormalizationInsensitive = origNorm
		dirFullCaseFold = origFull
	})
	fileIdentityOf = func(string) (string, bool) { return "", false }
	dirCaseInsensitive = func(string) bool { return true }
	dirNormalizationInsensitive = func(string) bool { return true }
	dirFullCaseFold = func(string) bool { return true }

	a, err := CollisionKey(filepath.Join(dir, "OUT.json"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := CollisionKey(filepath.Join(dir, "out.json"))
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Errorf("fallback keys differ for case variants: %q vs %q", a, b)
	}
	c, err := CollisionKey(filepath.Join(dir, "other.json"))
	if err != nil {
		t.Fatal(err)
	}
	if a == c {
		t.Errorf("fallback keys collide for distinct names: %q", a)
	}
}

func TestCollisionKeyFullCaseFold(t *testing.T) {
	dir := t.TempDir()
	prompt := filepath.Join(dir, "p.txt")
	if err := os.WriteFile(prompt, []byte("prompt"), 0o600); err != nil {
		t.Fatal(err)
	}
	origCase := dirCaseInsensitive
	origNorm := dirNormalizationInsensitive
	origFull := dirFullCaseFold
	t.Cleanup(func() {
		dirCaseInsensitive = origCase
		dirNormalizationInsensitive = origNorm
		dirFullCaseFold = origFull
	})
	setModes := func(caseInsensitive, fullFold bool) {
		dirCaseInsensitive = func(string) bool { return caseInsensitive }
		dirNormalizationInsensitive = func(string) bool { return false }
		dirFullCaseFold = func(string) bool { return fullFold }
	}
	keysCollide := func(a, b string) bool {
		t.Helper()
		keyA, err := CollisionKey(a)
		if err != nil {
			t.Fatal(err)
		}
		keyB, err := CollisionKey(b)
		if err != nil {
			t.Fatal(err)
		}
		return keyA == keyB
	}

	sharpS := filepath.Join(dir, "Stra\u00dfe.json")
	ssUpper := filepath.Join(dir, "STRASSE.json")

	t.Run("full-fold volume folds sharp s and SS together", func(t *testing.T) {
		setModes(true, true)
		if !keysCollide(sharpS, ssUpper) {
			t.Error("sharp-s and SS absent names do not collide on full-fold volume")
		}
		if !keysCollide(sharpS, filepath.Join(dir, "STRA\u1e9eE.json")) {
			t.Error("sharp-s and capital sharp-s absent names do not collide on full-fold volume")
		}
		jobs := []Job{
			{PromptFile: prompt, OutFile: sharpS},
			{PromptFile: prompt, OutFile: ssUpper},
		}
		if err := ValidateJobs(jobs); err == nil || !strings.Contains(err.Error(), "duplicates") {
			t.Errorf("ValidateJobs(full-fold pair) err = %v, want duplicates error", err)
		}
	})

	t.Run("simple-fold volume keeps sharp s and SS distinct", func(t *testing.T) {
		setModes(true, false)
		if keysCollide(sharpS, ssUpper) {
			t.Error("sharp-s and SS absent names collide on simple-fold volume")
		}
		jobs := []Job{
			{PromptFile: prompt, OutFile: sharpS},
			{PromptFile: prompt, OutFile: ssUpper},
		}
		if err := ValidateJobs(jobs); err != nil {
			t.Errorf("ValidateJobs(full-fold pair, simple-fold) err = %v, want nil", err)
		}
	})

	t.Run("case-sensitive volume keeps names distinct even when full fold probed", func(t *testing.T) {
		setModes(false, true)
		if keysCollide(sharpS, ssUpper) {
			t.Error("sharp-s and SS absent names collide on case-sensitive volume")
		}
	})

	cherokeeUpper := filepath.Join(dir, "\u13a0.json")
	cherokeeLower := filepath.Join(dir, "\uab70.json")

	t.Run("full-fold volume folds cherokee pair together", func(t *testing.T) {
		setModes(true, true)
		if !keysCollide(cherokeeUpper, cherokeeLower) {
			t.Error("cherokee absent names do not collide on full-fold volume")
		}
		jobs := []Job{
			{PromptFile: prompt, OutFile: cherokeeUpper},
			{PromptFile: prompt, OutFile: cherokeeLower},
		}
		if err := ValidateJobs(jobs); err == nil || !strings.Contains(err.Error(), "duplicates") {
			t.Errorf("ValidateJobs(cherokee pair, full-fold) err = %v, want duplicates error", err)
		}
	})

	t.Run("simple-fold volume folds cherokee pair together", func(t *testing.T) {
		setModes(true, false)
		if !keysCollide(cherokeeUpper, cherokeeLower) {
			t.Error("cherokee absent names do not collide on simple-fold volume")
		}
		jobs := []Job{
			{PromptFile: prompt, OutFile: cherokeeUpper},
			{PromptFile: prompt, OutFile: cherokeeLower},
		}
		if err := ValidateJobs(jobs); err == nil || !strings.Contains(err.Error(), "duplicates") {
			t.Errorf("ValidateJobs(cherokee pair, simple-fold) err = %v, want duplicates error", err)
		}
	})

	t.Run("case-sensitive volume keeps cherokee pair distinct", func(t *testing.T) {
		setModes(false, false)
		if keysCollide(cherokeeUpper, cherokeeLower) {
			t.Error("cherokee absent names collide on case-sensitive volume")
		}
	})
}

func TestCollisionKeyUnicodeEquivalenceClasses(t *testing.T) {
	dir := t.TempDir()
	prompt := filepath.Join(dir, "p.txt")
	if err := os.WriteFile(prompt, []byte("prompt"), 0o600); err != nil {
		t.Fatal(err)
	}
	origCase := dirCaseInsensitive
	origNorm := dirNormalizationInsensitive
	origFull := dirFullCaseFold
	t.Cleanup(func() {
		dirCaseInsensitive = origCase
		dirNormalizationInsensitive = origNorm
		dirFullCaseFold = origFull
	})
	setModes := func(caseInsensitive, normalizationInsensitive, fullFold bool) {
		dirCaseInsensitive = func(string) bool { return caseInsensitive }
		dirNormalizationInsensitive = func(string) bool { return normalizationInsensitive }
		dirFullCaseFold = func(string) bool { return fullFold }
	}
	keysCollide := func(a, b string) bool {
		t.Helper()
		keyA, err := CollisionKey(a)
		if err != nil {
			t.Fatal(err)
		}
		keyB, err := CollisionKey(b)
		if err != nil {
			t.Fatal(err)
		}
		return keyA == keyB
	}
	pairs := []struct{ name, a, b string }{
		{"cyrillic rounded ve and ve", "\u1c80.json", "\u0432.json"},
		{"heart and heart with variation selector", "\u2764.json", "\u2764\ufe0f.json"},
		{"sharp s and SS", "Stra\u00dfe.json", "STRASSE.json"},
		{"ligature and letters", "\ufb01.json", "fi.json"},
		{"micro sign and mu", "\u00b5.json", "\u03bc.json"},
		{"final sigma and capital sigma", "\u03c2.json", "\u03a3.json"},
		{"fullwidth and ascii", "\uff21.json", "a.json"},
		{"superscript two and digit", "\u00b2.json", "2.json"},
		{"cherokee capital and small", "\u13a0.json", "\uab70.json"},
		{"deseret capital and small", "\U00010400.json", "\U00010428.json"},
		{"garay capital and small", "\U00010d50.json", "\U00010d70.json"},
	}
	names := func(a, b string) (string, string) {
		return filepath.Join(dir, a), filepath.Join(dir, b)
	}

	t.Run("case normalization and full folding together fold every class", func(t *testing.T) {
		setModes(true, true, true)
		for _, tc := range pairs {
			a, b := names(tc.a, tc.b)
			if !keysCollide(a, b) {
				t.Errorf("%s: absent names %q and %q do not collide with all folding enabled", tc.name, tc.a, tc.b)
			}
		}
		jobs := []Job{
			{PromptFile: prompt, OutFile: filepath.Join(dir, "\u1c80.json")},
			{PromptFile: prompt, OutFile: filepath.Join(dir, "\u0432.json")},
		}
		if err := ValidateJobs(jobs); err == nil || !strings.Contains(err.Error(), "duplicates") {
			t.Errorf("ValidateJobs(cyrillic pair) err = %v, want duplicates error", err)
		}
		jobs = []Job{
			{PromptFile: prompt, OutFile: filepath.Join(dir, "\u2764.json")},
			{PromptFile: prompt, OutFile: filepath.Join(dir, "\u2764\ufe0f.json")},
		}
		if err := ValidateJobs(jobs); err == nil || !strings.Contains(err.Error(), "duplicates") {
			t.Errorf("ValidateJobs(ignorable pair) err = %v, want duplicates error", err)
		}
	})

	t.Run("simple folding folds cyrillic variant but not sharp s or ignorable alone", func(t *testing.T) {
		setModes(true, false, false)
		a, b := names("\u1c80.json", "\u0432.json")
		if !keysCollide(a, b) {
			t.Error("cyrillic rounded ve and ve do not collide under simple folding")
		}
		a, b = names("\u2764.json", "\u2764\ufe0f.json")
		if keysCollide(a, b) {
			t.Error("heart spellings collide under simple folding without decomposition")
		}
	})

	t.Run("normalization only folds compatibility and ignorables without case folding", func(t *testing.T) {
		setModes(false, true, false)
		a, b := names("\u2764.json", "\u2764\ufe0f.json")
		if !keysCollide(a, b) {
			t.Error("heart spellings do not collide on normalization-insensitive volume")
		}
		a, b = names("\ufb01.json", "fi.json")
		if !keysCollide(a, b) {
			t.Error("ligature and letters do not collide on normalization-insensitive volume")
		}
		a, b = names("\u1c80.json", "\u0432.json")
		if keysCollide(a, b) {
			t.Error("cyrillic rounded ve and ve collide without case folding")
		}
	})

	t.Run("sensitive volume keeps every class distinct", func(t *testing.T) {
		setModes(false, false, false)
		for _, tc := range pairs {
			a, b := names(tc.a, tc.b)
			if keysCollide(a, b) {
				t.Errorf("%s: absent names %q and %q collide on sensitive volume", tc.name, tc.a, tc.b)
			}
		}
	})
}
