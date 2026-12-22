"""Register measured full-mix loudness for one frozen template selection."""

import argparse, sqlite3, hashlib
from pathlib import Path
from auto import measure, sha


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for field in ("preferences", "rules", "release", "selector", "reference"):
        parser.add_argument(field)
    args = parser.parse_args()
    with sqlite3.connect(
        Path(args.rules).resolve().as_uri() + "?mode=ro", uri=True
    ) as db:
        release = db.execute(
            "SELECT body FROM template_release_yaml WHERE name='production' AND version='1'"
        ).fetchone()
        if not release or hashlib.sha256(release[0]).hexdigest() != args.release:
            raise ValueError("wrong frozen template")
        name, version = args.selector.split("@")
        body = db.execute(
            "SELECT body FROM template_rules_yaml WHERE name=? AND version=?",
            (name, version),
        ).fetchone()
        if not body or hashlib.sha256(body[0]).hexdigest().encode() not in release[0]:
            raise ValueError("rule absent from release")
        ref = sha(args.reference)
        if ref.encode() not in body[0]:
            raise ValueError("reference hash not in rule")
    value, _ = measure(args.reference)
    with sqlite3.connect(args.preferences) as db:
        db.execute(
            "CREATE TABLE IF NOT EXISTS template_audio(release TEXT,selector TEXT,mix_lufs REAL,pcm_sha TEXT,method TEXT,PRIMARY KEY(release,selector))"
        )
        db.execute(
            "INSERT INTO template_audio VALUES(?,?,?,?,?)",
            (args.release, args.selector, value, ref, "EBU R128 original full mix"),
        )
    print(value)


if __name__ == "__main__":
    main()
