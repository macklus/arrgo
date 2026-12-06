# Decisions

One entry per decision: date, context, decision, rejected alternative.

## 2026-12-06 — Web framework: Echo v5
Context: a web app with sessions, CSRF and standard middleware is needed.
Decision: Echo v5 + scs (sessions in app.db) + templ/HTMX.
Rejected: Gin (sessions/CSRF as separate packages), Fiber (fasthttp, not net/http), Chi (router only), Beego (heavy).

## 2026-12-06 — Cloudflare: trawl as a sidecar
Decision: trawl (FlareSolverr-compatible API). Plan B: Byparr, same API.

## 2026-12-06 — Images: references only
Decision: the DB stores only the provider URL/path; the UI loads from the provider CDN.

## 2026-12-06 — No design in this phase
Decision: semantic HTML without CSS; design will be done separately.

## 2026-12-06 — English everywhere
Decision: every text in the project (code, UI, logs, docs, commits) is in English.
