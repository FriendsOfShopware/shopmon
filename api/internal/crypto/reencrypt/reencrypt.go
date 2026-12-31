// Package reencrypt moves stored secrets from the legacy encryption format to
// the current one. It runs as part of `shopmon migrate up` and is safe to run
// any number of times.
package reencrypt

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/friendsofshopware/shopmon/api/internal/crypto"
)

// column is one encrypted text column, identified by its table's key.
type column struct {
	table  string
	key    string
	column string
}

// columns lists every column that holds a value from crypto.Encrypt.
var columns = []column{
	{table: "environment", key: "id", column: "client_secret"},
	{table: "notification_destination", key: "id", column: "dsn"},
}

// Result counts what a run did, per column.
type Result struct {
	Column      string
	Reencrypted int
	Failed      int
}

// Run re-encrypts every legacy value. A value that cannot be decrypted, for
// example because APP_SECRET changed since it was saved, is left as it is and
// counted as failed, so the run never loses data.
func Run(ctx context.Context, pool *pgxpool.Pool, secret string) ([]Result, error) {
	results := make([]Result, 0, len(columns))
	for _, col := range columns {
		result, err := runColumn(ctx, pool, secret, col)
		if err != nil {
			return results, err
		}
		results = append(results, result)
	}
	return results, nil
}

func runColumn(ctx context.Context, pool *pgxpool.Pool, secret string, col column) (Result, error) {
	result := Result{Column: col.table + "." + col.column}
	ident := func(name string) string { return pgx.Identifier{name}.Sanitize() }

	// Legacy values never start with the "v2:" prefix of the current format.
	rows, err := pool.Query(ctx, fmt.Sprintf(
		`SELECT %s::text, %s FROM %s WHERE %s <> '' AND %s NOT LIKE 'v2:%%'`,
		ident(col.key), ident(col.column), ident(col.table), ident(col.column), ident(col.column),
	))
	if err != nil {
		return result, fmt.Errorf("list %s: %w", result.Column, err)
	}
	type legacyRow struct{ id, value string }
	legacy, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (legacyRow, error) {
		var r legacyRow
		err := row.Scan(&r.id, &r.value)
		return r, err
	})
	if err != nil {
		return result, fmt.Errorf("read %s: %w", result.Column, err)
	}

	update := fmt.Sprintf(
		`UPDATE %s SET %s = $1 WHERE %s::text = $2 AND %s = $3`,
		ident(col.table), ident(col.column), ident(col.key), ident(col.column),
	)
	for _, row := range legacy {
		plaintext, err := crypto.Decrypt(row.value, secret)
		if err != nil {
			result.Failed++
			slog.WarnContext(ctx, "cannot decrypt stored secret, leaving it unchanged",
				"column", result.Column, "id", row.id, "error", err)
			continue
		}
		sealed, err := crypto.Encrypt(plaintext, secret)
		if err != nil {
			return result, fmt.Errorf("encrypt %s %s: %w", result.Column, row.id, err)
		}
		// Matching the old value too means a concurrent edit is never overwritten.
		tag, err := pool.Exec(ctx, update, sealed, row.id, row.value)
		if err != nil {
			return result, fmt.Errorf("update %s %s: %w", result.Column, row.id, err)
		}
		result.Reencrypted += int(tag.RowsAffected())
	}
	return result, nil
}
