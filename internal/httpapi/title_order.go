package httpapi

import (
	"cmp"
	"strings"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// leadingArticles are the words Plex leaves out when it sorts an English
// title: "The Matrix" sorts under M.
var leadingArticles = []string{"the ", "an ", "a "}

// titleSortKey is the key a list of collections and playlists sorts by, as
// Plex sorts titles: case folded, accents stripped and a leading article
// dropped. "The Hunger Games" and "the hunger games" share "hunger games".
func titleSortKey(title string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(cases.Fold().String(strings.TrimSpace(title))) {
		if !unicode.Is(unicode.Mn, r) {
			b.WriteRune(r)
		}
	}
	key := b.String()
	for _, a := range leadingArticles {
		if rest, ok := strings.CutPrefix(key, a); ok && strings.TrimSpace(rest) != "" {
			return strings.TrimSpace(rest)
		}
	}
	return key
}

// compareTitles orders titles alphabetically by titleSortKey, then by the
// whole folded title, so "The Thing" and "Thing" keep one order.
func compareTitles(a, b string) int {
	return cmp.Or(
		strings.Compare(titleSortKey(a), titleSortKey(b)),
		strings.Compare(cases.Fold().String(a), cases.Fold().String(b)),
	)
}
