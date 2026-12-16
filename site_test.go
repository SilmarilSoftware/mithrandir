package mithrandir_test

import (
	"html"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The homepage in site/ is published by pages.yml from main, so a broken
// image or a stale command would only show up on the live page. These tests
// check it against the repository instead.

const sitePage = "site/index.html"

// Every file the page and its styles load must be one `make site` puts in
// the built site: a file in site/, the README's media, the app's icons or
// the fonts scripts/site.sh copies.
func TestSiteFilesExist(t *testing.T) {
	page := readText(t, sitePage)
	css := readText(t, "site/style.css")
	build := readText(t, "scripts/site.sh")

	attr := regexp.MustCompile(`(?:src|href)="([^"]*)"`)
	cssURL := regexp.MustCompile(`url\('([^']*)'\)`)
	// og:image and the structured data name files by their full address.
	meta := regexp.MustCompile(`"\{\{url\}\}([^"]+)"`)
	var refs []string
	for _, m := range attr.FindAllStringSubmatch(page, -1) {
		refs = append(refs, m[1])
	}
	for _, m := range cssURL.FindAllStringSubmatch(css, -1) {
		refs = append(refs, m[1])
	}
	for _, m := range meta.FindAllStringSubmatch(page, -1) {
		refs = append(refs, m[1])
	}
	if len(refs) == 0 {
		t.Fatal("found no references in the page")
	}

	for _, ref := range refs {
		switch {
		case strings.HasPrefix(ref, "https://"), strings.HasPrefix(ref, "#"), ref == "./", ref == "{{url}}":
			continue
		case strings.HasPrefix(ref, "media/"):
			if _, err := os.Stat("docs/" + ref); err != nil {
				t.Errorf("%s: %v", ref, err)
			}
		case strings.HasPrefix(ref, "fonts/"):
			if !strings.Contains(build, `"$out/`+ref+`"`) {
				t.Errorf("%s: scripts/site.sh does not copy it", ref)
			}
		default:
			_, inSite := os.Stat("site/" + ref)
			_, inBrand := os.Stat("web/static/brand/" + ref)
			copied := strings.Contains(build, "web/static/brand/"+ref)
			if inSite != nil && (inBrand != nil || !copied) {
				t.Errorf("%s is neither in site/ nor an icon scripts/site.sh copies", ref)
			}
		}
	}
}

// The app is self-hosted and says so, so its homepage loads nothing from
// other hosts either: no fonts, scripts, styles or images from a CDN.
func TestSiteLoadsNothingFromOtherHosts(t *testing.T) {
	page := readText(t, sitePage)
	css := readText(t, "site/style.css")
	for _, re := range []*regexp.Regexp{
		regexp.MustCompile(`src="(https?:[^"]*)"`),
		regexp.MustCompile(`<link[^>]*href="(https?:[^"]*)"`),
		regexp.MustCompile(`@import[^;]*`),
	} {
		for _, m := range re.FindAllString(page+css, -1) {
			t.Errorf("loads from another host: %s", m)
		}
	}
	if regexp.MustCompile(`url\(['"]?https?:`).MatchString(css) {
		t.Error("style.css loads from another host")
	}
}

// Each command on the page must be one the README gives, character for
// character, so the two never tell people different things.
func TestSiteCommandsMatchTheReadme(t *testing.T) {
	page := readText(t, sitePage)
	readme := readText(t, "README.md")
	blocks := regexp.MustCompile(`(?s)<pre><code>(.*?)</code></pre>`).FindAllStringSubmatch(page, -1)
	if len(blocks) == 0 {
		t.Fatal("found no commands in the page")
	}
	for _, b := range blocks {
		if command := html.UnescapeString(b[1]); !strings.Contains(readme, command) {
			t.Errorf("the README does not have this command:\n%s", command)
		}
	}
}

// Links into this repository must name files that exist, and anchors must
// name headings.
func TestSiteLinksPointIntoTheRepository(t *testing.T) {
	page := readText(t, sitePage)
	const repo = "https://github.com/SilmarilSoftware/mithrandir"
	links := regexp.MustCompile(`href="(`+regexp.QuoteMeta(repo)+`[^"]*)"`).FindAllStringSubmatch(page, -1)
	if len(links) == 0 {
		t.Fatal("found no links to the repository")
	}
	for _, m := range links {
		link := m[1]
		file, ok := strings.CutPrefix(link, blobBase)
		if !ok {
			continue // the repository, its releases or issues
		}
		file, anchor, _ := strings.Cut(file, "#")
		if _, err := os.Stat(file); err != nil {
			t.Errorf("%s: %v", link, err)
			continue
		}
		if anchor != "" && !slices.Contains(headingAnchors(readText(t, file)), anchor) {
			t.Errorf("%s: no heading in %s has the anchor #%s", link, file, anchor)
		}
	}
}

// The page draws the app's wizard, so a change to the mark changes both.
func TestSiteWizardMatchesTheApp(t *testing.T) {
	shape := regexp.MustCompile(`viewBox="([^"]+)"[\s\S]*?\sd="([^"]+)"`)
	app := shape.FindStringSubmatch(readText(t, "web/src/lib/components/shell/Wizard.svelte"))
	_, symbol, _ := strings.Cut(readText(t, sitePage), `<symbol id="wizard"`)
	site := shape.FindStringSubmatch(symbol)
	if app == nil || site == nil {
		t.Fatal("found no wizard in Wizard.svelte or the page")
	}
	if site[1] != app[1] {
		t.Errorf("the page's wizard viewBox is %q, the app's is %q", site[1], app[1])
	}
	if site[2] != app[2] {
		t.Error("the page's wizard differs from Wizard.svelte; copy its path into site/index.html")
	}
}
