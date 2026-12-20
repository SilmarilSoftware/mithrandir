package buildtools

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readRepoFile(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(b)
}

// toolPaths returns the package paths named by tool directives in go.mod
// source, in both the single-line and the block form.
func toolPaths(gomod string) map[string]bool {
	tools := map[string]bool{}
	inBlock := false
	for _, line := range strings.Split(gomod, "\n") {
		line = strings.TrimSpace(line)
		if i := strings.Index(line, "//"); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		switch {
		case line == "tool (":
			inBlock = true
		case inBlock && line == ")":
			inBlock = false
		case inBlock && line != "":
			tools[line] = true
		case strings.HasPrefix(line, "tool "):
			tools[strings.TrimSpace(strings.TrimPrefix(line, "tool "))] = true
		}
	}
	return tools
}

func TestToolPaths(t *testing.T) {
	got := toolPaths("module x\n\ntool example.com/a\n\ntool (\n\texample.com/b // why\n\texample.com/c\n)\n")
	for _, want := range []string{"example.com/a", "example.com/b", "example.com/c"} {
		if !got[want] {
			t.Errorf("toolPaths missed %s; got %v", want, got)
		}
	}
	if len(got) != 3 {
		t.Errorf("toolPaths returned %d entries, want 3: %v", len(got), got)
	}
}

func TestGoModPinsDeveloperTools(t *testing.T) {
	tools := toolPaths(readRepoFile(t, "go.mod"))
	tests := []struct {
		name string
		path string
	}{
		{"sqlc", "github.com/sqlc-dev/sqlc/cmd/sqlc"},
		{"goose", "github.com/pressly/goose/v3/cmd/goose"},
		{"golangci-lint", "github.com/golangci/golangci-lint/v2/cmd/golangci-lint"},
		{"govulncheck", "golang.org/x/vuln/cmd/govulncheck"},
		{"gitleaks", "github.com/zricethezav/gitleaks/v8"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !tools[tt.path] {
				t.Errorf("go.mod has no tool directive for %s", tt.path)
			}
		})
	}
}

func TestMakefileRunsToolsThroughGoTool(t *testing.T) {
	makefile := readRepoFile(t, "Makefile")
	tests := []struct {
		name string
		want string
	}{
		{"lint", "go tool golangci-lint run"},
		{"gen", "go tool sqlc generate"},
		{"secrets", "go tool gitleaks git"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !strings.Contains(makefile, tt.want) {
				t.Errorf("Makefile does not run %q", tt.want)
			}
		})
	}
}

func TestCIUsesPinnedTools(t *testing.T) {
	ci := readRepoFile(t, filepath.Join(".github", "workflows", "ci.yml"))
	if !strings.Contains(ci, "make lint") {
		t.Error("ci.yml does not run make lint")
	}
	if strings.Contains(ci, "golangci-lint-action") {
		t.Error("ci.yml still uses golangci-lint-action; lint must run through make lint")
	}
	if !strings.Contains(ci, "go tool govulncheck") {
		t.Error("ci.yml does not run govulncheck through go tool")
	}
	if !strings.Contains(ci, "make secrets") || !strings.Contains(ci, "make image-scan") {
		t.Error("ci.yml does not run make secrets and make image-scan")
	}
	if strings.Contains(ci, "govulncheck@") {
		t.Error("ci.yml runs an unpinned govulncheck@version; use go tool govulncheck")
	}
}

// TestOnlyInternalAIImportsGenkit enforces the boundary in AGENTS.md: the rest
// of the app uses Mithrandir's own ai interface, never Genkit directly.
func TestOnlyInternalAIImportsGenkit(t *testing.T) {
	onlyImportedBy(t, "github.com/firebase/genkit", filepath.Join("internal", "ai"))
}

// TestOnlyMCPServerImportsTheMCPSDK keeps the MCP protocol in one package,
// as docs/architecture.md says.
func TestOnlyMCPServerImportsTheMCPSDK(t *testing.T) {
	onlyImportedBy(t, "github.com/modelcontextprotocol/go-sdk", filepath.Join("internal", "mcpserver"))
}

// onlyImportedBy fails for any Go file outside dir that imports a package
// under prefix.
func onlyImportedBy(t *testing.T, prefix, dir string) {
	t.Helper()
	root := filepath.Join("..", "..")
	allowed := filepath.Join(root, dir) + string(filepath.Separator)
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "web":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasPrefix(path, allowed) {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			if strings.HasPrefix(strings.Trim(imp.Path.Value, `"`), prefix) {
				t.Errorf("%s imports %s; only %s may import it", path, imp.Path.Value, dir)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestDistributionsShipNotices guards #388: the image and the release
// archives carry Mithrandir's LICENSE and NOTICE and the generated
// third-party notices, and make gen keeps those notices current.
func TestDistributionsShipNotices(t *testing.T) {
	notices := []string{"LICENSE", "NOTICE", "THIRD_PARTY_NOTICES"}
	for _, name := range notices {
		if readRepoFile(t, name) == "" {
			t.Errorf("%s is empty", name)
		}
	}
	if !strings.Contains(readRepoFile(t, "Dockerfile"), "COPY "+strings.Join(notices, " ")+" /usr/share/doc/mithrandir/") {
		t.Error("the Dockerfile does not copy LICENSE, NOTICE and THIRD_PARTY_NOTICES to /usr/share/doc/mithrandir/")
	}
	goreleaser := readRepoFile(t, ".goreleaser.yaml")
	for _, name := range notices {
		if !strings.Contains(goreleaser, "\n      - "+name+"\n") {
			t.Errorf(".goreleaser.yaml archives do not list %s", name)
		}
	}
	if !strings.Contains(readRepoFile(t, "Makefile"), "go run ./internal/buildtools/cmd/notices") {
		t.Error("make gen does not regenerate THIRD_PARTY_NOTICES")
	}
}
