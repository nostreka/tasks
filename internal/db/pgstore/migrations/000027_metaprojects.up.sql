CREATE TABLE metaprojects (
  id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  uid        TEXT NOT NULL UNIQUE CHECK (length(uid) = 26),
  name       TEXT NOT NULL UNIQUE,
  body       TEXT NOT NULL DEFAULT '',
  metadata   TEXT NOT NULL DEFAULT '{}'
               CHECK (jsonb_typeof((metadata)::jsonb) = 'object'),
  author     TEXT NOT NULL CHECK (length(trim(author)) > 0),
  revision   BIGINT NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL DEFAULT to_char(now() AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"'),
  updated_at TEXT NOT NULL DEFAULT to_char(now() AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"'),
  CHECK (length(trim(name)) > 0),
  CHECK (name NOT LIKE '%#%')
);

CREATE TABLE metaproject_members (
  metaproject_id BIGINT NOT NULL REFERENCES metaprojects(id) ON DELETE CASCADE,
  issue_uid      TEXT NOT NULL CHECK (length(issue_uid) = 26),
  author         TEXT NOT NULL CHECK (length(trim(author)) > 0),
  created_at     TEXT NOT NULL DEFAULT to_char(now() AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.MS"Z"'),
  PRIMARY KEY (metaproject_id, issue_uid)
);
CREATE INDEX idx_metaproject_members_issue_uid
  ON metaproject_members(issue_uid);
