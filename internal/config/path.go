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
	getwd              = os.Getwd
	lstatPath          = os.Lstat
	readlinkPath       = os.Readlink
	statPath           = os.Stat
	dirCaseInsensitive = probeDirCaseInsensitive
)

var errTooManySymlinks = errors.New("too many levels of symbolic links")

const maxSymlinkExpansions = 40

// CanonicalPath returns the absolute form of path with every existing
// symlink component resolved in traversal order. Unlike filepath.Abs
// (and filepath.Clean), ".." and "." components are applied only after
// the preceding components have been resolved, mirroring how the OS
// resolves the literal path passed to open/remove/rename. Components
// that do not exist yet are appended lexically, so a not-yet-created
// output under a symlinked directory still canonicalizes to the real
// directory entry, and a ".." after a missing component simply pops it.
func CanonicalPath(path string) (string, error) {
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

// CollisionKey returns a comparison key for path under which every
// alias of the same directory entry collides: the device/inode
// identity for an existing file (so hard links collide), otherwise
// the canonical path, case folded when the destination directory
// sits on a case-insensitive volume (distinct modes get distinct
// suffixes so paths on different volumes never falsely collide).
func CollisionKey(path string) (string, error) {
	canon, err := CanonicalPath(path)
	if err != nil {
		return "", err
	}
	if id, ok := fileIdentityOf(canon); ok {
		return "\x00file\x00" + id, nil
	}
	if dirCaseInsensitive(nearestExistingDir(filepath.Dir(canon))) {
		return strings.ToLower(canon) + "\x00casefold", nil
	}
	return canon + "\x00exact", nil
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
