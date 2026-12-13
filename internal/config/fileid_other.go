//go:build !unix

package config

// fileIdentityOf is unavailable off Unix; canonical-path and case
// comparison still apply.
func fileIdentityOf(string) (string, bool) {
	return "", false
}
