-- Block lists can hold websites. SQLite can't change a CHECK constraint, so
-- the rules table is rebuilt with "website" allowed.
CREATE TABLE block_rules_new (
    id      INTEGER PRIMARY KEY,
    list_id INTEGER NOT NULL REFERENCES block_lists (id) ON DELETE CASCADE,
    kind    TEXT NOT NULL DEFAULT 'exe_name' CHECK (kind IN ('exe_name', 'exe_path', 'glob', 'website')),
    value   TEXT NOT NULL
);
INSERT INTO block_rules_new (id, list_id, kind, value) SELECT id, list_id, kind, value FROM block_rules;
DROP TABLE block_rules;
ALTER TABLE block_rules_new RENAME TO block_rules;
CREATE INDEX block_rules_list ON block_rules (list_id);
