// Command notices writes THIRD_PARTY_NOTICES: the licence texts of the
// third-party code compiled into the mithrandir binary and bundled into its
// web interface. `make gen` runs it, so the file follows go.mod and the web
// lockfile, and the image and release archives ship it with LICENSE and
// NOTICE (#388).
//
// It reads the Go module cache through `go list` and the installed web
// packages in web/node_modules, so run it after `make web-deps`.
// The read-only -check-go-modules mode needs only Go.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// platforms are the release targets. Their dependency sets differ a little,
// so the notices cover all of them.
var platforms = [][2]string{{"linux", "amd64"}, {"linux", "arm64"}, {"darwin", "amd64"}, {"darwin", "arm64"}}

// bundledDevDeps are devDependencies whose code ends up in the built web
// interface, beside everything in web/package.json's dependencies. Walk
// follows their own dependencies; vite only injects a small helper, and its
// dependencies are build tools, some of them platform-specific.
var bundledDevDeps = []webRoot{
	{Name: "svelte", Walk: true},
	{Name: "@sveltejs/kit", Walk: true},
	{Name: "tailwindcss", Walk: true},
	{Name: "vite"},
}

// permissive are the SPDX licences a bundled web package may carry. Anything
// else stops the generator, so a new dependency with other terms is noticed
// (the project is Apache 2.0 and takes no restrictive dependencies).
var permissive = map[string]bool{
	"MIT": true, "MIT-0": true, "ISC": true, "0BSD": true, "BSD-2-Clause": true,
	"BSD-3-Clause": true, "Apache-2.0": true, "OFL-1.1": true, "CC0-1.0": true,
	"BlueOak-1.0.0": true, "Unlicense": true,
}

// undeclared names the licence of a web package whose package.json has no
// "license" field, checked by reading its LICENSE file.
var undeclared = map[string]string{
	"svelte-toolbelt": "MIT",
}

type file struct{ Name, Text string }

type component struct {
	Kind, Name, Version string
	Licence             string // SPDX expression, web packages only
	Files               []file
}

type goModule struct{ Path, Version, Dir string }

type webRoot struct {
	Name string
	Walk bool
}

func main() {
	out := flag.String("o", "THIRD_PARTY_NOTICES", "output file")
	web := flag.String("web", "web", "the web app directory, with node_modules installed")
	check := flag.Bool("check-go-modules", false, "check the Go modules in the existing notices without writing them")
	flag.Parse()
	if err := run(context.Background(), *out, *web, *check); err != nil {
		fmt.Fprintln(os.Stderr, "notices:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, out, web string, check bool) error {
	mods, err := goModules(ctx)
	if err != nil {
		return err
	}
	if check {
		return checkGoModules(out, mods)
	}
	gocomps, err := goComponents(ctx, mods)
	if err != nil {
		return err
	}
	webcomps, err := webComponents(web, bundledDevDeps)
	if err != nil {
		return err
	}
	return os.WriteFile(out, render(append(gocomps, webcomps...)), 0o644) //nolint:gosec // a committed, public document
}

// goComponents collects the licence files for Go and the shipped modules.
func goComponents(ctx context.Context, mods []goModule) ([]component, error) {
	goroot, err := exec.CommandContext(ctx, "go", "env", "GOROOT").Output()
	if err != nil {
		return nil, fmt.Errorf("go env GOROOT: %w", err)
	}
	std, err := licenceFiles(strings.TrimSpace(string(goroot)))
	if err != nil {
		return nil, fmt.Errorf("the Go distribution's LICENSE: %w", err)
	}
	if len(std) == 0 {
		return nil, errors.New("the Go distribution has no LICENSE file")
	}
	comps := []component{{Kind: "Go", Name: "standard library and runtime", Files: std}}
	for _, m := range mods {
		files, err := licenceFiles(m.Dir)
		if err != nil {
			return nil, err
		}
		if len(files) == 0 {
			return nil, fmt.Errorf("module %s %s has no licence file in %s", m.Path, m.Version, m.Dir)
		}
		comps = append(comps, component{Kind: "Go module", Name: m.Path, Version: m.Version, Files: files})
	}
	return comps, nil
}

// goModules lists every module compiled into cmd/mithrandir on any release platform.
func goModules(ctx context.Context) ([]goModule, error) {
	const format = `{{with .Module}}{{.Path}}	{{.Version}}	{{.Dir}}	{{.Main}}	{{with .Replace}}{{.Dir}}{{end}}{{end}}`
	var listed strings.Builder
	for _, p := range platforms {
		cmd := exec.CommandContext(ctx, "go", "list", "-deps", "-f", format, "./cmd/mithrandir")
		cmd.Env = append(os.Environ(), "GOOS="+p[0], "GOARCH="+p[1], "CGO_ENABLED=0")
		cmd.Stderr = os.Stderr
		b, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("go list for %s/%s: %w", p[0], p[1], err)
		}
		listed.Write(b)
	}
	return parseGoList(listed.String()), nil
}

// Imports can change what ships even when go.mod is unchanged. A module
// appears once per licence file in render's output, so compare sets.
func checkGoModules(path string, mods []goModule) error {
	data, err := os.ReadFile(path) //nolint:gosec // the same local file the generator writes
	if err != nil {
		return fmt.Errorf("read notices (run make gen): %w", err)
	}
	labels := map[string]bool{}
	for line := range strings.Lines(string(data)) {
		if label, _, ok := strings.Cut(line, " ("); ok && strings.HasPrefix(label, "Go module ") {
			labels[label] = true
		}
	}
	for _, m := range mods {
		label := "Go module " + m.Path + " " + m.Version
		if !labels[label] {
			return fmt.Errorf("%s is missing from %s. Run make gen", label, path)
		}
		delete(labels, label)
	}
	if len(labels) > 0 {
		return fmt.Errorf("%s lists modules no longer shipped. Run make gen", path)
	}
	return nil
}

// parseGoList reads `go list` lines of path, version, dir, main and replace
// dir, and returns the non-main modules once each, sorted by path.
func parseGoList(out string) []goModule {
	seen := map[string]goModule{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 5 || f[3] == "true" {
			continue
		}
		m := goModule{Path: f[0], Version: f[1], Dir: f[2]}
		if f[4] != "" {
			m.Dir = f[4]
		}
		seen[m.Path] = m
	}
	mods := make([]goModule, 0, len(seen))
	for _, m := range seen {
		mods = append(mods, m)
	}
	sort.Slice(mods, func(i, j int) bool { return mods[i].Path < mods[j].Path })
	return mods
}

type packageJSON struct {
	Name         string            `json:"name"`
	Version      string            `json:"version"`
	License      string            `json:"license"`
	Dependencies map[string]string `json:"dependencies"`
}

// webComponents lists the web packages bundled into the interface: web's own
// dependencies and the given roots, with the dependencies of every walked
// package, resolved the way Node resolves them. Optional dependencies are
// skipped: they are platform-specific binaries, not bundled code.
func webComponents(web string, roots []webRoot) ([]component, error) {
	var app packageJSON
	if err := readJSON(filepath.Join(web, "package.json"), &app); err != nil {
		return nil, err
	}
	for name := range app.Dependencies {
		roots = append(roots, webRoot{Name: name, Walk: true})
	}

	seen := map[string]bool{}
	var comps []component
	var visit func(from, name string, walk bool) error
	visit = func(from, name string, walk bool) error {
		dir, err := resolve(from, name)
		if err != nil {
			return err
		}
		if seen[dir] {
			return nil
		}
		seen[dir] = true
		var pkg packageJSON
		if err := readJSON(filepath.Join(dir, "package.json"), &pkg); err != nil {
			return err
		}
		if pkg.License == "" {
			pkg.License = undeclared[pkg.Name]
		}
		if pkg.License == "" {
			return fmt.Errorf("web package %s %s declares no licence", pkg.Name, pkg.Version)
		}
		if !permissiveExpr(pkg.License) {
			return fmt.Errorf("web package %s %s is %s, which is not on the permissive list", pkg.Name, pkg.Version, pkg.License)
		}
		files, err := licenceFiles(dir)
		if err != nil {
			return err
		}
		comps = append(comps, component{Kind: "web package", Name: pkg.Name, Version: pkg.Version, Licence: pkg.License, Files: files})
		if !walk {
			return nil
		}
		for _, dep := range sortedKeys(pkg.Dependencies) {
			if err := visit(dir, dep, true); err != nil {
				return err
			}
		}
		return nil
	}
	sort.Slice(roots, func(i, j int) bool { return roots[i].Name < roots[j].Name })
	for _, r := range roots {
		if err := visit(web, r.Name, r.Walk); err != nil {
			return nil, err
		}
	}
	sort.Slice(comps, func(i, j int) bool {
		if comps[i].Name != comps[j].Name {
			return comps[i].Name < comps[j].Name
		}
		return comps[i].Version < comps[j].Version
	})
	return comps, nil
}

// permissiveExpr reports whether every licence in an SPDX expression such as
// "(MIT OR Apache-2.0)" is permissive.
func permissiveExpr(expr string) bool {
	r := strings.NewReplacer("(", " ", ")", " ", " OR ", " ", " AND ", " ")
	for _, id := range strings.Fields(r.Replace(expr)) {
		if !permissive[id] {
			return false
		}
	}
	return true
}

// resolve finds the real directory of package name as required from dir.
func resolve(dir, name string) (string, error) {
	for d := dir; ; d = filepath.Dir(d) {
		if filepath.Base(d) != "node_modules" {
			p := filepath.Join(d, "node_modules", filepath.FromSlash(name))
			if found, err := filepath.EvalSymlinks(p); err == nil {
				return found, nil
			}
		}
		if parent := filepath.Dir(d); parent == d {
			return "", fmt.Errorf("web package %s is not installed (needed from %s); run make web-deps", name, dir)
		}
	}
}

// licenceFiles returns the licence, notice, copying and patent files at the
// top of dir, sorted by name, with line endings and trailing space tidied.
func licenceFiles(dir string) ([]file, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var files []file
	for _, e := range entries {
		if e.IsDir() || !isLicenceName(e.Name()) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name())) //nolint:gosec // reading installed dependencies is the point
		if err != nil {
			return nil, err
		}
		files = append(files, file{Name: e.Name(), Text: tidy(string(b))})
	}
	return files, nil
}

func isLicenceName(name string) bool {
	lower := strings.ToLower(name)
	for _, prefix := range []string{"licen", "notice", "copying", "patents"} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func tidy(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t\r")
	}
	return strings.Trim(strings.Join(lines, "\n"), "\n")
}

const header = `Third-party notices for Mithrandir

Generated by ` + "`make gen`" + ` (internal/buildtools/cmd/notices). Do not edit.

Mithrandir itself is licensed under the Apache License, Version 2.0; see
LICENSE and NOTICE. This file holds the licences and notices of the
third-party software compiled into the mithrandir binary and bundled into its
web interface, for every release platform. The builtin embedding model is not
part of the binary; its LICENSE and NOTICE ship beside the model files.

Components that carry the same text are listed together above it.
`

// render writes the header, then each distinct licence or notice text once,
// below every component that carries it.
func render(comps []component) []byte {
	type group struct {
		labels []string
		text   string
	}
	var groups []*group
	byText := map[string]*group{}
	var bare []string
	for _, c := range sortComponents(comps) {
		label := c.Kind + " " + c.Name
		if c.Version != "" {
			label += " " + c.Version
		}
		if c.Licence != "" {
			label += ", " + c.Licence
		}
		if len(c.Files) == 0 {
			bare = append(bare, label+": the package ships no licence file")
		}
		for _, f := range c.Files {
			g := byText[f.Text]
			if g == nil {
				g = &group{text: f.Text}
				byText[f.Text] = g
				groups = append(groups, g)
			}
			g.labels = append(g.labels, label+" ("+f.Name+")")
		}
	}
	var b bytes.Buffer
	b.WriteString(header)
	rule := strings.Repeat("=", 78)
	for _, g := range groups {
		fmt.Fprintf(&b, "\n%s\n%s\n\n%s\n", rule, strings.Join(g.labels, "\n"), g.text)
	}
	if len(bare) > 0 {
		fmt.Fprintf(&b, "\n%s\n%s\n", rule, strings.Join(bare, "\n"))
	}
	return b.Bytes()
}

func sortComponents(comps []component) []component {
	out := append([]component(nil), comps...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind // Go, then Go module, then web package
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path) //nolint:gosec // a package manifest under web/
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return errors.Join(fmt.Errorf("read %s", path), err)
	}
	return nil
}
