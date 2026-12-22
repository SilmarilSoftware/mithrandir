package buildtools

import (
	"strings"
	"testing"
)

// A job ends at the next key in the jobs mapping.
func ciJob(t *testing.T, workflow, name string) string {
	t.Helper()
	_, body, ok := strings.Cut(workflow, "\n  "+name+":\n")
	if !ok {
		t.Fatalf("ci.yml has no %s job", name)
	}
	end := 0
	for line := range strings.Lines(body) {
		if strings.TrimSpace(line) != "" && !strings.HasPrefix(line, "    ") {
			break
		}
		end += len(line)
	}
	return body[:end]
}

// The old edge publisher ran independently and could ship an image that
// failed smoke testing on the very same commit.
func TestEdgeRequiresValidatedImage(t *testing.T) {
	ci := readRepoFile(t, ".github/workflows/ci.yml")
	release := readRepoFile(t, ".github/workflows/release.yml")
	if strings.Contains(release, "mithrandir:edge") || strings.Contains(release, "\n  edge:") {
		t.Error("release.yml can publish edge independently of CI")
	}
	image := ciJob(t, ci, "image")
	edge := ciJob(t, ci, "edge")
	if strings.Contains(image, "continue-on-error") || strings.Contains(image, "packages: write") {
		t.Error("image validation must block on failure and cannot publish packages")
	}
	var ok bool
	for _, step := range []string{"make image-multiarch", "make image-smoke", "make image-scan", "actions/upload-artifact@"} {
		_, image, ok = strings.Cut(image, step)
		if !ok {
			t.Fatalf("missing or out of order before publication: %s", step)
		}
	}
	for _, guard := range []string{
		"needs: image", "needs.image.result == 'success'", "github.event_name == 'push'",
		"github.ref == 'refs/heads/main'", "actions/download-artifact@", "needs.image.outputs.artifact != ''",
		"artifact-ids: ${{ needs.image.outputs.artifact }}", "git/ref/heads/main",
		"group: release-edge", "queue: max",
		"skopeo copy --all --preserve-digests",
	} {
		if !strings.Contains(edge, guard) {
			t.Errorf("edge job is missing %q", guard)
		}
	}
	if strings.Contains(edge, "build-push-action") || strings.Contains(edge, "actions/checkout") {
		t.Error("edge must publish the validated archive without rebuilding from source")
	}
}
