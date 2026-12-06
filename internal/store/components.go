package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/macklus/arrgo/internal/core"
)

// Component is a configured source, download client, media server or notifier.
// Config holds the type-specific settings as strings (they come from web forms).
type Component struct {
	ID       int64
	Name     string
	Type     string
	Config   map[string]string
	Enabled  bool
	Interval int      // sources: poll interval in seconds; clients: priority
	Events   []string // notifiers: event types
}

// Get returns a config value.
func (c Component) Get(key string) string { return c.Config[key] }

// Int returns a config value as int (def when missing or invalid).
func (c Component) Int(key string, def int) int {
	n, err := strconv.Atoi(c.Config[key])
	if err != nil {
		return def
	}
	return n
}

// Float returns a config value as float64 (def when missing or invalid).
func (c Component) Float(key string, def float64) float64 {
	f, err := strconv.ParseFloat(c.Config[key], 64)
	if err != nil {
		return def
	}
	return f
}

// Bool returns a config value as bool.
func (c Component) Bool(key string) bool {
	b, _ := strconv.ParseBool(c.Config[key])
	return b || c.Config[key] == "on"
}

// Table names of the component kinds.
const (
	TableSources      = "sources"
	TableClients      = "download_clients"
	TableMediaServers = "media_servers"
	TableNotifiers    = "notifiers"
	TableImportLists  = "import_lists"
)

func componentQuery(table string) (sel, extra string, err error) {
	switch table {
	case TableSources:
		return `SELECT id, name, type, config_json, enabled, interval_s, '[]' FROM sources`, "interval_s", nil
	case TableClients:
		return `SELECT id, name, type, config_json, enabled, priority, '[]' FROM download_clients`, "priority", nil
	case TableMediaServers:
		return `SELECT id, name, type, config_json, enabled, 0, '[]' FROM media_servers`, "", nil
	case TableNotifiers:
		return `SELECT id, name, type, config_json, enabled, 0, events_json FROM notifiers`, "", nil
	case TableImportLists:
		return `SELECT id, name, type, config_json, enabled, interval_s, '[]' FROM import_lists`, "interval_s", nil
	}
	return "", "", fmt.Errorf("unknown component table %q", table)
}

func scanComponent(sc interface{ Scan(...any) error }) (Component, error) {
	var c Component
	var cfg, evs string
	err := sc.Scan(&c.ID, &c.Name, &c.Type, &cfg, &c.Enabled, &c.Interval, &evs)
	if err != nil {
		return c, err
	}
	_ = json.Unmarshal([]byte(cfg), &c.Config)
	_ = json.Unmarshal([]byte(evs), &c.Events)
	if c.Config == nil {
		c.Config = map[string]string{}
	}
	return c, nil
}

// Components lists the rows of a component table by name.
func (a App) Components(ctx context.Context, table string) ([]Component, error) {
	sel, _, err := componentQuery(table)
	if err != nil {
		return nil, err
	}
	rows, err := a.R.QueryContext(ctx, sel+` ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Component
	for rows.Next() {
		c, err := scanComponent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Component returns one component.
func (a App) Component(ctx context.Context, table string, id int64) (Component, error) {
	sel, _, err := componentQuery(table)
	if err != nil {
		return Component{}, err
	}
	c, err := scanComponent(a.R.QueryRowContext(ctx, sel+` WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return c, core.ErrNotFound
	}
	return c, err
}

// SaveComponent inserts (ID 0) or updates a component.
func (a App) SaveComponent(ctx context.Context, table string, c Component) (int64, error) {
	_, extra, err := componentQuery(table)
	if err != nil {
		return 0, err
	}
	if c.Name == "" || c.Type == "" {
		return 0, errors.New("name and type are required")
	}
	cfg, _ := json.Marshal(c.Config)
	if c.Config == nil {
		cfg = []byte("{}")
	}
	evs, _ := json.Marshal(c.Events)
	if c.Events == nil {
		evs = []byte("[]")
	}
	cols := []string{"name", "type", "config_json", "enabled"}
	args := []any{c.Name, c.Type, string(cfg), c.Enabled}
	if extra != "" {
		cols = append(cols, extra)
		args = append(args, c.Interval)
	}
	if table == TableNotifiers {
		cols = append(cols, "events_json")
		args = append(args, string(evs))
	}
	if c.ID == 0 {
		q := `INSERT INTO ` + table + `(` + join(cols, ", ") + `) VALUES (` + placeholders(len(cols)) + `)`
		res, err := a.W.ExecContext(ctx, q, args...)
		if err != nil {
			return 0, fmt.Errorf("create %s %s: %w", table, c.Name, err)
		}
		return res.LastInsertId()
	}
	set := ""
	for i, col := range cols {
		if i > 0 {
			set += ", "
		}
		set += col + " = ?"
	}
	if _, err := a.W.ExecContext(ctx, `UPDATE `+table+` SET `+set+` WHERE id = ?`, append(args, c.ID)...); err != nil {
		return 0, fmt.Errorf("update %s %s: %w", table, c.Name, err)
	}
	return c.ID, nil
}

// DeleteComponent removes a component.
func (a App) DeleteComponent(ctx context.Context, table string, id int64) error {
	if _, _, err := componentQuery(table); err != nil {
		return err
	}
	_, err := a.W.ExecContext(ctx, `DELETE FROM `+table+` WHERE id = ?`, id)
	return err
}

func join(s []string, sep string) string {
	out := ""
	for i, v := range s {
		if i > 0 {
			out += sep
		}
		out += v
	}
	return out
}

func placeholders(n int) string {
	out := ""
	for i := 0; i < n; i++ {
		if i > 0 {
			out += ", "
		}
		out += "?"
	}
	return out
}
