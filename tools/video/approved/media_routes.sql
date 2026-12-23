-- Private extension of the existing illustration catalog, scoped by frozen rule digest.
CREATE TABLE IF NOT EXISTS media_profiles(
 rule_sha TEXT PRIMARY KEY, reference_sha TEXT NOT NULL,
 media_floor REAL NOT NULL CHECK(media_floor BETWEEN 0 AND 1),
 visual_floor REAL NOT NULL CHECK(visual_floor BETWEEN 0 AND 1),
 quarter_floor REAL NOT NULL CHECK(quarter_floor BETWEEN 0 AND 1)
);
CREATE TABLE IF NOT EXISTS media_routes(
 rule_sha TEXT REFERENCES media_profiles(rule_sha), source_sha TEXT NOT NULL,
 cue TEXT NOT NULL, until_cue TEXT NOT NULL, file TEXT REFERENCES illustrations(file),
 title TEXT NOT NULL, reason TEXT NOT NULL, PRIMARY KEY(rule_sha,source_sha,cue),
 UNIQUE(rule_sha,source_sha,file)
);
CREATE TABLE IF NOT EXISTS media_observations(
 reference_sha TEXT NOT NULL, start_ms INTEGER, end_ms INTEGER, kind TEXT,
 PRIMARY KEY(reference_sha,start_ms)
);
