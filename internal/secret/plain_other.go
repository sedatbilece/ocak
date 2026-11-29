//go:build !windows

package secret

// Outside Windows there is no per-user encryption without a new dependency
// (a keyring); the file is protected by its 0600 permissions only.

func protect(plain []byte) ([]byte, error) { return append([]byte(nil), plain...), nil }

func unprotect(data []byte) ([]byte, error) { return append([]byte(nil), data...), nil }
