-- The scratch space of dump imports moved to its own file (<db>.scratch), deleted after
-- each import, so imports no longer leave free pages in the catalog.
DROP TABLE IF EXISTS scratch;
