package mithrandir_test

import (
	"encoding/xml"
	"image/png"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The Unraid template and the Community Applications profile are read from
// main by CA, so a broken link or a renamed file would only show up in
// Unraid. These tests check them against the repository instead.

const (
	templatePath = "deploy/unraid/mithrandir.xml"
	rawBase      = "https://raw.githubusercontent.com/SilmarilSoftware/mithrandir/main/"
	blobBase     = "https://github.com/SilmarilSoftware/mithrandir/blob/main/"
	image        = "ghcr.io/silmarilsoftware/mithrandir"
)

type unraidTemplate struct {
	Version     string   `xml:"version,attr"`
	Name        string   `xml:"Name"`
	Repository  string   `xml:"Repository"`
	Support     string   `xml:"Support"`
	Project     string   `xml:"Project"`
	ReadMe      string   `xml:"ReadMe"`
	TemplateURL string   `xml:"TemplateURL"`
	Icon        string   `xml:"Icon"`
	WebUI       string   `xml:"WebUI"`
	Overview    string   `xml:"Overview"`
	Category    string   `xml:"Category"`
	Screenshots []string `xml:"Screenshot"`
	Branches    []struct {
		Tag string `xml:"Tag"`
	} `xml:"Branch"`
	Configs []struct {
		Name    string `xml:"Name,attr"`
		Target  string `xml:"Target,attr"`
		Default string `xml:"Default,attr"`
		Type    string `xml:"Type,attr"`
		Value   string `xml:",chardata"`
	} `xml:"Config"`
}

type caProfile struct {
	Profile string `xml:"Profile"`
	Icon    string `xml:"Icon"`
	WebPage string `xml:"WebPage"`
}

func readXML(t *testing.T, path string, v any) {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // G304: a fixed path in this repository
	if err != nil {
		t.Fatal(err)
	}
	if err := xml.Unmarshal(b, v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

func readText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // G304: a fixed path in this repository
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestUnraidTemplateFields(t *testing.T) {
	var tpl unraidTemplate
	readXML(t, templatePath, &tpl)
	var profile caProfile
	readXML(t, "ca_profile.xml", &profile)

	for name, got := range map[string]string{
		"Container version": tpl.Version,
		"Name":              tpl.Name,
		"Support":           tpl.Support,
		"Project":           tpl.Project,
		"Overview":          tpl.Overview,
		"Category":          tpl.Category,
		"Profile":           profile.Profile,
	} {
		if strings.TrimSpace(got) == "" {
			t.Errorf("%s is empty", name)
		}
	}
	if tpl.Version != "2" {
		t.Errorf("Container version = %q, want 2", tpl.Version)
	}
	if want := rawBase + templatePath; tpl.TemplateURL != want {
		t.Errorf("TemplateURL = %q, want this file's raw URL %q", tpl.TemplateURL, want)
	}
}

// Every image tag the template offers must be one the release workflow
// publishes.
func TestUnraidTemplateTagsArePublished(t *testing.T) {
	var tpl unraidTemplate
	readXML(t, templatePath, &tpl)
	release := readText(t, ".github/workflows/release.yml")

	tags := []string{strings.TrimPrefix(tpl.Repository, image+":")}
	if tags[0] == tpl.Repository {
		t.Fatalf("Repository = %q, want %s:<tag>", tpl.Repository, image)
	}
	for _, b := range tpl.Branches {
		tags = append(tags, b.Tag)
	}
	for _, tag := range tags {
		if !strings.Contains(release, image+":"+tag) {
			t.Errorf("tag %q is not published by release.yml", tag)
		}
	}
}

// Links into this repository must name files that exist, and anchors must
// name headings, so moving a file or renaming a heading fails here first.
func TestUnraidLinksPointIntoTheRepository(t *testing.T) {
	var tpl unraidTemplate
	readXML(t, templatePath, &tpl)
	var profile caProfile
	readXML(t, "ca_profile.xml", &profile)

	links := append([]string{tpl.TemplateURL, tpl.Icon, tpl.ReadMe, profile.Icon}, tpl.Screenshots...)
	for _, link := range links {
		path, anchor, _ := strings.Cut(link, "#")
		var file string
		switch {
		case strings.HasPrefix(path, rawBase):
			file = strings.TrimPrefix(path, rawBase)
		case strings.HasPrefix(path, blobBase):
			file = strings.TrimPrefix(path, blobBase)
		default:
			t.Errorf("%q is not a link to a file on main in this repository", link)
			continue
		}
		if _, err := os.Stat(file); err != nil {
			t.Errorf("%s: %v", link, err)
			continue
		}
		if anchor != "" && !slices.Contains(headingAnchors(readText(t, file)), anchor) {
			t.Errorf("%s: no heading in %s has the anchor #%s", link, file, anchor)
		}
	}
}

// headingAnchors returns GitHub's anchors for the Markdown headings in doc.
func headingAnchors(doc string) []string {
	drop := regexp.MustCompile(`[^a-z0-9 _-]`)
	var anchors []string
	for line := range strings.SplitSeq(doc, "\n") {
		if text, ok := strings.CutPrefix(strings.TrimLeft(line, "#"), " "); ok && strings.HasPrefix(line, "#") {
			anchors = append(anchors, strings.ReplaceAll(drop.ReplaceAllString(strings.ToLower(text), ""), " ", "-"))
		}
	}
	return anchors
}

func TestUnraidIconIsSquare(t *testing.T) {
	f, err := os.Open("deploy/unraid/icon.png")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	cfg, err := png.DecodeConfig(f)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Width != cfg.Height || cfg.Width < 256 {
		t.Errorf("icon is %dx%d, want a square of at least 256 pixels", cfg.Width, cfg.Height)
	}
}

// The port, path and variables must match the image: the port it exposes,
// the folder its database lives in, and variables the install guide
// documents.
func TestUnraidConfigMatchesTheImage(t *testing.T) {
	var tpl unraidTemplate
	readXML(t, templatePath, &tpl)
	dockerfile := readText(t, "Dockerfile")
	install := readText(t, "docs/install.md")
	_, configuration, _ := strings.Cut(install, "\n## Configuration\n")
	configuration, _, _ = strings.Cut(configuration, "\n## ")

	types := map[string]int{}
	for _, c := range tpl.Configs {
		types[c.Type]++
		if c.Value != c.Default {
			t.Errorf("%s: value %q differs from its default %q", c.Name, c.Value, c.Default)
		}
		switch c.Type {
		case "Port":
			if !strings.Contains(dockerfile, "\nEXPOSE "+c.Target+"\n") {
				t.Errorf("%s: the Dockerfile does not expose port %s", c.Name, c.Target)
			}
			if !strings.Contains(tpl.WebUI, "[PORT:"+c.Target+"]") {
				t.Errorf("WebUI %q does not use port %s", tpl.WebUI, c.Target)
			}
		case "Path":
			if !strings.Contains(dockerfile, "MITHRANDIR_DATABASE_PATH="+c.Target+"/") {
				t.Errorf("%s: the image keeps its database outside %s", c.Name, c.Target)
			}
		case "Variable":
			if !strings.Contains(configuration, "`"+c.Target+"`") {
				t.Errorf("%s: %s is not in the Configuration table of docs/install.md", c.Name, c.Target)
			}
		default:
			t.Errorf("%s: unexpected Type %q", c.Name, c.Type)
		}
	}
	if types["Port"] != 1 || types["Path"] != 1 {
		t.Errorf("want one Port and one Path, got %v", types)
	}
}
