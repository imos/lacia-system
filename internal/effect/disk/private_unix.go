//go:build unix

package disk

import (
	"os"
	"syscall"
)

// nobodyUID is the owner assigned by the home Pod's squashed NFS volume.
const nobodyUID = 65534

// Private reports, as nil, that what path names belongs to the user lacia
// runs as, and that neither the group nor others have any permission on it.
// A symbolic link is followed.
func Private(path string) error { return private(path, false) }

// PrivateOrNobody is Private, but also takes what belongs to nobody, for a
// directory on a volume that maps every user to nobody. Use it only where
// lacia keeps its own short-lived files, never for a secret.
func PrivateOrNobody(path string) error { return private(path, true) }

func private(path string, orNobody bool) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	owner := ok && (int(stat.Uid) == os.Geteuid() || orNobody && stat.Uid == nobodyUID)
	if !owner || info.Mode().Perm()&0o077 != 0 {
		return &os.PathError{Op: "private", Path: path, Err: errNotPrivate}
	}
	return nil
}
