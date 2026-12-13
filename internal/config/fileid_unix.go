//go:build unix

package config

import (
	"fmt"
	"os"
	"syscall"
)

// fileIdentityOf returns the device/inode identity of an existing
// file so hard links to one entry share a collision key.
func fileIdentityOf(path string) (string, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return "", false
	}
	st := info.Sys().(*syscall.Stat_t)
	return fmt.Sprintf("%d:%d", st.Dev, st.Ino), true
}
