package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/macklus/arrgo/internal/core"
)

// ParseRule is one regular expression of the name parser (see parse.Rule).
type ParseRule struct {
	ID       int64
	Kind     string
	Name     string
	Pattern  string
	Priority int
	Enabled  bool
	Builtin  bool
	Example  string
	Engine   string // "" arrgo's parser (RE2) | sonarr | radarr (.NET dialect, upstream semantics)
}

const parseRuleCols = `id, kind, name, pattern, priority, enabled, builtin, example, engine`

// ParseRules lists every rule by kind and priority.
func (a App) ParseRules(ctx context.Context) ([]ParseRule, error) {
	rows, err := a.R.QueryContext(ctx, `SELECT `+parseRuleCols+` FROM parse_rules ORDER BY kind, priority, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ParseRule
	for rows.Next() {
		var r ParseRule
		if err := rows.Scan(&r.ID, &r.Kind, &r.Name, &r.Pattern, &r.Priority, &r.Enabled, &r.Builtin, &r.Example, &r.Engine); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ParseRule returns one rule.
func (a App) ParseRule(ctx context.Context, id int64) (ParseRule, error) {
	var r ParseRule
	err := a.R.QueryRowContext(ctx, `SELECT `+parseRuleCols+` FROM parse_rules WHERE id = ?`, id).
		Scan(&r.ID, &r.Kind, &r.Name, &r.Pattern, &r.Priority, &r.Enabled, &r.Builtin, &r.Example, &r.Engine)
	if errors.Is(err, sql.ErrNoRows) {
		return r, core.ErrNotFound
	}
	return r, err
}

// SyncBuiltinParseRules inserts or refreshes the rules shipped with the code (keeping
// whether the admin disabled them) and drops builtin rules the code no longer has.
func (a App) SyncBuiltinParseRules(ctx context.Context, rules []ParseRule) error {
	tx, err := a.W.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	names := make([]any, 0, len(rules))
	for _, r := range rules {
		names = append(names, r.Name)
		if _, err := tx.ExecContext(ctx, `INSERT INTO parse_rules(kind, name, pattern, priority, builtin, example, engine) VALUES (?, ?, ?, ?, 1, ?, ?)
			ON CONFLICT(name) DO UPDATE SET kind = excluded.kind, pattern = excluded.pattern, priority = excluded.priority, example = excluded.example,
				engine = excluded.engine
			WHERE parse_rules.builtin = 1 AND (parse_rules.pattern != excluded.pattern OR parse_rules.priority != excluded.priority OR parse_rules.example != excluded.example
				OR parse_rules.kind != excluded.kind OR parse_rules.engine != excluded.engine)`,
			r.Kind, r.Name, r.Pattern, r.Priority, r.Example, r.Engine); err != nil {
			return err
		}
	}
	q := `DELETE FROM parse_rules WHERE builtin = 1`
	if len(names) > 0 {
		q += ` AND name NOT IN (?` + strings.Repeat(`, ?`, len(names)-1) + `)`
	}
	if _, err := tx.ExecContext(ctx, q, names...); err != nil {
		return err
	}
	return tx.Commit()
}

// SaveParseRule creates (ID 0) or updates a rule. Builtin rules only change their
// enabled flag.
func (a App) SaveParseRule(ctx context.Context, r ParseRule) (int64, error) {
	if r.ID == 0 {
		res, err := a.W.ExecContext(ctx, `INSERT INTO parse_rules(kind, name, pattern, priority, enabled, example, engine) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			r.Kind, r.Name, r.Pattern, r.Priority, r.Enabled, r.Example, r.Engine)
		if err != nil {
			return 0, err
		}
		return res.LastInsertId()
	}
	_, err := a.W.ExecContext(ctx, `UPDATE parse_rules SET
		kind = CASE builtin WHEN 1 THEN kind ELSE ? END, name = CASE builtin WHEN 1 THEN name ELSE ? END,
		pattern = CASE builtin WHEN 1 THEN pattern ELSE ? END, priority = CASE builtin WHEN 1 THEN priority ELSE ? END,
		example = CASE builtin WHEN 1 THEN example ELSE ? END, engine = CASE builtin WHEN 1 THEN engine ELSE ? END,
		enabled = ?, updated_at = unixepoch() WHERE id = ?`,
		r.Kind, r.Name, r.Pattern, r.Priority, r.Example, r.Engine, r.Enabled, r.ID)
	return r.ID, err
}

// SetParseRuleEnabled turns a rule on or off.
func (a App) SetParseRuleEnabled(ctx context.Context, id int64, on bool) error {
	_, err := a.W.ExecContext(ctx, `UPDATE parse_rules SET enabled = ?, updated_at = unixepoch() WHERE id = ?`, on, id)
	return err
}

// DeleteParseRule removes a rule added by an admin (builtin rules can only be disabled).
func (a App) DeleteParseRule(ctx context.Context, id int64) error {
	_, err := a.W.ExecContext(ctx, `DELETE FROM parse_rules WHERE id = ? AND builtin = 0`, id)
	return err
}
