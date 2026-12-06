# Sources

**(planned)** — Torznab/Newznab and RSS arrive in iteration 2, Cloudflare handling in iteration 4.

Every source is polled on its own interval; new items are parsed and stored in the local index
(`index.db`), and searches run against that index.

## Cloudflare and trawl

When an indexer answers with a Cloudflare or DDoS-Guard challenge, arrgo asks a
FlareSolverr-compatible solver (trawl by default, `solver.url`) to solve it.
