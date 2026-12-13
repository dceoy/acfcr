//go:build !unix

package config

// fileIdentityOf is unavailable off Unix; canonical-path and case
// comparison still apply.
var fileIdentityOf = func(string) (string, bool) {
	return "", false
}
