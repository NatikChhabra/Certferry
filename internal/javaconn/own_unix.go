//go:build unix

package javaconn

import (
	"io/fs"
	"os"
	"syscall"
)

// chownLike gives path the owner and group of ref, so the server's user can
// read the new keystore. It does nothing when we are not allowed to.
func chownLike(path string, ref fs.FileInfo) {
	if st, ok := ref.Sys().(*syscall.Stat_t); ok {
		_ = os.Chown(path, int(st.Uid), int(st.Gid))
	}
}
