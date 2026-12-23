-- Studio and StepHarbor share a dedicated file so the initial domain write
-- and queue admission have the same SQL commit. The template registry and
-- private artifact store are separate, per-workspace resources.
CREATE TABLE IF NOT EXISTS studio_schema (version INTEGER PRIMARY KEY CHECK(version=1));
INSERT OR IGNORE INTO studio_schema VALUES(1);
CREATE TABLE IF NOT EXISTS studio_media (
  owner TEXT NOT NULL, sha TEXT NOT NULL, bytes INTEGER NOT NULL CHECK(bytes>0),
  width INTEGER NOT NULL, height INTEGER NOT NULL, duration_ms INTEGER NOT NULL,
  PRIMARY KEY(owner,sha)
);
CREATE TABLE IF NOT EXISTS studio_projects (
  id TEXT PRIMARY KEY, owner TEXT NOT NULL, title TEXT NOT NULL,
  kind TEXT NOT NULL CHECK(kind IN ('learn','render')), source_sha TEXT NOT NULL,
  selection TEXT NOT NULL, request_key TEXT NOT NULL, created INTEGER NOT NULL,
  UNIQUE(owner,request_key), FOREIGN KEY(owner,source_sha) REFERENCES studio_media(owner,sha)
);
CREATE INDEX IF NOT EXISTS studio_owner_idx ON studio_projects(owner,created DESC);
-- Only a successful learning receipt can create a version; no mutable 'latest'.
CREATE TABLE IF NOT EXISTS studio_versions (
  owner TEXT NOT NULL, selection TEXT NOT NULL, project_id TEXT NOT NULL UNIQUE REFERENCES studio_projects(id),
  rule_sha TEXT NOT NULL CHECK(length(rule_sha)=64), skill_sha TEXT NOT NULL CHECK(length(skill_sha)=64),
  PRIMARY KEY(owner,selection)
);
CREATE TRIGGER IF NOT EXISTS studio_immutable_version BEFORE UPDATE ON studio_versions
BEGIN SELECT RAISE(ABORT,'immutable template version'); END;
CREATE TABLE IF NOT EXISTS studio_jobs (
  project_id TEXT PRIMARY KEY REFERENCES studio_projects(id),
  status TEXT NOT NULL CHECK(status IN ('queued','running','blocked','failed','ready','completed')),
  stage TEXT NOT NULL, reason TEXT NOT NULL DEFAULT '', updated INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS studio_events (
  id INTEGER PRIMARY KEY, project_id TEXT NOT NULL REFERENCES studio_projects(id),
  status TEXT NOT NULL, stage TEXT NOT NULL, reason TEXT NOT NULL, created INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS studio_events_idx ON studio_events(project_id,id);
CREATE TABLE IF NOT EXISTS studio_deliveries (
  project_id TEXT PRIMARY KEY REFERENCES studio_projects(id), sha TEXT NOT NULL CHECK(length(sha)=64),
  bytes INTEGER NOT NULL CHECK(bytes>0), accepted INTEGER NOT NULL
);
CREATE TRIGGER IF NOT EXISTS studio_created AFTER INSERT ON studio_jobs
BEGIN INSERT INTO studio_events(project_id,status,stage,reason,created) VALUES(NEW.project_id,NEW.status,NEW.stage,NEW.reason,NEW.updated); END;
CREATE TRIGGER IF NOT EXISTS studio_changed AFTER UPDATE ON studio_jobs
WHEN OLD.stage<>NEW.stage OR OLD.status<>NEW.status
BEGIN INSERT INTO studio_events(project_id,status,stage,reason,created) VALUES(NEW.project_id,NEW.status,NEW.stage,NEW.reason,NEW.updated); END;

-- Additive extension for existing v1 databases. An older version can have no
-- summary; never fill it with generated text or an unrelated style's defaults.
CREATE TABLE IF NOT EXISTS studio_template_summaries (
  owner TEXT NOT NULL, selection TEXT NOT NULL,
  rule_sha TEXT NOT NULL CHECK(length(rule_sha)=64),
  skill_sha TEXT NOT NULL CHECK(length(skill_sha)=64),
  payload TEXT NOT NULL CHECK(length(payload) BETWEEN 2 AND 2048 AND json_valid(payload)),
  PRIMARY KEY(owner,selection), FOREIGN KEY(owner,selection) REFERENCES studio_versions(owner,selection)
);
CREATE TRIGGER IF NOT EXISTS studio_immutable_template_summary BEFORE UPDATE ON studio_template_summaries
BEGIN SELECT RAISE(ABORT,'immutable template summary'); END;
CREATE TRIGGER IF NOT EXISTS studio_matching_template_summary BEFORE INSERT ON studio_template_summaries
WHEN NOT EXISTS (
  SELECT 1 FROM studio_versions v WHERE v.owner=NEW.owner AND v.selection=NEW.selection
  AND v.rule_sha=NEW.rule_sha AND v.skill_sha=NEW.skill_sha
)
BEGIN SELECT RAISE(ABORT,'template summary digest mismatch'); END;

-- A completed record without exact-render continuous A/V approval is not downloadable.
CREATE TABLE IF NOT EXISTS studio_playback_approvals (
 project_id TEXT PRIMARY KEY REFERENCES studio_deliveries(project_id),
 receipt_sha TEXT NOT NULL CHECK(length(receipt_sha)=64),
 receipt_bytes INTEGER NOT NULL CHECK(receipt_bytes>0)
);

CREATE TABLE IF NOT EXISTS studio_reviews(
 project_id TEXT PRIMARY KEY REFERENCES studio_projects(id),
 digest TEXT NOT NULL, duration INTEGER NOT NULL,
 verdict TEXT NOT NULL DEFAULT 'pending' CHECK(verdict IN ('pending','accepted','returned')),
 revision TEXT UNIQUE, decided INTEGER
);
CREATE TABLE IF NOT EXISTS studio_notes(
 id INTEGER PRIMARY KEY, project_id TEXT NOT NULL REFERENCES studio_reviews(project_id),
 ms INTEGER NOT NULL,end_ms INTEGER NOT NULL, category TEXT NOT NULL, note TEXT NOT NULL,
 UNIQUE(project_id,ms,end_ms,category,note)
);
CREATE VIEW IF NOT EXISTS studio_skill_cases AS
 SELECT p.owner,p.selection,r.project_id,r.digest,n.ms,n.end_ms,n.category,n.note,r.verdict,r.revision,
 child.verdict AS revision_verdict FROM studio_notes n JOIN studio_reviews r USING(project_id)
 JOIN studio_projects p ON p.id=r.project_id LEFT JOIN studio_reviews child ON child.project_id=r.revision;

CREATE TABLE IF NOT EXISTS studio_speech_scans(
 project_id TEXT PRIMARY KEY REFERENCES studio_reviews(project_id),
 digest TEXT NOT NULL, scanned INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS studio_speech_points(
 project_id TEXT NOT NULL REFERENCES studio_speech_scans(project_id),
 ms INTEGER NOT NULL, reason TEXT NOT NULL, cleared INTEGER,
 PRIMARY KEY(project_id,ms)
);
