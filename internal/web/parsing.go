package web

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/media/parse"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/web/views"
)

// parsingPage lists the name parser rules, tests a name and holds the add/edit form.
func (s *Server) parsingPage(c *echo.Context) error {
	ctx := c.Request().Context()
	d := views.ParsingData{Edit: store.ParseRule{Kind: parse.RuleTV, Priority: 100, Enabled: true}}
	if id := queryInt(c, "edit", 0); id > 0 {
		r, err := s.App.ParseRule(ctx, id)
		if err != nil {
			return err
		}
		d.Edit = r
	}
	return s.renderParsing(c, http.StatusOK, d)
}

func (s *Server) renderParsing(c *echo.Context, status int, d views.ParsingData) error {
	rules, err := s.App.ParseRules(c.Request().Context())
	if err != nil {
		return err
	}
	d.Rules = rules
	if t := strings.TrimSpace(c.QueryParam("test")); t != "" {
		e := parse.Explain(t)
		d.Test, d.Explain = t, &e
	}
	return render(c, status, views.Parsing(s.settingsPage(c, "Parsing"), d))
}

// parsingSave creates or edits a rule after checking it parses its example.
func (s *Server) parsingSave(c *echo.Context) error {
	ctx := c.Request().Context()
	prio, _ := strconv.Atoi(strings.TrimSpace(c.FormValue("priority")))
	r := store.ParseRule{ID: paramInt(c, "id"), Kind: c.FormValue("kind"), Name: strings.TrimSpace(c.FormValue("name")),
		Pattern: strings.TrimSpace(c.FormValue("pattern")), Priority: prio, Example: strings.TrimSpace(c.FormValue("example")),
		Enabled: c.FormValue("enabled") != "", Engine: c.FormValue("engine")}
	switch r.Engine {
	case parse.EngineSonarr:
		r.Kind = parse.RuleTV
	case parse.EngineRadarr:
		r.Kind = parse.RuleMovie
	default:
		r.Engine = parse.EngineArrgo
	}
	if r.ID > 0 {
		old, err := s.App.ParseRule(ctx, r.ID)
		if err != nil {
			return err
		}
		if old.Builtin {
			return echo.NewHTTPError(http.StatusBadRequest, "builtin rules can only be enabled or disabled")
		}
	}
	err := parse.CheckRule(parse.Rule{Kind: r.Kind, Name: r.Name, Pattern: r.Pattern, Priority: r.Priority, Example: r.Example, Enabled: true, Engine: r.Engine})
	if err == nil && r.Name == "" {
		err = errName
	}
	if err == nil {
		_, err = s.App.SaveParseRule(ctx, r)
	}
	if err != nil {
		return s.renderParsing(c, http.StatusUnprocessableEntity, views.ParsingData{Edit: r, Error: err.Error()})
	}
	if err := s.parseRulesChanged(c); err != nil {
		return err
	}
	return s.redirect(c, "/settings/parsing", "Rule "+r.Name+" saved; indexed items are parsed again.")
}

func (s *Server) parsingToggle(c *echo.Context) error {
	ctx := c.Request().Context()
	r, err := s.App.ParseRule(ctx, paramInt(c, "id"))
	if err != nil {
		return err
	}
	if err := s.App.SetParseRuleEnabled(ctx, r.ID, !r.Enabled); err != nil {
		return err
	}
	if err := s.parseRulesChanged(c); err != nil {
		return err
	}
	return s.redirect(c, "/settings/parsing", "Rule "+r.Name+" updated.")
}

func (s *Server) parsingDelete(c *echo.Context) error {
	if err := s.App.DeleteParseRule(c.Request().Context(), paramInt(c, "id")); err != nil {
		return err
	}
	if err := s.parseRulesChanged(c); err != nil {
		return err
	}
	return s.redirect(c, "/settings/parsing", "Rule deleted.")
}

func (s *Server) parseRulesChanged(c *echo.Context) error {
	if s.B == nil || s.B.ParseRulesChanged == nil {
		return nil
	}
	return s.B.ParseRulesChanged(c.Request().Context())
}

type webError string

func (e webError) Error() string { return string(e) }

const errName = webError("a rule needs a name")
