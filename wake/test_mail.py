import mail,sqlite3,unittest
class MailTest(unittest.TestCase):
 def test_budget(self):
  d=sqlite3.connect(':memory:')
  calls=[]
  def f():calls.append(1);return 'OK'
  for i in range(19):
   t=100000+i*31
   mail.deliver(d,[str(i)],t,f)
   mail.deliver(d,[str(i),'x'],t+1,f)
  self.assertEqual(len(calls),12)
  mail.deliver(d,[],110000,f)
  self.assertEqual(len(calls),12)
  d.close()
 def test_timeout(self):
  d=sqlite3.connect(':memory:')
  mail.deliver(d,['abc'],100000,lambda:1/0)
  mail.deliver(d,['abc'],100099,self.fail)
  self.assertEqual(d.execute("select tag from sent").fetchone()[0],'unknown')
  d.close()
 def test_draft_and_restart(self):
  import tempfile,pathlib
  with tempfile.TemporaryDirectory() as t:
   path=pathlib.Path(t)/'db'
   d=sqlite3.connect(path)
   def fail():raise mail.DraftError
   mail.deliver(d,['a'],100000,fail)
   mail.deliver(d,['a'],100061,lambda:'OK')
   self.assertEqual(d.execute('select tag from sent').fetchone()[0],'OK')
   def crash():raise SystemExit
   with self.assertRaises(SystemExit):mail.deliver(d,['b'],100150,crash)
   d.close()
   d=sqlite3.connect(path)
   mail.deliver(d,['b'],100760,lambda:'OK')
   self.assertEqual(d.execute('select count(*) from sent where tag="OK"').fetchone()[0],2)
   d.close()
 def test_wal(self):
  import feed,tempfile,pathlib,time
  with tempfile.TemporaryDirectory() as t:
   root=pathlib.Path(t)
   p=root/'muse/node/db';p.parent.mkdir(parents=True)
   c=sqlite3.connect(p)
   c.execute('create table inbox(id,box,data,stage,until,expires,deliveries)')
   c.close()
   g=feed.events(root,.01)
   self.assertEqual(next(g),[])
   c=sqlite3.connect(p);c.execute('pragma journal_mode=wal')
   c.execute("""insert into inbox values('x','muse','{"from":{"node":"grok-gw","mailbox":"grok"},"to":{"node":"muse-gw","mailbox":"muse"}}','delivered',0,?,0)""",(int(time.time())+3600,))
   c.commit()
   self.assertEqual(len(next(g)),1)
   c.close()
   self.assertEqual(len(next(g)),1)
   g.close()
 def test_daily_window(self):
  d=sqlite3.connect(':memory:')
  calls=[]
  def dispatch():calls.append(1);return 'OK'
  with __import__('contextlib').redirect_stdout(__import__('io').StringIO()):
   for i in range(48):
    mail.deliver(d,[str(i)],100000+i*900,dispatch)
   self.assertEqual(len(calls),48)
   mail.deliver(d,['fresh'],186399,dispatch)
   self.assertEqual(len(calls),48)
   mail.deliver(d,['fresh'],186401,dispatch)
   self.assertEqual(len(calls),49)
   self.assertEqual(d.execute("select count(*) from budget").fetchone()[0],48)
   self.assertEqual(d.execute("select count(*) from sent").fetchone()[0],49)
  d.close()
