package buildtools

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// These tests guard the supply-chain pins described in
// docs/adr/0018-supply-chain-pins.md: a tag that a third party moves must not
// change what CI or a release runs.

var (
	usesLine = regexp.MustCompile(`^\s*(?:-\s+)?uses:\s*([^\s#]+)\s*(?:#\s*(\S+))?`)
	fullSHA  = regexp.MustCompile(`@[0-9a-f]{40}$`)
	semver   = regexp.MustCompile(`^v\d+\.\d+\.\d+$`)
	fromLine = regexp.MustCompile(`(?i)^FROM\s+(?:--platform=\S+\s+)?(\S+)`)
	digestOK = regexp.MustCompile(`^[^@\s]+:[^@\s]+@sha256:[0-9a-f]{64}$`)
)

// workflowFiles returns every workflow and local composite action, relative
// to the repository root.
func workflowFiles(t *testing.T) []string {
	t.Helper()
	var files []string
	for _, pattern := range []string{".github/workflows/*.yml", ".github/actions/*/action.yml"} {
		matches, err := filepath.Glob(filepath.Join("..", "..", pattern))
		if err != nil {
			t.Fatalf("glob %s: %v", pattern, err)
		}
		for _, m := range matches {
			rel, err := filepath.Rel(filepath.Join("..", ".."), m)
			if err != nil {
				t.Fatal(err)
			}
			files = append(files, rel)
		}
	}
	if len(files) == 0 {
		t.Fatal("found no workflows")
	}
	return files
}

// checkUses reports why a uses: reference breaks the pinning rule, or "" if it
// keeps it. Local actions and GitHub's own actions/* are exempt; everything
// else needs a full commit SHA and its exact version in a comment.
func checkUses(ref, comment string) string {
	switch {
	case strings.HasPrefix(ref, "./"), strings.HasPrefix(ref, "actions/"):
		return ""
	case !fullSHA.MatchString(ref):
		return "is not pinned to a full commit SHA"
	case !semver.MatchString(comment):
		return "has no exact version comment such as # v1.2.3"
	}
	return ""
}

func TestCheckUses(t *testing.T) {
	sha := strings.Repeat("a", 40)
	tests := []struct {
		ref, comment string
		ok           bool
	}{
		{"./.github/actions/setup-go", "", true},
		{"actions/checkout@v7", "", true},
		{"docker/login-action@v4", "", false},
		{"docker/login-action@" + sha, "", false},
		{"docker/login-action@" + sha, "v4", false},
		{"docker/login-action@" + sha[:39], "v4.8.0", false},
		{"docker/login-action@" + sha, "v4.8.0", true},
		{"anchore/sbom-action/download-syft@" + sha, "v0.24.4", true},
	}
	for _, tt := range tests {
		if got := checkUses(tt.ref, tt.comment) == ""; got != tt.ok {
			t.Errorf("checkUses(%q, %q) ok = %v, want %v", tt.ref, tt.comment, got, tt.ok)
		}
	}
}

func TestThirdPartyActionsPinnedBySHA(t *testing.T) {
	for _, name := range workflowFiles(t) {
		for i, line := range strings.Split(readRepoFile(t, name), "\n") {
			m := usesLine.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			if why := checkUses(m[1], m[2]); why != "" {
				t.Errorf("%s:%d: %s %s", name, i+1, m[1], why)
			}
		}
	}
}

func TestDependabotWatchesCompositeActions(t *testing.T) {
	var cfg struct {
		Updates []struct {
			Ecosystem   string   `yaml:"package-ecosystem"`
			Directory   string   `yaml:"directory"`
			Directories []string `yaml:"directories"`
		} `yaml:"updates"`
	}
	if err := yaml.Unmarshal([]byte(readRepoFile(t, ".github/dependabot.yml")), &cfg); err != nil {
		t.Fatal(err)
	}
	dirs := map[string]bool{}
	for _, u := range cfg.Updates {
		if u.Ecosystem != "github-actions" {
			continue
		}
		dirs[u.Directory] = true
		for _, d := range u.Directories {
			dirs[d] = true
		}
	}
	for _, want := range []string{"/", "/.github/actions/*"} {
		if !dirs[want] {
			t.Errorf("dependabot github-actions updates do not cover %s; got %v", want, dirs)
		}
	}
}

func TestDockerfileBaseImagesPinnedByDigest(t *testing.T) {
	stages := map[string]bool{}
	for i, line := range strings.Split(readRepoFile(t, "Dockerfile"), "\n") {
		m := fromLine.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		// FROM an earlier build stage is not a base image.
		if !stages[strings.ToLower(m[1])] && !digestOK.MatchString(m[1]) {
			t.Errorf("Dockerfile:%d: base image %s is not pinned by tag and digest", i+1, m[1])
		}
		if f := strings.Fields(line); len(f) >= 2 && strings.EqualFold(f[len(f)-2], "AS") {
			stages[strings.ToLower(f[len(f)-1])] = true
		}
	}
}

// releaseWorkflow is the part of release.yml these tests read.
type releaseWorkflow struct {
	Permissions yaml.Node `yaml:"permissions"`
	Jobs        map[string]struct {
		Permissions map[string]string `yaml:"permissions"`
		Steps       []struct {
			ID   string            `yaml:"id"`
			Uses string            `yaml:"uses"`
			With map[string]string `yaml:"with"`
		} `yaml:"steps"`
	} `yaml:"jobs"`
}

func readRelease(t *testing.T) releaseWorkflow {
	t.Helper()
	var wf releaseWorkflow
	if err := yaml.Unmarshal([]byte(readRepoFile(t, ".github/workflows/release.yml")), &wf); err != nil {
		t.Fatal(err)
	}
	return wf
}

func TestReleasePermissionsPerJob(t *testing.T) {
	wf := readRelease(t)
	// Workflow level grants nothing; each job asks for what it needs.
	switch wf.Permissions.Kind {
	case yaml.MappingNode:
		if len(wf.Permissions.Content) != 0 {
			t.Errorf("release.yml workflow-level permissions should be {}, got %d entries", len(wf.Permissions.Content)/2)
		}
	default:
		t.Errorf("release.yml should set workflow-level permissions to {}")
	}
	var archive, image bool
	for name, job := range wf.Jobs {
		p := job.Permissions
		if p == nil {
			t.Errorf("job %s has no permissions block", name)
			continue
		}
		if p["contents"] == "write" && p["packages"] == "write" {
			t.Errorf("job %s has both contents: write and packages: write", name)
		}
		attests := false
		for _, s := range job.Steps {
			if strings.HasPrefix(s.Uses, "actions/attest-build-provenance@") {
				attests = true
			}
		}
		if attests && (p["id-token"] != "write" || p["attestations"] != "write") {
			t.Errorf("job %s attests but lacks id-token: write and attestations: write", name)
		}
		if !attests && (p["id-token"] != "" || p["attestations"] != "") {
			t.Errorf("job %s does not attest but has id-token or attestations permission", name)
		}
		archive = archive || (p["contents"] == "write" && attests)
		image = image || (p["packages"] == "write" && attests)
	}
	if !archive {
		t.Error("no release job with contents: write attests its archives")
	}
	if !image {
		t.Error("no release job with packages: write attests its image")
	}
}

func TestReleasePinsGoreleaserExactly(t *testing.T) {
	found := false
	for _, job := range readRelease(t).Jobs {
		for _, s := range job.Steps {
			if !strings.HasPrefix(s.Uses, "goreleaser/goreleaser-action@") {
				continue
			}
			found = true
			if v := s.With["version"]; !semver.MatchString(v) {
				t.Errorf("goreleaser version %q is not an exact version", v)
			}
		}
	}
	if !found {
		t.Fatal("release.yml does not run goreleaser")
	}
}

func TestReleaseLatestOnlyForStableTags(t *testing.T) {
	for _, job := range readRelease(t).Jobs {
		for _, s := range job.Steps {
			if !strings.HasPrefix(s.Uses, "docker/build-push-action@") {
				continue
			}
			for _, tag := range strings.Split(s.With["tags"], "\n") {
				if strings.HasSuffix(strings.TrimSpace(tag), ":latest") {
					t.Errorf("image tag %q is pushed for every tag, including pre-releases", tag)
				}
			}
			if !strings.Contains(s.With["tags"], "!contains(github.ref_name, '-')") {
				t.Errorf("image tags do not guard :latest against pre-release tags: %q", s.With["tags"])
			}
			if s.With["sbom"] != "true" {
				t.Error("the release image is pushed without an SBOM attestation")
			}
		}
	}
}

func TestGoreleaserPublishesSBOM(t *testing.T) {
	var cfg struct {
		SBOMs []struct {
			Artifacts string `yaml:"artifacts"`
		} `yaml:"sboms"`
	}
	b, err := os.ReadFile(filepath.Join("..", "..", ".goreleaser.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(b, &cfg); err != nil {
		t.Fatal(err)
	}
	for _, s := range cfg.SBOMs {
		if s.Artifacts == "archive" {
			return
		}
	}
	t.Error(".goreleaser.yaml publishes no SBOM for the archives")
}
