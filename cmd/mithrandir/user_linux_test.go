package main

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fakeSys records the calls applyUser makes, in order.
type fakeSys struct {
	calls   []string
	chowned []string
	fail    string
}

func (f *fakeSys) sys() userSys {
	call := func(name string) error {
		f.calls = append(f.calls, name)
		if name == f.fail {
			return errors.New("operation not permitted")
		}
		return nil
	}
	return userSys{
		umask: func(int) int { f.calls = append(f.calls, "umask"); return 0o022 },
		lchown: func(p string, _, _ int) error {
			f.chowned = append(f.chowned, p)
			return call("lchown")
		},
		setgroups: func([]int) error { return call("setgroups") },
		setgid:    func(int) error { return call("setgid") },
		setuid:    func(int) error { return call("setuid") },
	}
}

func TestApplyUserSwitchesAfterChown(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "config")
	if err := os.MkdirAll(filepath.Join(dir, "backups"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mithrandir.db"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// A link out of the data directory is chowned itself, never followed.
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "elsewhere")); err != nil {
		t.Fatal(err)
	}
	var f fakeSys
	var logs bytes.Buffer
	p := userPlan{switchUser: true, uid: os.Getuid() + 1, gid: os.Getgid(), dataDir: dir, setUmask: true, umask: 0o002}
	if err := applyUser(p, f.sys(), slog.New(slog.NewJSONHandler(&logs, nil))); err != nil {
		t.Fatal(err)
	}
	want := []string{"umask", "lchown", "lchown", "lchown", "lchown", "setgroups", "setgid", "setuid"}
	if !slices.Equal(f.calls, want) {
		t.Errorf("calls = %v, want %v", f.calls, want)
	}
	slices.Sort(f.chowned)
	wantChowned := []string{dir, filepath.Join(dir, "backups"), filepath.Join(dir, "elsewhere"), filepath.Join(dir, "mithrandir.db")}
	if !slices.Equal(f.chowned, wantChowned) {
		t.Errorf("chowned %v, want %v", f.chowned, wantChowned)
	}
	if !strings.Contains(logs.String(), `"msg":"running as PUID:PGID"`) || !strings.Contains(logs.String(), `"chowned":4`) {
		t.Errorf("logs = %s", logs.String())
	}
}

func TestApplyUserCreatesTheDataDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new", "config")
	var f fakeSys
	// Already the owner: nothing to chown.
	p := userPlan{switchUser: true, uid: os.Getuid(), gid: os.Getgid(), dataDir: dir}
	if err := applyUser(p, f.sys(), slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatal(err)
	}
	if want := []string{"setgroups", "setgid", "setuid"}; !slices.Equal(f.calls, want) {
		t.Errorf("calls = %v, want %v", f.calls, want)
	}
}

func TestApplyUserWithoutSwitch(t *testing.T) {
	var f fakeSys
	if err := applyUser(userPlan{}, f.sys(), slog.New(slog.DiscardHandler)); err != nil || len(f.calls) != 0 {
		t.Errorf("applyUser(no plan) = %v, calls %v", err, f.calls)
	}
}

func TestApplyUserFails(t *testing.T) {
	for _, step := range []string{"lchown", "setgroups", "setgid", "setuid"} {
		t.Run(step, func(t *testing.T) {
			f := fakeSys{fail: step}
			p := userPlan{switchUser: true, uid: os.Getuid() + 1, gid: os.Getgid(), dataDir: t.TempDir()}
			err := applyUser(p, f.sys(), slog.New(slog.DiscardHandler))
			if err == nil || !strings.Contains(err.Error(), "operation not permitted") {
				t.Errorf("applyUser() = %v, want the %s failure", err, step)
			}
			if f.calls[len(f.calls)-1] != step {
				t.Errorf("calls = %v, want them to stop at %s", f.calls, step)
			}
		})
	}
}

func TestStartAsUser(t *testing.T) {
	var f fakeSys
	var stderr bytes.Buffer
	if code := startAsUser(env(map[string]string{"PUID": "x"}), 0, 0, f.sys(), &stderr); code != 1 || !strings.Contains(stderr.String(), "PUID must be") {
		t.Errorf("bad PUID: code %d, stderr %q", code, stderr.String())
	}
	stderr.Reset()
	if code := startAsUser(env(nil), 1000, 1000, f.sys(), &stderr); code != 0 || stderr.Len() != 0 || len(f.calls) != 0 {
		t.Errorf("nothing set: code %d, stderr %q, calls %v", code, stderr.String(), f.calls)
	}
	stderr.Reset()
	dataDir := filepath.Join(t.TempDir(), "config")
	f = fakeSys{fail: "setuid"}
	e := env(map[string]string{"PUID": "99", "MITHRANDIR_DATABASE_PATH": filepath.Join(dataDir, "m.db")})
	if code := startAsUser(e, 0, 0, f.sys(), &stderr); code != 1 || !strings.Contains(stderr.String(), "switch to user 99") {
		t.Errorf("setuid refused: code %d, stderr %q", code, stderr.String())
	}
}

func TestApplyUserCannotCreateTheDataDirectory(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var f fakeSys
	p := userPlan{switchUser: true, uid: 99, gid: 100, dataDir: filepath.Join(file, "config")}
	err := applyUser(p, f.sys(), slog.New(slog.DiscardHandler))
	if err == nil || !strings.Contains(err.Error(), "create the data directory") || len(f.calls) != 0 {
		t.Errorf("applyUser() = %v, calls %v; want it to stop before any syscall", err, f.calls)
	}
}

func TestChownTreeMissingDirectory(t *testing.T) {
	lchown := func(string, int, int) error { t.Error("lchown called"); return nil }
	if n, err := chownTree(filepath.Join(t.TempDir(), "gone"), 99, 100, lchown); err == nil || n != 0 {
		t.Errorf("chownTree(missing) = %d, %v; want an error", n, err)
	}
}

// The real system calls are wired up; calling them would change this
// process's user, so only the umask, which is restored, is called.
func TestOSUserSys(t *testing.T) {
	sys := osUserSys()
	if sys.lchown == nil || sys.setgroups == nil || sys.setgid == nil || sys.setuid == nil {
		t.Fatalf("osUserSys() = %+v, want every call set", sys)
	}
	old := sys.umask(0o027)
	if got := sys.umask(old); got != 0o027 {
		t.Errorf("umask round trip = %o, want 027", got)
	}
}

// A database directly under / (or in a system directory) must not give the
// whole filesystem to PUID:PGID.
func TestApplyUserRefusesSystemDirectories(t *testing.T) {
	link := filepath.Join(t.TempDir(), "config")
	if err := os.Symlink("/", link); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"/", "/usr", "/etc/", link} {
		t.Run(dir, func(t *testing.T) {
			var f fakeSys
			p := userPlan{switchUser: true, uid: 99, gid: 100, dataDir: dir}
			err := applyUser(p, f.sys(), slog.New(slog.DiscardHandler))
			if err == nil || !strings.Contains(err.Error(), "a directory of its own") || len(f.calls) != 0 {
				t.Errorf("applyUser(%s) = %v, calls %v; want a refusal before any syscall", dir, err, f.calls)
			}
		})
	}
}

// A data directory that is a link to another folder has that folder's
// contents chowned.
func TestApplyUserFollowsALinkedDataDirectory(t *testing.T) {
	target := t.TempDir()
	if err := os.WriteFile(filepath.Join(target, "mithrandir.db"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "config")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	var f fakeSys
	p := userPlan{switchUser: true, uid: os.Getuid() + 1, gid: os.Getgid(), dataDir: link}
	if err := applyUser(p, f.sys(), slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	resolved, _ := filepath.EvalSymlinks(target)
	if want := []string{resolved, filepath.Join(resolved, "mithrandir.db")}; !slices.Equal(f.chowned, want) {
		t.Errorf("chowned %v, want %v", f.chowned, want)
	}
}
