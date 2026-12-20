"""Event-driven Dotmail notifier. No inbox lease or message content in mail."""
import contextlib
import fcntl
import os
from pathlib import Path
import re
import sqlite3
import stat
import time

from feed import events
import mail
from wake import safe

HERE = Path(__file__).resolve().parent


def pending(root, dest, now):
    if dest != "dot":
        raise ValueError("unexpected destination")
    path = root / "dot/node/db"
    with contextlib.closing(sqlite3.connect(path.as_uri() + "?mode=ro", uri=True, timeout=2)) as db:
        return db.execute("""
            SELECT id, stage, until, expires, deliveries, NULL
            FROM inbox
            WHERE box='dot' AND expires>? AND stage='delivered' AND until<=?
              AND json_extract(data,'$.to.node')='dot-gw'
              AND json_extract(data,'$.to.mailbox')='dot'
              AND json_extract(data,'$.from.mailbox') IN ('grok','muse','duet')
              AND json_extract(data,'$.from.node')=json_extract(data,'$.from.mailbox') || '-gw'
            ORDER BY rowid
        """, (now, now)).fetchall()


def active(path, now):
    try:
        safe(path, stat.S_IFREG | 0o600)
        start, code = path.read_text().split()
        return (bool(re.fullmatch(r"team90:[A-Za-z0-9_-]{70}", code))
                and int(start) <= now < int(start) + 90 * 86400)
    except (OSError, ValueError):
        return False


def main():
    os.umask(0o077)
    safe(HERE, stat.S_IFDIR | 0o700)
    root = Path(os.environ["YIMA_ROOT"])
    grant = Path(os.environ["YIMA_GRANTS"]) / "active"
    recipient = os.environ["YIMA_DOT_TO"]
    if not (root.is_absolute() and grant.is_absolute()
            and re.fullmatch(r"[A-Za-z0-9_.+][A-Za-z0-9_.+-]*@gmail[.]com", mail.FROM)
            and re.fullmatch(r"[A-Za-z0-9_.+][A-Za-z0-9_.+-]*@dotmail[.]com", recipient)):
        raise ValueError("check Dot wake configuration")

    def notify():
        return mail.fixed_notice(recipient, "YIMA-DOT-INBOX ", "YIMA CHECK INBOX")

    with open(HERE / "dot.lock", "a") as lock, contextlib.closing(sqlite3.connect(HERE / "dot.db")) as db:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        print(int(time.time()), "ready", flush=True)
        for ids in events(root, dest="dot", reader=pending, settle=3):
            now = int(time.time())
            if ids and active(grant, now):
                mail.deliver(db, ids, now, notify)


if __name__ == "__main__":
    main()
