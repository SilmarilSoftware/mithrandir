package connections

import (
	"slices"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/plex"
)

func TestEndpointsPreferLocalThenRemoteThenRelay(t *testing.T) {
	tests := []struct {
		name  string
		conns []plex.Connection
		want  []Endpoint
	}{
		{"none", nil, []Endpoint{}},
		{
			"relay listed first",
			[]plex.Connection{
				{URI: "https://relay", Relay: true},
				{URI: "https://remote"},
				{URI: "https://lan", Local: true},
			},
			[]Endpoint{{"https://lan", "local"}, {"https://remote", "remote"}, {"https://relay", "relay"}},
		},
		{
			"plex.tv order kept within a kind; empty URIs dropped",
			[]plex.Connection{
				{URI: "https://remote-a"},
				{URI: "", Local: true},
				{URI: "https://remote-b"},
				{URI: "https://local-relay", Local: true, Relay: true},
			},
			[]Endpoint{{"https://remote-a", "remote"}, {"https://remote-b", "remote"}, {"https://local-relay", "relay"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Endpoints(tt.conns); !slices.Equal(got, tt.want) {
				t.Errorf("Endpoints = %v, want %v", got, tt.want)
			}
		})
	}
}
