package buildtools

import (
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestCINoticeGeneration(t *testing.T) {
	ci := readRepoFile(t, ".github/workflows/ci.yml")
	if !strings.Contains(ciJob(t, ci, "changes"), "notices: ${{ steps.decide.outputs.notices }}") ||
		!strings.Contains(ciJob(t, ci, "generated"), "make gen-check GEN_NOTICES=${{ needs.changes.outputs.notices != 'false' }}") {
		t.Fatal("CI must pass the notices decision to make gen-check and default to full generation")
	}
	if !strings.Contains(ciJob(t, ci, "changes"), "app_go: ${{ steps.decide.outputs.app_go }}") ||
		!strings.Contains(ciJob(t, ci, "generated"), "needs.changes.outputs.app_go == 'true' && needs.changes.outputs.notices == 'false'") ||
		!strings.Contains(ciJob(t, ci, "generated"), "make notice-modules-check") ||
		!strings.Contains(readRepoFile(t, "Makefile"), "go run ./internal/buildtools/cmd/notices -check-go-modules") {
		t.Fatal("CI must check the shipped modules when app imports can change without full regeneration")
	}
	for _, flag := range []string{"", "GEN_NOTICES=true", "GEN_NOTICES=false"} {
		cmd := exec.Command("make", "--no-print-directory", "-n", "gen")
		cmd.Dir = "../.."
		if flag != "" {
			cmd.Args = append(cmd.Args, flag)
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("make gen %s dry run: %v\n%s", flag, err, out)
		}
		if strings.Contains(string(out), "go run ./internal/buildtools/cmd/notices") != (flag != "GEN_NOTICES=false") {
			t.Errorf("wrong notices decision for make gen %s:\n%s", flag, out)
		}
		for _, step := range []string{"sqlc generate", "cmd/openapi", "pnpm run gen:api", "go mod tidy"} {
			if !strings.Contains(string(out), step) {
				t.Errorf("make gen %s skipped %s", flag, step)
			}
		}
	}
}

func TestCIChanges(t *testing.T) {
	const broad = "go golint web repo generated migrations providers audit e2e release"
	const all = broad + " notices"
	const webConfig = "web generated audit e2e release"
	const webDeps = webConfig + " notices"
	const goDeps = "go golint generated migrations providers e2e release notices"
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
		{"web/pnpm-lock.yaml", webDeps},
		{"web/package.json", webDeps},
		{"web/pnpm-workspace.yaml", webConfig},
		{"web/.npmrc", webConfig},
		{"THIRD_PARTY_NOTICES", "repo generated e2e release notices"},
		{"web/package.json web/pnpm-lock.yaml THIRD_PARTY_NOTICES", webDeps + " repo"},
		{"web/src/lib/api/client.test.ts", "web"},
		{"web/e2e/journey.spec.ts", "web e2e"},
		{"web/e2e/plex-real.spec.ts", "web"},
		{"cmd/mithrandir/main.go", "go golint generated e2e release app_go"},
		{"licences.go", "go golint generated e2e release app_go"},
		{"internal/catalog/catalog.go", "go golint generated e2e release app_go"},
		{"internal/ai/transport.go", "go golint generated providers e2e release app_go"},
		{"internal/app/app.go THIRD_PARTY_NOTICES", "go golint repo generated e2e release notices app_go"},
		{"internal/chat/turn_test.go", "go golint generated providers"},
		{"internal/buildtools/cmd/notices/main.go", "go golint generated notices"},
		{"internal/buildtools/cmd/notices/render.go", "go golint generated notices"},
		{"internal/buildtools/cmd/notices/main_test.go", "go golint generated"},
		{"internal/buildtools/cmd/notices/main.go internal/buildtools/cmd/notices/main_test.go", "go golint generated notices"},
		{"internal/buildtools/cmd/coverage/main.go", "go golint generated"},
		{"testdata/providers/google/Chat.json", "go providers"},
		{"testdata/fakeplex/small.json", "go e2e"},
		{"internal/store/migrations/0001_app_settings.sql", "go golint generated migrations e2e release"},
		{"api/openapi.json", "go web generated e2e release"},
		{"README.md web/src/app.css internal/app/app.go", "go golint web repo generated e2e release app_go"},
		{".golangci.yml", "golint"},
		{"Dockerfile", "repo"},
		{"scripts/image-scan.sh scripts/image-smoke.sh .dockerignore", ""},
		{".goreleaser.yaml", "repo release"},
		{"scripts/release-smoke.sh", "release"},
		{".github/workflows/ci.yml", broad},
		{".github/actions/setup-go/action.yml", broad},
		{"scripts/ci-changes.sh", broad},
		{"Makefile", broad},
		{"go.mod", goDeps},
		{"go.sum", goDeps},
		{"new-kind-of-file", broad},
		{"go.mod new-kind-of-file", all},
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
			for _, key := range strings.Fields(all + " app_go") {
				want += key + "=" + strconv.FormatBool(slices.Contains(enabled, key)) + "\n"
			}
			if string(out) != want {
				t.Errorf("got:\n%swant:\n%s", out, want)
			}
		})
	}
}
