package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// keyCheckTable holds the deployment key's check value, which is sealed but
// is not data: HasSealedValues leaves it out.
const keyCheckTable = "deployment_key_check"

// DeploymentKeyCheck returns the sealed check value, or ErrNotFound before
// the first save.
func (s *Store) DeploymentKeyCheck(ctx context.Context) ([]byte, error) {
	v, err := s.q.GetDeploymentKeyCheck(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get deployment key check: %w", err)
	}
	return v, nil
}

// SaveDeploymentKeyCheck creates or replaces the sealed check value.
func (s *Store) SaveDeploymentKeyCheck(ctx context.Context, sealed []byte) error {
	if err := s.q.SaveDeploymentKeyCheck(ctx, db.SaveDeploymentKeyCheckParams{
		CheckSealed: sealed, Now: s.now().UnixMilli(),
	}); err != nil {
		return fmt.Errorf("save deployment key check: %w", err)
	}
	return nil
}

// HasSealedValues reports whether any `*_sealed` column in the database holds
// a value, apart from the deployment key's check value. It reads the schema
// rather than a fixed list, so it covers columns added later and databases
// that are not fully migrated.
func (s *Store) HasSealedValues(ctx context.Context) (bool, error) {
	cols, err := s.sealedColumns(ctx)
	if err != nil {
		return false, fmt.Errorf("list sealed columns: %w", err)
	}
	for _, c := range cols {
		var has bool
		q := "SELECT EXISTS (SELECT 1 FROM " + quoteIdent(c[0]) + " WHERE " + quoteIdent(c[1]) + " IS NOT NULL)"
		if err := s.db.QueryRowContext(ctx, q).Scan(&has); err != nil {
			return false, fmt.Errorf("look for sealed values in %s.%s: %w", c[0], c[1], err)
		}
		if has {
			return true, nil
		}
	}
	return false, nil
}

// sealedColumns lists every table and `*_sealed` column in the schema,
// apart from the check value's.
func (s *Store) sealedColumns(ctx context.Context) ([][2]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT m.name, c.name
		FROM sqlite_schema AS m, pragma_table_info(m.name) AS c
		WHERE m.type = 'table' AND m.name <> ? AND c.name LIKE '%\_sealed' ESCAPE '\'`, keyCheckTable)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var cols [][2]string
	for rows.Next() {
		var c [2]string
		if err := rows.Scan(&c[0], &c[1]); err != nil {
			return nil, err
		}
		cols = append(cols, c)
	}
	return cols, rows.Err()
}

// quoteIdent quotes a name read from the schema for use as an identifier.
func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}
