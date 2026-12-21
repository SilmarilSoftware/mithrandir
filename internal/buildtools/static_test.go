package buildtools

import (
	"debug/elf"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestAppBinaryIsStatic builds the app as the image and the release archives
// do and fails if the binary needs a dynamic loader. The image's base has no
// libc, so such a binary cannot start there. CGO_ENABLED=0 alone does not
// prevent it: a dependency that loads shared libraries in pure Go, such as
// one importing github.com/ebitengine/purego, links libc dynamically anyway.
// hugot 0.9.1 did that through its CUDA backend and the image stopped
// starting.
func TestAppBinaryIsStatic(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "mithrandir")
	cmd := exec.Command("go", "build", "-trimpath", "-o", bin, "./cmd/mithrandir")
	cmd.Dir = filepath.Join("..", "..")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOEXPERIMENT=simd", "GOOS=linux", "GOARCH=amd64")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build ./cmd/mithrandir: %v\n%s", err, out)
	}
	f, err := elf.Open(bin)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	for _, p := range f.Progs {
		if p.Type == elf.PT_INTERP {
			t.Error("the app binary asks for a dynamic loader (PT_INTERP); the image cannot run it")
		}
	}
	libs, err := f.ImportedLibraries()
	if err != nil {
		t.Fatal(err)
	}
	if len(libs) > 0 {
		t.Errorf("the app binary links shared libraries %v; find the dependency that loads them (go mod why) and keep it out", libs)
	}
}
