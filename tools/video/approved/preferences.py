"""Resolve one operator-selected account into a new project before pinning."""

import argparse, json, sqlite3, hashlib
from pathlib import Path

SCHEMA = """CREATE TABLE IF NOT EXISTS video_preferences(
 user_id TEXT PRIMARY KEY NOT NULL CHECK(length(trim(user_id))>0),
 theme TEXT NOT NULL DEFAULT 'original' CHECK(theme IN ('original','red')),
 music TEXT NOT NULL DEFAULT 'off' CHECK(music IN ('off','pulse')),
 contrast_pause_ms INTEGER NOT NULL DEFAULT 0 CHECK(contrast_pause_ms=0 OR contrast_pause_ms BETWEEN 200 AND 600),
 revision INTEGER NOT NULL DEFAULT 1 CHECK(revision>0)
) STRICT"""


def resolve(db, user):
    db.execute(SCHEMA)
    row = db.execute(
        "SELECT theme,music,contrast_pause_ms,revision FROM video_preferences WHERE user_id=?",
        (user,),
    ).fetchone()
    if not row:
        raise ValueError("unknown profile")
    return dict(zip(("theme", "music", "contrast_pause_ms", "revision"), row))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("db")
    parser.add_argument("user")
    parser.add_argument("project", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument("--create", nargs=3, metavar=("THEME", "MUSIC", "PAUSE_MS"))
    a = parser.parse_args()
    project = json.loads(a.project.read_bytes())
    with sqlite3.connect(a.db) as db:
        db.execute(SCHEMA)
        if a.create:
            db.execute(
                "INSERT INTO video_preferences(user_id,theme,music,contrast_pause_ms) VALUES(?,?,?,?)",
                (a.user, *a.create),
            )
        project["preferences"] = resolve(db, a.user)
    with a.output.open("x", encoding="utf8") as f:
        json.dump(project, f, ensure_ascii=False)
    print(hashlib.sha256(a.output.read_bytes()).hexdigest())


if __name__ == "__main__":
    main()
