package main

import (
	"errors"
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
	changed, err := chownTree(p.dataDir, p.uid, p.gid, sys.lchown)
	if err != nil {
		return fmt.Errorf("give the data directory %s to user %d:%d: %w", p.dataDir, p.uid, p.gid, err)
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
	log.Info("running as PUID:PGID", "uid", p.uid, "gid", p.gid, "data_dir", p.dataDir, "chowned", changed)
	return nil
}

// chownTree gives dir and everything under it to uid:gid without following
// symbolic links, and returns how many entries it changed. Entries that
// already belong to uid:gid are left alone.
func chownTree(dir string, uid, gid int, lchown func(string, int, int) error) (int, error) {
	changed := 0
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok {
			return errors.New("no owner information for " + path)
		}
		if int(st.Uid) == uid && int(st.Gid) == gid {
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
