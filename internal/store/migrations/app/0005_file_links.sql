-- Iteration 6: a multi-episode file (S01E01E02) belongs to several episodes. library_files keeps
-- the first one; file_links holds the others.
CREATE TABLE file_links (
  file_id   INTEGER NOT NULL REFERENCES library_files(id) ON DELETE CASCADE,
  entity_id INTEGER NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
  PRIMARY KEY (file_id, entity_id)
);
CREATE INDEX file_links_entity ON file_links(entity_id);
