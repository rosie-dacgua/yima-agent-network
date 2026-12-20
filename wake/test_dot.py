import json
from pathlib import Path
import sqlite3
import tempfile
import unittest
from unittest.mock import patch

import dot
import mail


class DotTest(unittest.TestCase):
    def test_scope(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            path = root / "dot/node/db"
            path.parent.mkdir(parents=True)
            db = sqlite3.connect(path)
            db.execute("create table inbox(id,box,data,stage,until,expires,deliveries)")
            for i, name in enumerate(["grok","muse","duet","other","grok","grok","grok","grok","grok"]):
                msg = {"from":{"node":name+"-gw" if i!=4 else "muse-gw","mailbox":name},
                       "to":{"node":"dot-gw","mailbox":"dot" if i!=5 else "muse"}}
                db.execute("insert into inbox values(?,?,?,?,?,?,0)",
                           (i,"dot",json.dumps(msg),"delivered" if i!=6 else "handed",
                            200 if i==7 else 0,100 if i==8 else 200))
            db.commit()
            db.close()
            self.assertEqual([r[0] for r in dot.pending(root,"dot",100)], [0,1,2])

    def test_grant(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp)/"active"
            self.assertFalse(dot.active(path,100))
            path.write_text("100 team90:" + "A"*70)
            path.chmod(0o600)
            self.assertTrue(dot.active(path,100))
            self.assertFalse(dot.active(path,100+90*86400))
            path.chmod(0o644)
            self.assertFalse(dot.active(path,100))

    def test_fixed_mail(self):
        with patch.object(mail,"cli",side_effect=[{"ref":"gmail:draft:123"},{}]) as cli:
            tag=mail.fixed_notice("demo@dotmail.com","YIMA-DOT-INBOX ","YIMA CHECK INBOX")
            self.assertRegex(tag,"^[0-9A-F]{8}$")
            self.assertEqual(cli.call_args_list[0].args[0],["draft","--to","demo@dotmail.com",
                             "--subject","YIMA-DOT-INBOX "+tag,"--body","YIMA CHECK INBOX"])

    @unittest.skipUnless(hasattr(__import__("select"), "kqueue"), "macOS event monitor")
    def test_burst(self):
        import threading
        import time
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            path = root / "dot/node/db"
            path.parent.mkdir(parents=True)
            db = sqlite3.connect(path)
            db.execute("create table inbox(id,box,data,stage,until,expires,deliveries)")
            db.close()
            def send():
                c = sqlite3.connect(path)
                for n in ("grok","muse","duet"):
                    data = {"from":{"node":n+"-gw","mailbox":n},"to":{"node":"dot-gw","mailbox":"dot"}}
                    c.execute("insert into inbox values(?,?,?,?,?,?,0)",
                              (n,"dot",json.dumps(data),"delivered",0,int(time.time())+100))
                    c.commit()
                    time.sleep(.05)
                c.close()
            batches = dot.events(root, timeout=2, dest="dot",reader=dot.pending,settle=.4)
            self.assertEqual(next(batches), [])
            writer = threading.Thread(target=send)
            writer.start()
            try:
                self.assertEqual(len(next(batches)), 3)
            finally:
                writer.join()
                batches.close()
