package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestPlanUser(t *testing.T) {
	tests := []struct {
		name     string
		env      map[string]string
		uid, gid int
		want     userPlan
		wantErr  string
	}{
		{name: "nothing set as root stays root", uid: 0, gid: 0, want: userPlan{}},
		{name: "nothing set as a user", uid: 1000, gid: 1000, want: userPlan{}},
		{
			name: "image defaults as root", uid: 0, gid: 0,
			env:  map[string]string{"PUID": "65532", "PGID": "65532", "MITHRANDIR_DATABASE_PATH": "/config/mithrandir.db"},
			want: userPlan{switchUser: true, uid: 65532, gid: 65532, dataDir: "/config"},
		},
		{
			name: "unraid", uid: 0, gid: 0,
			env:  map[string]string{"PUID": "99", "PGID": "100", "UMASK": "002", "MITHRANDIR_DATABASE_PATH": "/config/mithrandir.db"},
			want: userPlan{switchUser: true, uid: 99, gid: 100, dataDir: "/config", umask: 0o002, setUmask: true},
		},
		{
			name: "only PGID keeps the user", uid: 0, gid: 0,
			env:  map[string]string{"PGID": " 100 "},
			want: userPlan{switchUser: true, uid: 0, gid: 100, dataDir: "data"},
		},
		{
			name: "empty PUID and PGID turn the image default off", uid: 0, gid: 0,
			env:  map[string]string{"PUID": "", "PGID": " "},
			want: userPlan{},
		},
		{
			// --user wins: a non-root process cannot switch, so PUID and
			// PGID are ignored and the data directory is left alone.
			name: "started with --user", uid: 99, gid: 100,
			env:  map[string]string{"PUID": "65532", "PGID": "65532", "UMASK": "0022"},
			want: userPlan{umask: 0o022, setUmask: true},
		},
		{name: "bad PUID", env: map[string]string{"PUID": "nobody"}, wantErr: "PUID must be a numeric ID"},
		{name: "negative PGID", env: map[string]string{"PGID": "-1"}, wantErr: "PGID must be a numeric ID"},
		{name: "bad PGID as a user", uid: 99, env: map[string]string{"PGID": "users"}, wantErr: "PGID must be"},
		{name: "decimal UMASK", env: map[string]string{"UMASK": "18"}, wantErr: "UMASK must be an octal mask"},
		{name: "UMASK too wide", env: map[string]string{"UMASK": "1777"}, wantErr: "UMASK must be"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := planUser(env(tt.env), tt.uid, tt.gid)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("planUser() error = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("planUser() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
