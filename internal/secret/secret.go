// Package secret stores the OpenRouter API key on disk, encrypted for the
// current user. On Windows the file is protected with DPAPI
// (CryptProtectData): only the same Windows account on the same machine can
// decrypt it, and no password is needed. Other systems store the key in a
// file readable only by the owner (0600).
//
// The key never goes into the config file, logs or session records.
package secret

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// FileName is the key file, next to config.toml.
const FileName = "openrouter.key"

// Path returns the key file path in the folder of configPath.
func Path(configPath string) string {
	if configPath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(configPath), FileName)
}

// Save encrypts key and writes it to path, replacing any earlier key.
func Save(path, key string) error {
	key = strings.TrimSpace(key)
	if path == "" {
		return errors.New("no config folder to save the key in")
	}
	if key == "" {
		return errors.New("the key is empty")
	}
	data, err := protect([]byte(key))
	if err != nil {
		return fmt.Errorf("encrypt the key: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// Load reads and decrypts the key at path. A missing file returns "" and
// no error.
func Load(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	plain, err := unprotect(data)
	if err != nil {
		return "", fmt.Errorf("decrypt %s (saved by another Windows account?): %w", path, err)
	}
	return strings.TrimSpace(string(plain)), nil
}

// Remove deletes the saved key. A missing file is not an error.
func Remove(path string) error {
	if path == "" {
		return nil
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Mask shows only the last four characters: "…ab12".
func Mask(key string) string {
	r := []rune(strings.TrimSpace(key))
	if len(r) <= 4 {
		return "…"
	}
	return "…" + string(r[len(r)-4:])
}
