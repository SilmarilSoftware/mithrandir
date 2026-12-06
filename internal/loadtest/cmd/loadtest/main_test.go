package main

import (
	"reflect"
	"testing"
)

func TestParseSizes(t *testing.T) {
	tests := []struct {
		in      string
		want    []size
		wantErr bool
	}{
		{"5000", []size{{5000, 0}}, false},
		{"5k, 50K,1m", []size{{5000, 0}, {50000, 0}, {1_000_000, 0}}, false},
		{"20k+3k", []size{{20000, 3000}}, false},
		{"", nil, true},
		{"lots", nil, true},
		{"5k+-1", nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := parseSizes(tt.in)
			if (err != nil) != tt.wantErr || !reflect.DeepEqual(got, tt.want) {
				t.Errorf("parseSizes(%q) = %v, %v; want %v, error %v", tt.in, got, err, tt.want, tt.wantErr)
			}
		})
	}
}
