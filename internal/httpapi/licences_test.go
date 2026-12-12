package httpapi

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"testing"

	"github.com/SilmarilSoftware/mithrandir"
)

// The licence texts are served as shipped, to anyone: they are public.
func TestLicences(t *testing.T) {
	srv := serve(t, func(context.Context) error { return nil })
	for _, tt := range []struct {
		file string
		want []byte
	}{
		{"LICENSE", mithrandir.License},
		{"NOTICE", mithrandir.Notice},
		{"THIRD_PARTY_NOTICES", mithrandir.ThirdPartyNotices},
	} {
		t.Run(tt.file, func(t *testing.T) {
			resp, err := http.Get(srv.URL + "/api/v1/licences/" + tt.file)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			body, _ := io.ReadAll(resp.Body)
			if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "text/plain; charset=utf-8" {
				t.Errorf("GET %s = %d %q", tt.file, resp.StatusCode, resp.Header.Get("Content-Type"))
			}
			if len(tt.want) == 0 || !bytes.Equal(body, tt.want) {
				t.Errorf("GET %s returned %d bytes, want the %d embedded", tt.file, len(body), len(tt.want))
			}
		})
	}
	if !bytes.Contains(mithrandir.ThirdPartyNotices, []byte("Third-party notices for Mithrandir")) {
		t.Error("the embedded THIRD_PARTY_NOTICES is not the generated file")
	}
	if status, _, _ := get(t, srv.URL+"/api/v1/licences/go.mod"); status != http.StatusUnprocessableEntity {
		t.Errorf("GET /api/v1/licences/go.mod = %d, want 422", status)
	}
}
