package version

import "testing"

func TestString(t *testing.T) {
	tests := []struct {
		name            string
		version, commit string
		want            string
	}{
		{name: "defaults", version: "dev", commit: "none", want: "mithrandir dev (none)"},
		{name: "release", version: "v1.2.3", commit: "abc1234", want: "mithrandir v1.2.3 (abc1234)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			oldVersion, oldCommit := Version, Commit
			t.Cleanup(func() { Version, Commit = oldVersion, oldCommit })
			Version, Commit = tt.version, tt.commit

			if got := String(); got != tt.want {
				t.Errorf("String() = %q, want %q", got, tt.want)
			}
		})
	}
}
