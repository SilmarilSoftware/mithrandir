//go:build !linux

package main

import (
	"errors"
	"log/slog"
)

// userSys is empty off Linux: PUID, PGID and UMASK are for the Linux image.
type userSys struct{}

func osUserSys() userSys { return userSys{} }

func applyUser(p userPlan, _ userSys, _ *slog.Logger) error {
	if p.switchUser || p.setUmask {
		return errors.New("PUID, PGID and UMASK are only supported on Linux")
	}
	return nil
}
