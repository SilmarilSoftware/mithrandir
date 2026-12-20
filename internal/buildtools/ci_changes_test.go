package buildtools

import (
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestCIChanges(t *testing.T) {
	const all = "go golint web repo generated migrations providers audit e2e release"
	tests := []struct{ paths, want string }{
		{"", ""},
		{"docs/testing.md CONTRIBUTING.md .github/PULL_REQUEST_TEMPLATE.md", ""},
		{".gitignore .gitleaksignore .github/dependabot.yml", ""},
		{"testdata/providers/google/README.md internal/ai/README.md web/README.md", ""},
		{"README.md", "repo"},
		{"docs/install.md", "repo"},
		{"SECURITY.md", "repo"},
		{"site/index.html", "repo"},
		{"docs/media/hero.png", "repo"},
		{"deploy/unraid/mithrandir.xml", "repo"},
		{"scripts/harness-suite.sh", "repo"},
		{"web/src/lib/components/shell/Wizard.svelte", "web repo e2e release"},
		{"web/static/brand/favicon.svg", "web repo e2e release"},
		{"web/static/guide.md", "web e2e release"},
		{"web/src/app.css docs/ui.md", "web e2e release"},
		{"web/src/lib/api/schema.d.ts", "web generated e2e release"},
		{"web/pnpm-lock.yaml", "web generated audit e2e release"},
		{"web/src/lib/api/client.test.ts", "web"},
		{"web/e2e/journey.spec.ts", "web e2e"},
		{"web/e2e/plex-real.spec.ts", "web"},
		{"internal/catalog/catalog.go", "go golint generated e2e release"},
		{"internal/ai/transport.go", "go golint generated providers e2e release"},
		{"internal/chat/turn_test.go", "go golint generated providers"},
		{"testdata/providers/google/Chat.json", "go providers"},
		{"testdata/fakeplex/small.json", "go e2e"},
		{"internal/store/migrations/0001_app_settings.sql", "go golint generated migrations e2e release"},
		{"api/openapi.json", "go web generated e2e release"},
		{"README.md web/src/app.css internal/app/app.go", "go golint web repo generated e2e release"},
		{".golangci.yml", "golint"},
		{"Dockerfile", "repo"},
		{"scripts/image-scan.sh scripts/image-smoke.sh .dockerignore", ""},
		{".goreleaser.yaml", "repo release"},
		{"scripts/release-smoke.sh", "release"},
		{".github/workflows/ci.yml", all},
		{".github/actions/setup-go/action.yml", all},
		{"scripts/ci-changes.sh", all},
		{"go.sum", "go golint generated migrations providers e2e release"},
		{"new-kind-of-file", all},
		{"--all", all},
	}
	for _, tt := range tests {
		t.Run(tt.paths, func(t *testing.T) {
			cmd := exec.Command("../../scripts/ci-changes.sh")
			if tt.paths == "--all" {
				cmd.Args = append(cmd.Args, "--all")
			} else {
				cmd.Stdin = strings.NewReader(strings.ReplaceAll(tt.paths, " ", "\n") + "\n")
			}
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("ci-changes.sh: %v\n%s", err, out)
			}
			// Missing outputs also run jobs, so check explicit false values too.
			var want string
			enabled := strings.Fields(tt.want)
			for _, key := range strings.Fields(all) {
				want += key + "=" + strconv.FormatBool(slices.Contains(enabled, key)) + "\n"
			}
			if string(out) != want {
				t.Errorf("got:\n%swant:\n%s", out, want)
			}
		})
	}
}
