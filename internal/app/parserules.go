package app

import (
	"context"
	"strconv"

	"github.com/macklus/arrgo/internal/media/parse"
	"github.com/macklus/arrgo/internal/store"
)

const (
	settingParseHash = "parse.rules_hash"
	settingParseGen  = "parse.rules_generation"
)

// LoadParseRules syncs the builtin parse rules into the database, compiles the enabled
// ones and activates them. When the rules changed since the last load the parse
// generation is bumped, so indexed items are parsed again.
func (a *App) LoadParseRules(ctx context.Context) error {
	var builtin []store.ParseRule
	for _, r := range parse.Builtin() {
		builtin = append(builtin, toStoreRule(r))
	}
	if err := a.Repo.SyncBuiltinParseRules(ctx, builtin); err != nil {
		return err
	}
	rows, err := a.Repo.ParseRules(ctx)
	if err != nil {
		return err
	}
	rules := make([]parse.Rule, len(rows))
	for i, r := range rows {
		rules[i] = parse.Rule{ID: r.ID, Kind: r.Kind, Name: r.Name, Pattern: r.Pattern, Priority: r.Priority,
			Enabled: r.Enabled, Builtin: r.Builtin, Example: r.Example, Engine: r.Engine}
	}
	rs, errs := parse.Compile(rules)
	for _, e := range errs {
		a.Log.Warn("parse rule skipped", "err", e)
	}
	gen, _ := strconv.ParseInt(a.Repo.Setting(ctx, settingParseGen, "0"), 10, 64)
	if a.Repo.Setting(ctx, settingParseHash, "") != rs.Hash() {
		gen++
		if err := a.Repo.SetSetting(ctx, settingParseGen, strconv.FormatInt(gen, 10)); err != nil {
			return err
		}
		if err := a.Repo.SetSetting(ctx, settingParseHash, rs.Hash()); err != nil {
			return err
		}
	}
	parse.Use(rs, gen)
	return nil
}

// parseRulesChanged reloads the rules after an edit and re-parses the index.
func (a *App) parseRulesChanged(ctx context.Context) error {
	if err := a.LoadParseRules(ctx); err != nil {
		return err
	}
	if a.Indexer != nil {
		a.Indexer.Reparse()
	}
	return nil
}

func toStoreRule(r parse.Rule) store.ParseRule {
	return store.ParseRule{ID: r.ID, Kind: r.Kind, Name: r.Name, Pattern: r.Pattern, Priority: r.Priority,
		Enabled: r.Enabled, Builtin: r.Builtin, Example: r.Example, Engine: r.Engine}
}
