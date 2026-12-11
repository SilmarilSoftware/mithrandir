// Command sizes checks what Mithrandir ships against size budgets: the
// binary, and the web app's JavaScript and CSS as a browser downloads them
// (gzipped). A budget is a ceiling a little above the size when it was set,
// so ordinary changes fit and a jump has to raise the budget in the same
// pull request, where a reviewer sees it. `make size-check` runs it; see
// docs/testing.md.
package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
)

// headroom is how far above the measured size -update sets a budget: 5%,
// but at least minHeadroom bytes, so a small file is not held to a few
// hundred bytes.
const (
	headroom    = 1.05
	minHeadroom = 2 << 10
)

// measure returns the size of the binary at binary and the gzipped
// JavaScript and CSS under web, for those given.
func measure(binary, web string) (map[string]int64, error) {
	out := map[string]int64{}
	if binary != "" {
		info, err := os.Stat(binary)
		if err != nil {
			return nil, err
		}
		out["binary"] = info.Size()
	}
	if web != "" {
		js, css, err := webSizes(os.DirFS(web))
		if err != nil {
			return nil, err
		}
		if js == 0 {
			return nil, fmt.Errorf("sizes: no JavaScript under %s; build the web app first", web)
		}
		out["web-js-gzip"], out["web-css-gzip"] = js, css
	}
	return out, nil
}

// webSizes sums the gzipped size of every .js and .css file in fsys.
func webSizes(fsys fs.FS) (js, css int64, err error) {
	err = fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		ext := filepath.Ext(path)
		if ext != ".js" && ext != ".css" {
			return nil
		}
		data, err := fs.ReadFile(fsys, path)
		if err != nil {
			return err
		}
		n, err := gzipped(data)
		if err != nil {
			return err
		}
		if ext == ".js" {
			js += n
		} else {
			css += n
		}
		return nil
	})
	return js, css, err
}

func gzipped(data []byte) (int64, error) {
	var b bytes.Buffer
	w, err := gzip.NewWriterLevel(&b, gzip.BestCompression)
	if err != nil {
		return 0, err
	}
	if _, err := w.Write(data); err != nil {
		return 0, err
	}
	if err := w.Close(); err != nil {
		return 0, err
	}
	return int64(b.Len()), nil
}

// check reports each measured size against its budget, as Markdown, and
// says whether all fit. A size with no budget fails, so a new one is set
// on purpose.
func check(w io.Writer, sizes, budgets map[string]int64) bool {
	ok := true
	_, _ = fmt.Fprintf(w, "### Sizes\n\n| What | Size | Budget | Used |\n| --- | --- | --- | --- |\n")
	for _, name := range slices.Sorted(maps.Keys(sizes)) {
		n, b := sizes[name], budgets[name]
		verdict := fmt.Sprintf("%.0f%%", 100*float64(n)/float64(max(b, 1)))
		switch {
		case b == 0:
			ok, verdict = false, "**no budget**"
		case n > b:
			ok, verdict = false, "**over** ("+verdict+")"
		}
		_, _ = fmt.Fprintf(w, "| %s | %s | %s | %s |\n", name, human(n), human(b), verdict)
	}
	if !ok {
		_, _ = fmt.Fprintf(w, "\nShrink it, or raise the budget in testdata/budgets/sizes.json with `make size-budgets` and say why in the pull request.\n")
	}
	return ok
}

func human(n int64) string {
	switch {
	case n >= 1<<20:
		return strconv.FormatFloat(float64(n)/(1<<20), 'f', 1, 64) + " MiB"
	case n >= 1<<10:
		return strconv.FormatFloat(float64(n)/(1<<10), 'f', 1, 64) + " KiB"
	default:
		return strconv.FormatInt(n, 10) + " B"
	}
}

// update sets each measured size's budget to it plus headroom, keeping
// budgets for what was not measured.
func update(budgets, sizes map[string]int64) map[string]int64 {
	out := maps.Clone(budgets)
	if out == nil {
		out = map[string]int64{}
	}
	for name, n := range sizes {
		out[name] = max(int64(float64(n)*headroom), n+minHeadroom)
	}
	return out
}

func main() { os.Exit(run()) }

func run() int {
	budgetPath := flag.String("budgets", "testdata/budgets/sizes.json", "budget file")
	binary := flag.String("binary", "", "binary to measure")
	web := flag.String("web", "", "built web app to measure")
	markdown := flag.String("markdown", "", "also write the report here, for the pull request's evidence comment")
	write := flag.Bool("update", false, "set the budgets of what was measured to its size plus 5% (at least 2 KiB)")
	flag.Parse()

	sizes, err := measure(*binary, *web)
	if err != nil {
		return fail(err)
	}
	budgets := map[string]int64{}
	if raw, err := os.ReadFile(*budgetPath); err == nil {
		if err := json.Unmarshal(raw, &budgets); err != nil {
			return fail(fmt.Errorf("sizes: %s: %w", *budgetPath, err))
		}
	} else if !os.IsNotExist(err) {
		return fail(err)
	}
	if *write {
		b, err := json.MarshalIndent(update(budgets, sizes), "", "  ")
		if err != nil {
			return fail(err)
		}
		if err := os.WriteFile(*budgetPath, append(b, '\n'), 0o600); err != nil {
			return fail(err)
		}
		return 0
	}
	w := io.Writer(os.Stdout)
	if *markdown != "" {
		f, err := os.Create(*markdown)
		if err != nil {
			return fail(err)
		}
		defer func() { _ = f.Close() }()
		w = io.MultiWriter(w, f)
	}
	if !check(w, sizes, budgets) {
		return 1
	}
	return 0
}

func fail(err error) int {
	fmt.Fprintln(os.Stderr, err)
	return 2
}
