import stat,fcntl,os,pathlib,re,sqlite3,sys,time
HERE=pathlib.Path(__file__).resolve().parent
sys.path.insert(0,str(HERE))
from mail import deliver

def main():
    os.umask(0o077)
    from wake import safe
    safe(HERE,stat.S_IFDIR|0o700)
    lock=open(HERE/'mail.lock','a')
    fcntl.flock(lock,fcntl.LOCK_EX|fcntl.LOCK_NB)
    db=sqlite3.connect(HERE/'mail.db')
    from feed import events
    batches=events()
    for ids in batches:
        if not isinstance(ids,list) or len(ids)>10000 or any(not re.fullmatch('[a-f0-9]{64}',i) for i in ids):
            raise ValueError
        if ids: deliver(db,ids,int(time.time()))

if __name__=='__main__':
    try:main()
    except Exception as exc:
        print(int(time.time()),'fault',type(exc).__name__,flush=True)
        sys.exit(1)
