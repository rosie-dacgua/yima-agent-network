import unittest,tempfile,json,sqlite3,pathlib,contextlib,io
import wake
class Test(unittest.TestCase):
 def setUp(self):
  td=tempfile.TemporaryDirectory()
  self.addCleanup(td.cleanup)
  self.root=pathlib.Path(td.name)
  self.db=wake.init(':memory:')
  self.addCleanup(self.db.close)
  self.sources={}
  for n in ['muse','grok']:
   d=self.root/n/'node'
   d.mkdir(parents=True)
   c=sqlite3.connect(d/'db')
   self.sources[n]=c
   self.addCleanup(c.close)
   c.execute('pragma journal_mode=wal')
   c.execute('create table inbox(id text,box text,data text,stage text,until int,expires int,deliveries int)')
  self.calls=[]
 def put(self,mid,d='grok',src=None,until=0,exp=5000):
  src=src or wake.SOURCES[d]
  a=lambda n:dict(node=n+'-gw',mailbox=n)
  c=self.sources[d]
  c.execute("insert into inbox values(?,?,?,'delivered',?,?,0)",(mid,d,json.dumps({'from':a(src),'to':a(d),'body':'SECRET'}),until,exp))
  c.commit()
 def run_once(self,n,code=200):
  out=io.StringIO()
  with contextlib.redirect_stdout(out):wake.scan(self.db,self.root,n,lambda:self.calls.append(n) or code)
  self.assertNotIn('SECRET',out.getvalue())
 def test_batch(self):
  self.put('a');self.put('b');self.put('third',src='other');self.put('old',exp=1)
  for t in [10,30,100,200]:self.run_once(t)
  self.assertEqual(self.calls,[10])
  self.assertEqual(self.db.execute('select count(*) from jobs').fetchone()[0],2)
  self.assertEqual(self.sources['grok'].execute("select count(*) from inbox where stage='delivered' and deliveries=0").fetchone()[0],4)
 def test_muse(self):
  self.put('a','muse');self.run_once(10)
  self.assertEqual(self.db.execute('select stage from jobs').fetchone()[0],'delivered')
  self.sources['muse'].execute("update inbox set stage='handed'");self.sources['muse'].commit()
  self.run_once(11)
  self.assertEqual(self.db.execute('select stage from jobs').fetchone()[0],'handed')
  self.assertFalse(self.calls)
 def test_retry(self):
  self.put('a',until=12)
  for t in (10,12,13,17,37,97,300):self.run_once(t,503)
  self.assertEqual(self.calls,[12,17,37,97])
 def test_unknown(self):
  self.put('a')
  for t in (15,20,160,1600):self.run_once(t,-28)
  self.assertEqual(self.calls,[15,1600])
 def test_lease(self):
  self.put('a')
  self.run_once(11)
  c=self.sources['grok']
  c.execute("update inbox set deliveries=1,until=45");c.commit()
  self.run_once(22)
  self.run_once(46)
  self.assertEqual(self.calls,[11,46])
 def test_outage(self):
  self.put('a')
  for t in [10,15,35,95,320]:self.run_once(t,-7)
  self.run_once(695)
  self.assertEqual(self.calls,[10,15,35,95,695])
 def test_auth(self):
  self.put('a')
  for t in (15,20,160):self.run_once(t,401)
  self.assertEqual(self.calls,[15])
if __name__=='__main__':unittest.main()
