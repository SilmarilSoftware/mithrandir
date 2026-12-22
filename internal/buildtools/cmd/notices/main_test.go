package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// writeFiles creates each named file under root with its content.
func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLicenceFiles(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{"licence and notice", map[string]string{"LICENSE": "a", "NOTICE.txt": "b", "main.go": "c"}, []string{"LICENSE", "NOTICE.txt"}},
		{"any case and spelling", map[string]string{"license.md": "a", "Licence": "b", "COPYING": "c", "PATENTS": "d"}, []string{"COPYING", "Licence", "PATENTS", "license.md"}},
		{"none", map[string]string{"README.md": "a"}, nil},
		{"directories are not files", map[string]string{"LICENSES/MIT.txt": "a"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFiles(t, dir, tt.files)
			got, err := licenceFiles(dir)
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, f := range got {
				names = append(names, f.Name)
			}
			if !reflect.DeepEqual(names, tt.want) {
				t.Errorf("got %v, want %v", names, tt.want)
			}
		})
	}
}

func TestParseGoList(t *testing.T) {
	out := strings.Join([]string{
		"github.com/SilmarilSoftware/mithrandir\t\t/src\ttrue\t",
		"golang.org/x/text\tv0.30.0\t/mod/x/text\tfalse\t",
		"golang.org/x/text\tv0.30.0\t/mod/x/text\tfalse\t",
		"example.com/old\tv1.0.0\t/mod/old\tfalse\t/mod/new",
		"",
	}, "\n")
	got := parseGoList(out)
	want := []goModule{
		{Path: "example.com/old", Version: "v1.0.0", Dir: "/mod/new"},
		{Path: "golang.org/x/text", Version: "v0.30.0", Dir: "/mod/x/text"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestCheckGoModules(t *testing.T) {
	notices := render([]component{
		{Kind: "Go", Name: "standard library and runtime", Files: []file{{"LICENSE", "Go text"}}},
		{Kind: "Go module", Name: "example.com/a", Version: "v1.0.0", Files: []file{{"LICENSE", "Go text"}, {"PATENTS", "Patents"}}},
		{Kind: "web package", Name: "pkg", Version: "1.0.0", Licence: "MIT", Files: []file{{"LICENSE", "MIT text"}}},
	})
	a := goModule{Path: "example.com/a", Version: "v1.0.0"}
	for _, tt := range []struct {
		name    string
		mods    []goModule
		wantErr bool
	}{
		{"multiple labels for one module", []goModule{a}, false},
		{"added module", []goModule{a, {Path: "example.com/b", Version: "v1.0.0"}}, true},
		{"removed module", nil, true},
		{"changed version", []goModule{{Path: a.Path, Version: "v1.1.0"}}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFiles(t, dir, map[string]string{"THIRD_PARTY_NOTICES": string(notices)})
			path := filepath.Join(dir, "THIRD_PARTY_NOTICES")
			err := checkGoModules(path, tt.mods)
			if (err != nil) != tt.wantErr || err != nil && !strings.Contains(err.Error(), "make gen") {
				t.Errorf("checkGoModules error = %v, wantErr %v", err, tt.wantErr)
			}
			if got, err := os.ReadFile(path); err != nil || string(got) != string(notices) {
				t.Errorf("check changed the notices file: %v", err)
			}
		})
	}
}

// pnpmTree lays out packages the way pnpm does: each real package lives in
// .pnpm/<id>/node_modules/<name>, and its dependencies are its siblings there.
func pnpmTree(t *testing.T) string {
	t.Helper()
	web := t.TempDir()
	writeFiles(t, web, map[string]string{
		"package.json": `{"dependencies":{"app-dep":"1.0.0"},"devDependencies":{"@scope/runtime":"2.0.0","build-tool":"3.0.0","not-bundled":"1.0.0"}}`,

		".pnpm/app-dep@1.0.0/node_modules/app-dep/package.json": `{"name":"app-dep","version":"1.0.0","license":"MIT","dependencies":{"shared":"^1"},"optionalDependencies":{"platform-only":"1"}}`,
		".pnpm/app-dep@1.0.0/node_modules/app-dep/LICENSE":      "MIT text\r\n",
		".pnpm/shared@1.1.0/node_modules/shared/package.json":   `{"name":"shared","version":"1.1.0","license":"ISC"}`,
		".pnpm/shared@1.1.0/node_modules/shared/LICENSE":        "ISC text\n",

		".pnpm/@scope+runtime@2.0.0/node_modules/@scope/runtime/package.json": `{"name":"@scope/runtime","version":"2.0.0","license":"Apache-2.0","dependencies":{"shared":"^1"}}`,
		".pnpm/@scope+runtime@2.0.0/node_modules/@scope/runtime/LICENSE":      "MIT text\n",
		".pnpm/@scope+runtime@2.0.0/node_modules/@scope/runtime/NOTICE":       "Scope notice\n",

		".pnpm/build-tool@3.0.0/node_modules/build-tool/package.json": `{"name":"build-tool","version":"3.0.0","license":"MIT","dependencies":{"heavy":"1"}}`,
		".pnpm/build-tool@3.0.0/node_modules/build-tool/LICENSE.md":   "MIT text\n",
	})
	link := func(target, name string) {
		p := filepath.Join(web, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(web, filepath.FromSlash(target)), p); err != nil {
			t.Fatal(err)
		}
	}
	link(".pnpm/app-dep@1.0.0/node_modules/app-dep", "node_modules/app-dep")
	link(".pnpm/@scope+runtime@2.0.0/node_modules/@scope/runtime", "node_modules/@scope/runtime")
	link(".pnpm/build-tool@3.0.0/node_modules/build-tool", "node_modules/build-tool")
	link(".pnpm/shared@1.1.0/node_modules/shared", ".pnpm/app-dep@1.0.0/node_modules/shared")
	link(".pnpm/shared@1.1.0/node_modules/shared", ".pnpm/@scope+runtime@2.0.0/node_modules/shared")
	return web
}

func TestWebComponents(t *testing.T) {
	web := pnpmTree(t)
	roots := []webRoot{{Name: "@scope/runtime", Walk: true}, {Name: "build-tool"}}
	got, err := webComponents(web, roots)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, c := range got {
		names = append(names, c.Name+" "+c.Version+" "+c.Licence)
	}
	// app-dep comes from dependencies and pulls in shared once; the optional
	// dependency is skipped; build-tool is not walked, so heavy is not needed;
	// not-bundled is a devDependency nobody named.
	want := []string{"@scope/runtime 2.0.0 Apache-2.0", "app-dep 1.0.0 MIT", "build-tool 3.0.0 MIT", "shared 1.1.0 ISC"}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("got %v, want %v", names, want)
	}
}

func TestWebComponentsRefusesLicences(t *testing.T) {
	tests := []struct {
		name, pkg, wantErr string
	}{
		{"not permissive", `{"name":"app-dep","version":"1.0.0","license":"GPL-3.0"}`, "GPL-3.0"},
		{"no licence", `{"name":"app-dep","version":"1.0.0"}`, "no licence"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			web := pnpmTree(t)
			writeFiles(t, web, map[string]string{".pnpm/app-dep@1.0.0/node_modules/app-dep/package.json": tt.pkg})
			_, err := webComponents(web, nil)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("got %v, want an error naming %q", err, tt.wantErr)
			}
		})
	}
}

func TestWebComponentsMissingRoot(t *testing.T) {
	web := pnpmTree(t)
	if _, err := webComponents(web, []webRoot{{Name: "absent"}}); err == nil {
		t.Error("want an error for a root that is not installed")
	}
}

func TestRenderGroupsIdenticalTexts(t *testing.T) {
	comps := []component{
		{Kind: "Go module", Name: "b.example/two", Version: "v1.0.0", Files: []file{{"LICENSE", "MIT text"}}},
		{Kind: "Go module", Name: "a.example/one", Version: "v0.1.0", Files: []file{{"LICENSE", "MIT text"}, {"NOTICE", "One notice"}}},
		{Kind: "web package", Name: "pkg", Version: "1.0.0", Licence: "MIT", Files: []file{{"LICENSE", "Other text"}}},
	}
	got := string(render(comps))
	if strings.Count(got, "MIT text") != 1 {
		t.Errorf("identical texts should appear once:\n%s", got)
	}
	for _, want := range []string{
		"Go module a.example/one v0.1.0 (LICENSE)\nGo module b.example/two v1.0.0 (LICENSE)\n\nMIT text",
		"Go module a.example/one v0.1.0 (NOTICE)\n\nOne notice",
		"web package pkg 1.0.0, MIT (LICENSE)\n\nOther text",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if again := string(render(comps)); again != got {
		t.Error("render is not deterministic")
	}
}

func TestRenderNotesMissingFile(t *testing.T) {
	got := string(render([]component{{Kind: "web package", Name: "bare", Version: "1.0.0", Licence: "MIT"}}))
	if !strings.Contains(got, "web package bare 1.0.0, MIT: the package ships no licence file") {
		t.Errorf("got:\n%s", got)
	}
}
