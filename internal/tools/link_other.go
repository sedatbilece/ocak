//go:build !windows && !unix

package tools

import "os"

// linkCount is unknown here; one link means "not a hard link".
func linkCount(string, os.FileInfo) (uint64, error) { return 1, nil }
