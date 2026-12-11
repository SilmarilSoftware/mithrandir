package main

import (
	"strings"
	"testing"
	"testing/fstest"
)

func TestWebSizesGzipsScriptsAndStyles(t *testing.T) {
	t.Parallel()
	js, css, err := webSizes(fstest.MapFS{
		"_app/a.js":     {Data: []byte(strings.Repeat("let a = 1;\n", 500))},
		"_app/b.css":    {Data: []byte(strings.Repeat("a{color:red}\n", 500))},
		"_app/logo.svg": {Data: []byte(strings.Repeat("x", 5000))},
	})
	if err != nil {
		t.Fatal(err)
	}
	if js <= 0 || js >= 5500 || css <= 0 || css >= 6500 {
		t.Errorf("js, css = %d, %d; want each gzipped well below its raw size, and the SVG left out", js, css)
	}
}

func TestCheckFailsOverBudgetOrWithoutOne(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		sizes   map[string]int64
		ok      bool
		mention string
	}{
		{"within", map[string]int64{"binary": 100}, true, "| binary | 100 B | 120 B | 83% |"},
		{"over", map[string]int64{"binary": 121}, false, "**over**"},
		{"no budget", map[string]int64{"image": 1}, false, "**no budget**"},
	} {
		var b strings.Builder
		if ok := check(&b, c.sizes, map[string]int64{"binary": 120}); ok != c.ok || !strings.Contains(b.String(), c.mention) {
			t.Errorf("%s: check = %v\n%s\nwant %v mentioning %q", c.name, ok, b.String(), c.ok, c.mention)
		}
	}
}

func TestUpdateAddsHeadroomAndKeepsTheRest(t *testing.T) {
	t.Parallel()
	got := update(map[string]int64{"image": 9}, map[string]int64{"binary": 1 << 20, "web-css-gzip": 1000})
	if got["binary"] != 1101004 || got["web-css-gzip"] != 3048 || got["image"] != 9 {
		t.Errorf("update = %v, want binary +5%%, CSS +2 KiB and image kept at 9", got)
	}
}
