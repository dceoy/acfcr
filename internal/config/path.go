package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Injectable filesystem hooks for deterministic 100% error-path testing.
var (
	getwd                       = os.Getwd
	lstatPath                   = os.Lstat
	readlinkPath                = os.Readlink
	statPath                    = os.Stat
	dirCaseInsensitive          = probeDirCaseInsensitive
	dirNormalizationInsensitive = probeDirNormalizationInsensitive
	dirFullCaseFold             = probeDirFullCaseFold
)

var errTooManySymlinks = errors.New("too many levels of symbolic links")

const maxSymlinkExpansions = 40

// CanonicalPath returns the absolute form of path with every existing
// symlink component resolved in traversal order, including a final
// symlink component. It is the comparison form used by CollisionKey.
func CanonicalPath(path string) (string, error) {
	return canonicalPath(path, true)
}

// CanonicalParentPath returns the absolute form of path with every
// existing symlink component resolved in traversal order except a
// final leaf component, which is retained verbatim. It is the
// operational form used for paths the runner deletes, writes, or
// validates: removing or replacing the returned path acts on the leaf
// directory entry itself, never on the target of a final symlink,
// while a symlinked parent still resolves to the real directory (and
// a symlink-then-".." parent still resolves in traversal order).
// Unlike filepath.Abs (and filepath.Clean), ".." and "." components
// are applied only after the preceding components have been resolved,
// mirroring how the OS resolves the literal path passed to
// open/remove/rename. Components that do not exist yet are appended
// lexically, so a not-yet-created output under a symlinked directory
// still canonicalizes to the real directory entry, and a ".." after a
// missing component simply pops it.
func CanonicalParentPath(path string) (string, error) {
	return canonicalPath(path, false)
}

func canonicalPath(path string, resolveLeaf bool) (string, error) {
	if !filepath.IsAbs(path) {
		cwd, err := getwd()
		if err != nil {
			return "", err
		}
		path = cwd + string(filepath.Separator) + path
	}
	current := filepath.VolumeName(path) + string(filepath.Separator)
	queue := strings.Split(path[len(filepath.VolumeName(path)):], string(filepath.Separator))
	expansions := 0
	for len(queue) > 0 {
		comp := queue[0]
		queue = queue[1:]
		switch comp {
		case "", ".":
			// Skip: current already names this directory.
		case "..":
			current = filepath.Dir(current)
		default:
			if !resolveLeaf && !hasTraversalComponent(queue) {
				// Final leaf: retain it verbatim so deletion and
				// atomic replacement act on this directory entry,
				// not on a final symlink's target. Only "" and "."
				// components remain, so no ".." can pop the leaf.
				current = filepath.Join(current, comp)
				continue
			}
			candidate := filepath.Join(current, comp)
			info, err := lstatPath(candidate)
			if err != nil || info.Mode()&os.ModeSymlink == 0 {
				current = candidate
				continue
			}
			expansions++
			if expansions > maxSymlinkExpansions {
				return "", fmt.Errorf("resolve %q: %w", path, errTooManySymlinks)
			}
			target, err := readlinkPath(candidate)
			if err != nil {
				return "", fmt.Errorf("readlink %q: %w", candidate, err)
			}
			if filepath.IsAbs(target) {
				current = filepath.VolumeName(target) + string(filepath.Separator)
			}
			queue = append(strings.Split(target, string(filepath.Separator)), queue...)
		}
	}
	return current, nil
}

// hasTraversalComponent reports whether queue still holds a component
// that traverses somewhere: a real name or "..". Empty and "." remain
// idly at the current directory.
func hasTraversalComponent(queue []string) bool {
	for _, comp := range queue {
		if comp != "" && comp != "." {
			return true
		}
	}
	return false
}

// CollisionKey returns a comparison key for path under which every
// alias of the same directory entry collides: the device/inode
// identity for an existing file (so hard links, final symlinks, and
// case- or normalization-variant spellings of an existing entry all
// collide through the filesystem's own lookup), otherwise the
// identity of the nearest existing ancestor directory plus the
// folded unresolved suffix (so two prefixes naming one directory —
// for example a bind-mounted directory reached under two mounts —
// collide for a missing leaf even though neither absolute prefix
// contains a symlink). When no ancestor identity is available the
// key falls back to the folded canonical path. Folding applies the
// destination directory's own rules, probed at that ancestor: case
// folded with the complete simple case-fold table on
// case-insensitive volumes (with full Unicode case folding on
// volumes that probe positive for it, such as ext4 +F directories,
// where ß equates with ss and already-lowercase U+1C80 equates
// with U+0432) and Unicode-decomposed on normalization-insensitive
// volumes (compatibility decomposition and default-ignorable
// removal included, fail-closed). Distinct mode triples get
// distinct suffixes so paths judged under different rules never
// falsely collide. Folding covers every suffix component, not only
// the leaf, so absent intermediate spellings collide too.
func CollisionKey(path string) (string, error) {
	canon, err := CanonicalPath(path)
	if err != nil {
		return "", err
	}
	if id, ok := fileIdentityOf(canon); ok {
		return "\x00file\x00" + id, nil
	}
	anchor := nearestExistingDir(filepath.Dir(canon))
	normalizationInsensitive := dirNormalizationInsensitive(anchor)
	caseInsensitive := dirCaseInsensitive(anchor)
	fullFold := caseInsensitive && dirFullCaseFold(anchor)
	suffix := strings.TrimPrefix(canon, anchor)
	suffix = strings.TrimPrefix(suffix, string(filepath.Separator))
	foldedSuffix := foldName(suffix, caseInsensitive, normalizationInsensitive, fullFold)
	if id, ok := fileIdentityOf(anchor); ok {
		return fmt.Sprintf("\x00dir\x00%s\x00%s\x00ci=%t\x00ni=%t\x00full=%t", id, foldedSuffix, caseInsensitive, normalizationInsensitive, fullFold), nil
	}
	folded := foldName(canon, caseInsensitive, normalizationInsensitive, fullFold)
	return fmt.Sprintf("%s\x00ci=%t\x00ni=%t\x00full=%t", folded, caseInsensitive, normalizationInsensitive, fullFold), nil
}

// foldName applies the destination directory's probed folding rules
// to a single path name or suffix. Decomposition runs before and
// after case folding when the volume is normalization-insensitive
// or fully case-folding: folding a precomposed letter can produce a
// character that itself decomposes (and vice versa), and the second
// pass brings both spellings to the same normal form, mirroring
// the kernel's joint decomposition-and-fold comparison. Simple
// case-insensitive volumes fold with the complete simple case-fold
// table instead of plain lowercasing.
func foldName(name string, caseInsensitive, normalizationInsensitive, fullFold bool) string {
	if normalizationInsensitive || fullFold {
		name = decomposeFold(name)
	}
	if caseInsensitive {
		if fullFold {
			name = fullCaseFold(name)
		} else {
			name = simpleCaseFold(name)
		}
	}
	if normalizationInsensitive || fullFold {
		name = decomposeFold(name)
	}
	return name
}

// nearestExistingDir walks up from dir to the nearest ancestor that
// exists on disk (dir itself when it exists, the root at worst), so
// case-sensitivity probing targets the volume that will hold path.
func nearestExistingDir(dir string) string {
	for {
		if _, err := statPath(dir); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return dir
		}
		dir = parent
	}
}

// probeDirCaseInsensitive reports whether dir's volume resolves file
// names case-insensitively, by creating a mixed-case probe file and
// looking it up under a lower-cased name. When probing is impossible
// (directory missing, creation denied, unexpected lookup error) it
// conservatively reports case-insensitive, so possible aliases are
// rejected rather than silently allowed.
func probeDirCaseInsensitive(dir string) bool {
	f, err := os.CreateTemp(dir, "AgFbC-PrObE-*")
	if err != nil {
		return true
	}
	name := f.Name()
	defer func() { _ = os.Remove(name) }()
	_ = f.Close()
	_, statErr := os.Stat(filepath.Join(filepath.Dir(name), strings.ToLower(filepath.Base(name))))
	// Found under a different case (nil error) or an inconclusive
	// error both count as case-insensitive; only a clean not-exist
	// proves the volume is case-sensitive.
	return statErr == nil || !errors.Is(statErr, os.ErrNotExist)
}

// probeDirNormalizationInsensitive reports whether dir's volume
// resolves file names normalization-insensitively (as APFS does in
// both case modes), by creating a probe file whose name holds a
// composed character and looking it up under the decomposed spelling.
// When probing is impossible (directory missing, creation denied,
// unexpected lookup error) it conservatively reports
// normalization-insensitive, so possible aliases are rejected rather
// than silently allowed.
func probeDirNormalizationInsensitive(dir string) bool {
	f, err := os.CreateTemp(dir, "AgFbC-PrObE-\u00e9-*")
	if err != nil {
		return true
	}
	name := f.Name()
	defer func() { _ = os.Remove(name) }()
	_ = f.Close()
	lookup := strings.Replace(filepath.Base(name), "\u00e9", "e\u0301", 1)
	_, statErr := os.Stat(filepath.Join(filepath.Dir(name), lookup))
	// Found under the decomposed spelling (nil error) or an
	// inconclusive error both count as normalization-insensitive;
	// only a clean not-exist proves the volume distinguishes them.
	return statErr == nil || !errors.Is(statErr, os.ErrNotExist)
}

// probeDirFullCaseFold reports whether dir's volume folds case with
// full Unicode case folding (as ext4 directories created with the +F
// casefold feature do, mapping ß to ss), by creating a probe file
// whose name holds ß and looking it up under the SS spelling. Simple
// case-insensitive volumes (such as APFS) keep ß and SS distinct and
// probe negative, so distinct names stay distinct there. When
// probing is impossible (directory missing, creation denied,
// unexpected lookup error) it conservatively reports full folding,
// so possible aliases are rejected rather than silently allowed.
func probeDirFullCaseFold(dir string) bool {
	f, err := os.CreateTemp(dir, "AgFbC-PrObE-\u00df-*")
	if err != nil {
		return true
	}
	name := f.Name()
	defer func() { _ = os.Remove(name) }()
	_ = f.Close()
	lookup := strings.Replace(filepath.Base(name), "\u00df", "SS", 1)
	_, statErr := os.Stat(filepath.Join(filepath.Dir(name), lookup))
	// Found under the SS spelling (nil error) or an inconclusive
	// error both count as full folding; only a clean not-exist
	// proves the volume folds ß and SS distinctly.
	return statErr == nil || !errors.Is(statErr, os.ErrNotExist)
}
