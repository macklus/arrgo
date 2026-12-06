-- Iteration 7: user requests with approval.
ALTER TABLE users ADD COLUMN auto_approve INTEGER NOT NULL DEFAULT 0;
ALTER TABLE media_requests ADD COLUMN title TEXT NOT NULL DEFAULT '';
ALTER TABLE media_requests ADD COLUMN year INTEGER NOT NULL DEFAULT 0;
ALTER TABLE media_requests ADD COLUMN extra_json TEXT NOT NULL DEFAULT '{}';  -- artist, author, poster...
ALTER TABLE media_requests ADD COLUMN decided_by INTEGER REFERENCES users(id);
ALTER TABLE media_requests ADD COLUMN decided_at INTEGER;
ALTER TABLE media_requests ADD COLUMN note TEXT NOT NULL DEFAULT '';
CREATE INDEX media_requests_status ON media_requests(status, created_at);
