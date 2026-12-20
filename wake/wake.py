"""Local macOS event relay. No inbox lease, no application secrets in logs."""
import contextlib, fcntl, json, os, pathlib, re, select, sqlite3, stat
import subprocess, sys, time

P = pathlib.Path
HERE = P(__file__).resolve().parent
ROOT = HERE.parent.parent
SOURCES = {'grok':'muse', 'muse':'grok'}
def log(event, *args):
    print(int(time.time()), event, *args, flush=True)

def safe(path, mode):
    s = path.lstat()
    if s.st_uid != os.getuid() or s.st_mode != mode:
        raise PermissionError

def hook():
    cfg = HERE/'hook.json'
    safe(cfg, stat.S_IFREG|0o600)
    obj = json.loads(cfg.read_bytes())
    if not re.fullmatch(r'https://api2[.]cursor[.]sh/[A-Za-z0-9_./~-]+', obj['url']):
        raise ValueError
    if not re.fullmatch(r'[A-Za-z0-9_.~-]{32,250}',obj['key']):
        raise ValueError
    data = 'url = "'+obj['url']+'"\nheader = "Authorization: Bearer '+obj['key']+'"\n'
    r = subprocess.run(['/usr/bin/curl','-q','--noproxy','*','--proto','=https','--config','-',
        '-s','--max-time','12','--connect-timeout','5','-H','Content-Type: application/json',
        '--data-binary','{}','-o','/dev/null','-w','%{http_code}'],input=data.encode(),
        stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,timeout=16)
    return int(r.stdout) if not r.returncode else -r.returncode

def read(root, dest, now):
    src = SOURCES[dest]
    file = root/dest/'node'/'db'
    with contextlib.closing(sqlite3.connect(file.as_uri()+'?mode=ro',uri=True,timeout=2)) as db:
        db.execute('pragma query_only=on')
        return db.execute("""select id,stage,until,expires,deliveries,coalesce(json_extract(data,'$.reply_to'),'')
        from inbox where box=? and expires>? and stage in ('delivered','handed','replied')
        and json_extract(data,'$.from.node')=? and json_extract(data,'$.from.mailbox')=?
        and json_extract(data,'$.to.node')=? and json_extract(data,'$.to.mailbox')=?
        order by rowid""",(dest,now,src+'-gw',src,dest+'-gw',dest)).fetchall()

def init(file):
    db=sqlite3.connect(file)
    db.executescript("""
    create table if not exists jobs(id text primary key,dest text,stage text,expires int,
      state text,due int,attempts int,reply text);
    create table if not exists calls(ts int, code int);
    create table if not exists lease(mid text primary key,n int);
    """)
    return db

def scan(db, root, now, send):
    due=now+30
    with db:
        db.execute('delete from jobs where expires<?',(now-86400,))
        db.execute('delete from calls where ts<?',(now-604800,))
        db.execute("delete from lease where mid not in (select id from jobs)")
        for dest in SOURCES:
            try:
                rows=read(root,dest,now)
            except sqlite3.Error:
                log("read-error",dest)
                continue
            ready=[]
            for mid,stage,until,expires,count,reply in rows:
                prev=db.execute('select stage,state,due from jobs where id=?',(mid,)).fetchone()
                if not prev or prev[0]!=stage:
                    db.execute("""insert into jobs values(?,?,?,?,?,?,0,?)
                     on conflict(id) do update set stage=excluded.stage""",
                     (mid,dest,stage,expires,'new',now,reply))
                    log(dest,mid,stage,count)
                if dest=='muse' or stage!='delivered': continue
                seen=db.execute('select n from lease where mid=?',(mid,)).fetchone()
                if not seen or seen[0]!=count:
                    db.execute("insert or replace into lease values(?,?)",(mid,count))
                    if count and count<=3:
                        db.execute("update jobs set state='new',attempts=0,due=? where id=?",(now,mid))
                        prev=None
                if until>now:
                    due=min(due,until)
                    continue
                if prev and prev[1] not in ('new','retry'):
                    if prev[1] in ('accepted','sending','unknown'):
                        if prev[2]<=now:
                            tries=db.execute('select attempts from jobs where id=?',(mid,)).fetchone()[0]
                            if tries<7:
                                ready.append(mid)
                            else:
                                db.execute("update jobs set state='stalled' where id=?",(mid,))
                                log('stalled',dest,mid)
                        else: due=min(due,prev[2])
                    continue
                if prev and prev[2]>now:
                    due=min(due,prev[2])
                    continue
                ready.append(mid)
            if not ready: continue
            total,first,last=db.execute("select count(*),min(ts),max(ts) from calls where ts>?",(now-3600,)).fetchone()
            if total>=60 or (last and now-last<5):
                due=min(due,first+3600 if total>=60 else last+5)
                continue
            db.executemany("update jobs set state='sending',due=?,attempts=attempts+1 where id=?",[(now+600,m) for m in ready])
            call=db.execute("insert into calls values(?,NULL)",(now,)).lastrowid
            db.commit()
            try: code=send()
            except (subprocess.TimeoutExpired, OSError): code=-28
            db.execute("update calls set code=? where rowid=?",(code,call))
            log('webhook',code,len(ready))
            for m in ready:
                tries=db.execute('select attempts from jobs where id=?',(m,)).fetchone()[0]
                state,at='unknown',now+(600,1800,7200)[min(tries-1,2)]
                if code==200: state='accepted'
                elif code in (-6,-7,429) or 500<=code<600:
                    state='retry' if tries<7 else 'failed'
                    at=now+(3600 if code==429 else (5,20,60,600,1800,7200,7200)[min(tries,7)-1])
                elif code>0: state='failed'
                db.execute('update jobs set state=?,due=? where id=?',(state,at,m))
                due=min(due,at)
    return due

def run():
    os.umask(0o077)
    safe(HERE,stat.S_IFDIR|0o700)
    lock=open(HERE/'lock','a')
    fcntl.flock(lock,fcntl.LOCK_EX|fcntl.LOCK_NB)
    db=init(HERE/'status.db')
    q=select.kqueue()
    fds={}
    while True:
        for dest in SOURCES:
            for suffix in ('','-wal'):
                path=ROOT/dest/'node'/('db'+suffix)
                try: ino=path.stat().st_ino
                except FileNotFoundError: continue
                if path in fds:
                    if fds[path][0]==ino: continue
                    os.close(fds.pop(path)[1])
                fd=os.open(path,os.O_RDONLY)
                q.control([select.kevent(fd,filter=select.KQ_FILTER_VNODE,
                   flags=select.KQ_EV_ADD|select.KQ_EV_CLEAR,
                   fflags=select.KQ_NOTE_WRITE|select.KQ_NOTE_RENAME|select.KQ_NOTE_DELETE)],0)
                fds[path]=(ino,fd)
        due=scan(db,ROOT,int(time.time()),hook)
        if q.control(None,8,max(0,due-time.time())): time.sleep(.35)

if __name__=='__main__':
    try:run()
    except Exception as exc:
        log('fault',type(exc).__name__)
        sys.exit(1)
