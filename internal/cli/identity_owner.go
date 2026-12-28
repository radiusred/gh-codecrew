//go:build !windows

package cli

import (
	"fmt"
	"os"
	"syscall"
)

// currentUID is who the credentials folder must belong to; tests replace it.
var currentUID = os.Geteuid

// ownedByCaller refuses a folder that belongs to another user. Its mode can
// say 0700 all the same, and is then private to them.
func ownedByCaller(dir string, info os.FileInfo) error {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return nil
	}
	if uid := currentUID(); int(st.Uid) != uid {
		return fmt.Errorf("the credentials folder %s belongs to another user (uid %d, and you are uid %d), so it cannot be made private to you", dir, st.Uid, uid)
	}
	return nil
}
