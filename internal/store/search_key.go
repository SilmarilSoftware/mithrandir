package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// searchKey folds a title or a search for comparison: Unicode case folding,
// accents stripped, anything but letters and digits turned to a space, and
// runs of spaces collapsed. "Pokémon: The First Movie" and "POKEMON the
// first movie" share the key "pokemon the first movie".
func searchKey(s string) string {
	folded := norm.NFD.String(cases.Fold().String(s))
	var b strings.Builder
	space := false
	for _, r := range folded {
		switch {
		case unicode.Is(unicode.Mn, r):
			// A combining accent left by the decomposition.
		case unicode.IsLetter(r) || unicode.IsNumber(r):
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(r)
		default:
			space = true
		}
	}
	return norm.NFC.String(b.String())
}

// fillSearchTitles sets search_title on every library item that has none:
// the rows that predate the column. It runs after each Migrate, across all
// users, and touches nothing but that column.
func (s *Store) fillSearchTitles(ctx context.Context) error {
	return s.inTx(ctx, func(_ *sql.Tx, q *db.Queries) error {
		rows, err := q.ListItemsWithoutSearchTitle(ctx)
		if err != nil {
			return fmt.Errorf("list items without a search title: %w", err)
		}
		for _, r := range rows {
			if err := q.SetItemSearchTitle(ctx, db.SetItemSearchTitleParams{ID: r.ID, SearchTitle: searchKey(r.Title)}); err != nil {
				return fmt.Errorf("set item search title: %w", err)
			}
		}
		return nil
	})
}

// genreSep separates the genres in library_items.genre_keys (migration
// 0049).
const genreSep = "\x1f"

// genreKey is how a genre is matched in genre_keys: in ASCII lower case, as
// SQLite's lower() folds it, between separators. An empty genre has no key.
func genreKey(genre string) string {
	if genre == "" {
		return ""
	}
	return genreSep + asciiLower(genre) + genreSep
}

// genreKeys is what genre_keys holds for an item's genres: each one's key,
// sharing separators, or "" with none.
func genreKeys(genres []string) string {
	var b strings.Builder
	for _, g := range genres {
		if g == "" {
			continue
		}
		if b.Len() == 0 {
			b.WriteString(genreSep)
		}
		b.WriteString(asciiLower(g))
		b.WriteString(genreSep)
	}
	return b.String()
}

func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}
