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
