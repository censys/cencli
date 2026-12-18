CREATE TABLE IF NOT EXISTS profiles (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL UNIQUE,
  kind TEXT NOT NULL,
  credential TEXT NOT NULL,
  org_id TEXT,
  org_name TEXT,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS active_profile (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  profile_id INTEGER
);
