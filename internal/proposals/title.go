package proposals

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// redundant are the words a title need not end with: Plex already lists a
// collection under Collections and a playlist under Playlists.
var redundant = []string{"collection", "playlist"}

// bare are the words that are not a title on their own, so "My Collection"
// keeps its last word.
var bare = map[string]bool{
	"a": true, "an": true, "the": true, "my": true, "our": true, "your": true, "their": true, "his": true, "her": true, "this": true,
}

// CleanTitle drops a last word that only says what Plex already shows:
// "Evangelion Collection" becomes "Evangelion" and "Road Trip Playlist"
// becomes "Road Trip". It is for the titles a model gives. A title a person
// types is theirs and is never cleaned.
//
// The word stays when it is part of a real name: when one of names, the
// names the library's own data gives the items (a studio or a Plex label,
// such as "The Criterion Collection"), has it, or when only an article or a
// possessive would be left ("My Collection").
func CleanTitle(title string, names ...string) string {
	title = strings.TrimSpace(title)
	var named []string
	for _, n := range names {
		named = append(named, words(n)...)
	}
	for {
		start := 0
		if i := strings.LastIndexFunc(title, notWord); i >= 0 {
			_, size := utf8.DecodeRuneInString(title[i:])
			start = i + size
		}
		last := strings.ToLower(title[start:])
		if !slices.Contains(redundant, last) || slices.Contains(named, last) {
			return title
		}
		rest := strings.TrimRightFunc(title[:start], func(r rune) bool {
			return unicode.IsSpace(r) || strings.ContainsRune("-–—:,|·", r)
		})
		if w := words(rest); len(w) == 0 || (len(w) == 1 && bare[w[0]]) {
			return title
		}
		title = rest
	}
}

// words lowercases s and splits it on anything but letters and digits.
func words(s string) []string { return strings.FieldsFunc(strings.ToLower(s), notWord) }

func notWord(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }
