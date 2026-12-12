package main

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/SilmarilSoftware/mithrandir/internal/config"
)

// userPlan is what the process does about its user and umask before anything
// else runs. It follows the PUID, PGID and UMASK convention of Unraid and
// linuxserver.io images: a process that starts as root gives its data
// directory to PUID:PGID and switches to that user. The image sets
// PUID=PGID=65532, so it never serves as root; a binary started as root
// without them stays root, as before.
type userPlan struct {
	// umask is applied when set is true.
	umask    int
	setUmask bool
	// switchUser switches the process to uid:gid, after giving dataDir and
	// everything in it to that user.
	switchUser bool
	uid, gid   int
	dataDir    string
}

// planUser reads PUID, PGID and UMASK for a process running as uid:gid.
// PUID and PGID only apply when the process starts as root: a container
// started with --user already has its user and cannot change it.
func planUser(lookupEnv func(string) (string, bool), uid, gid int) (userPlan, error) {
	var p userPlan
	if s := envValue(lookupEnv, "UMASK"); s != "" {
		m, err := strconv.ParseUint(s, 8, 32)
		if err != nil || m > 0o777 {
			return p, fmt.Errorf("UMASK must be an octal mask such as 022, not %q", s)
		}
		p.umask, p.setUmask = int(m), true
	}
	puid, hasUID, err := envID(lookupEnv, "PUID")
	if err != nil {
		return p, err
	}
	pgid, hasGID, err := envID(lookupEnv, "PGID")
	if err != nil {
		return p, err
	}
	if uid != 0 || (!hasUID && !hasGID) {
		return p, nil
	}
	p.switchUser, p.uid, p.gid = true, uid, gid
	if hasUID {
		p.uid = puid
	}
	if hasGID {
		p.gid = pgid
	}
	path := envValue(lookupEnv, "MITHRANDIR_DATABASE_PATH")
	if path == "" {
		path = config.Defaults().Database.Path
	}
	p.dataDir = filepath.Dir(path)
	return p, nil
}

func envValue(lookupEnv func(string) (string, bool), key string) string {
	v, _ := lookupEnv(key)
	return strings.TrimSpace(v)
}

// envID reads a numeric user or group ID. Empty counts as unset, so
// `-e PUID=` turns off the image's default.
func envID(lookupEnv func(string) (string, bool), key string) (int, bool, error) {
	s := envValue(lookupEnv, key)
	if s == "" {
		return 0, false, nil
	}
	n, err := strconv.ParseUint(s, 10, 31)
	if err != nil {
		return 0, false, fmt.Errorf("%s must be a numeric ID such as 99, not %q", key, s)
	}
	return int(n), true, nil
}
