"""Private read-only identifiers for the fixed Gmail sender."""
import contextlib,hashlib,os,select,sqlite3,time
from wake import read,ROOT

def events(root=ROOT,timeout=20,*,dest="muse",reader=read,settle=0.45):
    files=[root/dest/'node'/n for n in ('db','db-wal')]
    fds={}
    with contextlib.closing(select.kqueue()) as k:
        try:
            while True:
                for path in files:
                    try:ino=path.stat().st_ino
                    except FileNotFoundError:ino=None
                    if path in fds:
                        if fds[path][0]==ino:continue
                        os.close(fds.pop(path)[1])
                    if ino is None:continue
                    try:fd=os.open(path,os.O_RDONLY)
                    except FileNotFoundError:continue
                    fds[path]=(os.fstat(fd).st_ino,fd)
                    k.control([select.kevent(fd,filter=select.KQ_FILTER_VNODE,flags=select.KQ_EV_ADD|select.KQ_EV_CLEAR,
                        fflags=select.KQ_NOTE_WRITE|select.KQ_NOTE_DELETE|select.KQ_NOTE_RENAME)],0)
                now=int(time.time())
                try:rows=reader(root,dest,now)
                except sqlite3.Error:
                    print(now,'mail-read-error',flush=True)
                    rows=[]
                yield [hashlib.sha256((mid+(':'+str(min(count,3)) if count else '')).encode()).hexdigest()
                       for mid,stage,until,_,count,_ in rows if stage=='delivered' and until<=now]
                if k.control(None,2,timeout):time.sleep(settle)
        finally:
            for _,fd in fds.values():os.close(fd)
