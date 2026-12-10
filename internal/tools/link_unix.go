//go:build unix

package tools

import (
	"errors"
	"os"
	"syscall"
)

// linkCount returns the number of hard links to the file.
func linkCount(_ string, fi os.FileInfo) (uint64, error) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, errors.New("no stat data")
	}
	return uint64(st.Nlink), nil
}
