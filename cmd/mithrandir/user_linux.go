package main

import (
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"syscall"
)

// userSys is the system calls applyUser makes, so tests run without root.
type userSys struct {
	umask     func(int) int
	lchown    func(path string, uid, gid int) error
	setgroups func([]int) error
	setgid    func(int) error
	setuid    func(int) error
}

func osUserSys() userSys {
	return userSys{
		umask:     syscall.Umask,
		lchown:    os.Lchown,
		setgroups: syscall.Setgroups,
		setgid:    syscall.Setgid,
		setuid:    syscall.Setuid,
	}
}

// applyUser carries out p. It must run before the process starts any work:
// on Linux, Go applies Setuid and Setgid to every thread, but files opened
// before the switch would stay open as root.
func applyUser(p userPlan, sys userSys, log *slog.Logger) error {
	if p.setUmask {
		sys.umask(p.umask)
	}
	if !p.switchUser {
		return nil
	}
	if err := os.MkdirAll(p.dataDir, 0o750); err != nil {
		return fmt.Errorf("create the data directory %s: %w", p.dataDir, err)
	}
	dir, err := ownDataDir(p.dataDir)
	if err != nil {
		return err
	}
	changed, err := chownTree(dir, p.uid, p.gid, sys.lchown)
	if err != nil {
		return fmt.Errorf("give the data directory %s to user %d:%d: %w", dir, p.uid, p.gid, err)
	}
	// Supplementary groups first, then the group, then the user: once the
	// user is not root, the others can no longer change.
	if err := sys.setgroups([]int{}); err != nil {
		return fmt.Errorf("drop supplementary groups: %w", err)
	}
	if err := sys.setgid(p.gid); err != nil {
		return fmt.Errorf("switch to group %d: %w", p.gid, err)
	}
	if err := sys.setuid(p.uid); err != nil {
		return fmt.Errorf("switch to user %d: %w", p.uid, err)
	}
	log.Info("running as PUID:PGID", "uid", p.uid, "gid", p.gid, "data_dir", dir, "chowned", changed)
	return nil
}

// isSystemDir reports whether dir is one the data directory must never be:
// a database path such as /mithrandir.db would otherwise give the whole
// filesystem to PUID:PGID.
func isSystemDir(dir string) bool {
	switch dir {
	case "/", "/bin", "/boot", "/dev", "/etc", "/home", "/lib", "/lib64", "/opt",
		"/proc", "/root", "/run", "/sbin", "/srv", "/sys", "/tmp", "/usr", "/var":
		return true
	}
	return false
}

// ownDataDir resolves dir, following a symbolic link such as a /config that
// points at another mount, and refuses a system directory.
func ownDataDir(dir string) (string, error) {
	resolved, err := filepath.EvalSymlinks(dir)
	if err == nil {
		resolved, err = filepath.Abs(resolved)
	}
	if err != nil {
		return "", fmt.Errorf("resolve the data directory %s: %w", dir, err)
	}
	if isSystemDir(resolved) {
		return "", fmt.Errorf("PUID and PGID would give %s to another user: keep the database in a directory of its own, such as /config/mithrandir.db", resolved)
	}
	return resolved, nil
}

// chownTree gives dir and everything under it to uid:gid without following
// symbolic links, and returns how many entries it changed. Entries that
// already belong to uid:gid are left alone.
func chownTree(dir string, uid, gid int, lchown func(string, int, int) error) (int, error) {
	changed := 0
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		var info fs.FileInfo
		if err == nil {
			info, err = d.Info()
		}
		if err != nil {
			return err
		}
		if st, ok := info.Sys().(*syscall.Stat_t); ok && int(st.Uid) == uid && int(st.Gid) == gid {
			return nil
		}
		if err := lchown(path, uid, gid); err != nil {
			return err
		}
		changed++
		return nil
	})
	return changed, err
}
