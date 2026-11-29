#!/usr/bin/env python3
"""Atomic programme-wide budget bookkeeping. No model or credential access."""
import contextlib
import datetime
import decimal
import fcntl
import hashlib
import json
import os
import pathlib
import re
import secrets
import sqlite3
import stat
import subprocess
import sys

CAP=1_000_000_000_000
NANO=1_000_000_000
SAFE_ID=re.compile(r'[A-Za-z0-9_.:/-]{1,200}')


class BudgetError(ValueError):
    pass


def _sha(raw):return hashlib.sha256(raw).hexdigest()
def _utc():return datetime.datetime.now(datetime.timezone.utc).isoformat()
def _money(n):return format((decimal.Decimal(n)/NANO).normalize(),'f')

def _nanos(value, *, incident=False):
    if isinstance(value,bool):raise BudgetError('amount must be finite nonnegative decimal')
    try:d=decimal.Decimal(str(value))
    except decimal.InvalidOperation:raise BudgetError('amount must be finite nonnegative decimal') from None
    if not d.is_finite() or d<0 or d.as_tuple().exponent < -9 or d>(decimal.Decimal('9223372036.854775807') if incident else 1000):raise BudgetError('amount must be finite nonnegative decimal')
    return int(d*NANO)


def _identity(pid):
    try:
        if sys.platform.startswith('linux'):
            raw=pathlib.Path('/proc')/str(pid)/'stat'
            start=raw.read_text().rsplit(')',1)[1].split()[19]
        else:
            start=subprocess.check_output(['/bin/ps','-p',str(pid),'-o','lstart='],stderr=subprocess.DEVNULL,text=True).strip()
        if not start:raise BudgetError('owner process identity unavailable')
        return str(os.getuid())+':'+str(pid)+':'+start
    except (OSError,subprocess.CalledProcessError,IndexError):raise BudgetError('owner process identity unavailable') from None


def _alive(owner):
    try:return _identity(int(owner.split(':',2)[1]))==owner
    except (BudgetError,ValueError,IndexError):return False


def _regular(path,create=False):
    flags=os.O_RDWR if create else os.O_RDONLY
    if create:flags|=os.O_CREAT
    flags|=getattr(os,'O_NOFOLLOW',0)
    try:
        fd=os.open(path,flags,0o600)
        info=os.fstat(fd)
        if not stat.S_ISREG(info.st_mode) or info.st_uid!=os.getuid():
            os.close(fd);raise BudgetError('budget file ownership/type invalid')
        if create and info.st_mode&0o077:
            os.close(fd);raise BudgetError('coordinator file must be private')
        return fd
    except OSError:raise BudgetError('budget file unavailable or unsafe') from None


def _json(raw):
    def unique(pairs):
        out={}
        for k,v in pairs:
            if k in out:raise BudgetError('duplicate budget field')
            out[k]=v
        return out
    try:return json.loads(raw,parse_float=decimal.Decimal,object_pairs_hook=unique,parse_constant=lambda _:(_ for _ in ()).throw(BudgetError('nonfinite budget data')))
    except (ValueError,UnicodeError):raise BudgetError('budget data invalid') from None


class ProgrammeLedger:
    def __init__(self,ledger,*,_caller_pid=None):
        self.path=pathlib.Path(ledger)
        self.dbpath=pathlib.Path(str(self.path)+'.coordinator.sqlite3')
        self.lockpath=pathlib.Path(str(self.path)+'.coordinator.lock')
        self.authpath=pathlib.Path(str(self.path)+'.authorization.json')
        self.owner=_identity(os.getpid() if _caller_pid is None else _caller_pid)

    @contextlib.contextmanager
    def _locked(self):
        fd=_regular(self.lockpath,True)
        try:
            fcntl.flock(fd,fcntl.LOCK_EX)
            yield
        finally:
            fcntl.flock(fd,fcntl.LOCK_UN);os.close(fd)

    def _legacy(self):
        fd=_regular(self.path)
        try:
            with os.fdopen(fd,'rb') as stream:raw=stream.read(32*1024*1024+1)
        except OSError:raise BudgetError('budget history unreadable') from None
        if len(raw)>32*1024*1024 or raw and not raw.endswith(b'\n'):raise BudgetError('budget history incomplete or oversized')
        with decimal.localcontext() as ctx:
            ctx.prec=80
            total=decimal.Decimal(0)
            for line in raw.splitlines():
                if not line.strip():continue
                row=_json(line)
                if not isinstance(row,dict) or 'usd' not in row or isinstance(row['usd'],bool):raise BudgetError('budget history row invalid')
                try:value=decimal.Decimal(str(row['usd']))
                except decimal.InvalidOperation:raise BudgetError('budget history amount invalid') from None
                if not value.is_finite() or abs(value)>1_000_000_000:raise BudgetError('budget history amount invalid')
                total+=value
            if total<0:raise BudgetError('historical total cannot be negative')
            conservative=int((total*NANO).to_integral_value(rounding=decimal.ROUND_CEILING))
        return raw,conservative

    def _programme_id(self,raw):
        info=self.path.stat()
        return _sha((str(info.st_dev)+':'+str(info.st_ino)+':').encode()+raw)

    def _auth(self,programme_id):
        try:
            fd=_regular(self.authpath)
            with os.fdopen(fd,'rb') as stream:raw=stream.read(65537)
            if len(raw)>65536:return False
            data=_json(raw)
            return (data.get('schema_version')==1 and data.get('calls_authorized') is True
                    and data.get('programme_id')==programme_id and data.get('ceiling_usd')=='1000'
                    and data.get('reviewed_coordinator_sha256')==_sha(pathlib.Path(__file__).read_bytes())
                    and re.fullmatch('[0-9a-f]{64}',data.get('review_receipt_sha256','')) is not None)
        except (BudgetError,OSError,AttributeError):return False

    def _db(self,raw,total,create):
        if not self.dbpath.exists() and not create:return None
        fd=_regular(self.dbpath,True);os.close(fd)
        try:
            db=sqlite3.connect(self.dbpath,timeout=30,isolation_level=None)
            db.row_factory=sqlite3.Row
            db.execute('PRAGMA synchronous=FULL')
            db.execute('PRAGMA journal_mode=DELETE')
            db.execute('BEGIN IMMEDIATE')
            db.execute('CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY,value TEXT NOT NULL)')
            db.execute('CREATE TABLE IF NOT EXISTS reservations (id TEXT PRIMARY KEY,owner TEXT NOT NULL,run_id TEXT NOT NULL,cell_id TEXT NOT NULL,worst INTEGER NOT NULL,state TEXT NOT NULL,actual INTEGER,created TEXT NOT NULL)')
            db.execute('CREATE TABLE IF NOT EXISTS events (seq INTEGER PRIMARY KEY AUTOINCREMENT,id TEXT UNIQUE NOT NULL,kind TEXT NOT NULL,nanos INTEGER NOT NULL,mirror BLOB NOT NULL)')
            if not db.execute("SELECT 1 FROM meta WHERE key='baseline_hash'").fetchone():
                values={'schema':'1','baseline_hash':_sha(raw),'baseline_bytes':str(len(raw)),'baseline_nanos':str(total),'programme_id':self._programme_id(raw)}
                db.executemany('INSERT INTO meta(key,value) VALUES(?,?)',values.items())
            db.commit()
            self._sync(db,raw)
            return db
        except BudgetError:
            if 'db' in locals():db.close()
            raise
        except (sqlite3.Error,OSError):
            if 'db' in locals():db.close()
            raise BudgetError('coordinator database unavailable or corrupt') from None

    def _meta(self,db):return dict(db.execute('SELECT key,value FROM meta').fetchall())

    def _sync(self,db,raw=None):
        if raw is None:raw,_=self._legacy()
        meta=self._meta(db)
        length=int(meta['baseline_bytes'])
        if len(raw)<length or _sha(raw[:length])!=meta['baseline_hash']:raise BudgetError('prior budget history changed')
        expected=b''.join(bytes(row['mirror']) for row in db.execute('SELECT mirror FROM events ORDER BY seq'))
        tail=raw[length:]
        if not expected.startswith(tail) or tail and not tail.endswith(b'\n'):raise BudgetError('uncoordinated or incomplete budget history append')
        missing=expected[len(tail):]
        if missing:
            fd=os.open(self.path,os.O_WRONLY|os.O_APPEND|getattr(os,'O_NOFOLLOW',0))
            try:
                while missing:
                    written=os.write(fd,missing)
                    if written<=0:raise BudgetError('budget mirror append failed')
                    missing=missing[written:]
                os.fsync(fd)
            except OSError:raise BudgetError('budget mirror append failed; coordinator must reconcile') from None
            finally:os.close(fd)

    def _halted(self,db):
        return db is not None and db.execute("SELECT 1 FROM meta WHERE key='halted'").fetchone() is not None

    def _totals(self,db):
        meta=self._meta(db)
        spent=int(meta['baseline_nanos'])+sum(row['nanos'] for row in db.execute('SELECT nanos FROM events'))
        held=db.execute("SELECT COALESCE(SUM(worst),0) FROM reservations WHERE state IN ('reserved','sent')").fetchone()[0]
        return spent,held

    def _event(self,db,kind,nanos,note,reservation_id=None):
        ident='event_'+secrets.token_hex(16)
        fields={'ts':_utc(),'note':note,'programme_event_id':ident,'kind':kind}
        if reservation_id:fields['reservation_id']=reservation_id
        text=json.dumps(fields,sort_keys=True,separators=(',',':'))
        raw=(text[:-1]+',"usd":'+_money(nanos)+'}\n').encode()
        db.execute('INSERT INTO events(id,kind,nanos,mirror) VALUES(?,?,?,?)',(ident,kind,nanos,raw))

    def status(self):
        with self._locked():
            raw,total=self._legacy();db=self._db(raw,total,False)
            try:
                if db is None:spent,held,ident=total,0,self._programme_id(raw)
                else:spent,held=self._totals(db);ident=self._meta(db)['programme_id']
                return {'schema_version':1,'scope':'programme','writer_protocol':'atomic-ceiling-reserve-settle-v1','programme_id':ident,
                        'ceiling_usd':'1000','spent_usd':_money(spent),'reserved_usd':_money(held),'available_usd':_money(max(0,CAP-spent-held)),
                        'calls_authorized':not self._halted(db) and self._auth(ident),'halted':self._halted(db),'coordinator_sha256':_sha(pathlib.Path(__file__).read_bytes()),
                        'history_unchanged':True}
            finally:
                if db is not None:db.close()

    def reserve(self,worst_usd,run_id,cell_id):
        worst=_nanos(worst_usd)
        if worst<=0 or not isinstance(run_id,str) or not isinstance(cell_id,str) or not SAFE_ID.fullmatch(run_id) or not SAFE_ID.fullmatch(cell_id):raise BudgetError('reservation inputs invalid')
        with self._locked():
            raw,total=self._legacy();db=self._db(raw,total,False)
            try:
                ident=self._programme_id(raw) if db is None else self._meta(db)['programme_id']
                if self._halted(db) or not self._auth(ident):raise BudgetError('reviewed programme authorization required; incidents halt admission')
                if db is None:db=self._db(raw,total,True)
                db.execute('BEGIN IMMEDIATE')
                spent,held=self._totals(db)
                if spent+held+worst>CAP:raise BudgetError('programme ceiling would be exceeded')
                reservation='reservation_'+secrets.token_hex(16)
                db.execute('INSERT INTO reservations VALUES(?,?,?,?,?,?,?,?)',(reservation,self.owner,run_id,cell_id,worst,'reserved',None,_utc()))
                db.commit()
                return {'reservation_id':reservation,'worst_usd':_money(worst),'programme_id':ident,'state':'reserved'}
            finally:
                if db is not None:db.close()

    def _owned(self,db,ident):
        row=db.execute('SELECT * FROM reservations WHERE id=?',(ident,)).fetchone()
        if row is None or row['owner']!=self.owner:raise BudgetError('reservation owner mismatch')
        return row

    def mark_sent(self,ident):
        with self._locked():
            raw,total=self._legacy();db=self._db(raw,total,False)
            if db is None:raise BudgetError('reservation unavailable')
            try:
                db.execute('BEGIN IMMEDIATE');row=self._owned(db,ident)
                if self._halted(db) or not self._auth(self._meta(db)['programme_id']):raise BudgetError('reviewed programme authorization required; incidents halt admission')
                if row['state']!='reserved':raise BudgetError('reservation cannot begin another attempt')
                db.execute("UPDATE reservations SET state='sent' WHERE id=?",(ident,));db.commit()
                return {'reservation_id':ident,'state':'sent'}
            finally:db.close()

    def settle(self,ident,actual_usd):
        actual=_nanos(actual_usd)
        with self._locked():
            raw,total=self._legacy();db=self._db(raw,total,False)
            if db is None:raise BudgetError('reservation unavailable')
            try:
                db.execute('BEGIN IMMEDIATE');row=self._owned(db,ident)
                if row['state']=='settled' and row['actual']==actual:return {'reservation_id':ident,'state':'settled','actual_usd':_money(actual)}
                if row['state'] not in ('reserved','sent') or actual>row['worst'] or row['state']=='sent' and actual==0:raise BudgetError('settlement exceeds or conflicts with reservation')
                db.execute("UPDATE reservations SET state='settled',actual=? WHERE id=?",(actual,ident))
                self._event(db,'settlement',actual,'reserved attempt settlement',ident)
                db.commit();self._sync(db)
                return {'reservation_id':ident,'state':'settled','actual_usd':_money(actual)}
            finally:db.close()

    def incident(self,ident,actual_usd,reason):
        actual=_nanos(actual_usd,incident=True)
        if reason not in ('cost_bound_exceeded','token_bound_exceeded','billing_metadata_invalid'):raise BudgetError('incident reason invalid')
        with self._locked():
            raw,total=self._legacy();db=self._db(raw,total,False)
            if db is None:raise BudgetError('reservation unavailable')
            try:
                db.execute('BEGIN IMMEDIATE');row=self._owned(db,ident)
                prior=db.execute('SELECT value FROM meta WHERE key=?',('incident:'+ident,)).fetchone()
                if row['state']=='incident' and row['actual']==actual and prior and prior['value']==reason:
                    return {'reservation_id':ident,'state':'incident','actual_usd':_money(actual),'halted':True}
                if row['state']!='sent' or actual<row['worst']:raise BudgetError('incident conflicts with sent reservation')
                db.execute("UPDATE reservations SET state='incident',actual=? WHERE id=?",(actual,ident))
                db.execute("INSERT OR IGNORE INTO meta(key,value) VALUES('halted','incident')")
                db.execute('INSERT INTO meta(key,value) VALUES(?,?)',('incident:'+ident,reason))
                self._event(db,'incident_'+reason,actual,'billed bound violation; programme halted',ident)
                db.commit();self._sync(db)
                return {'reservation_id':ident,'state':'incident','actual_usd':_money(actual),'halted':True}
            finally:db.close()

    def release(self,ident):
        with self._locked():
            raw,total=self._legacy();db=self._db(raw,total,False)
            if db is None:raise BudgetError('reservation unavailable')
            try:
                db.execute('BEGIN IMMEDIATE');row=self._owned(db,ident)
                if row['state']=='released':return {'reservation_id':ident,'state':'released'}
                if row['state']!='reserved':raise BudgetError('reservation cannot be released')
                db.execute("UPDATE reservations SET state='released',actual=0 WHERE id=?",(ident,));db.commit()
                return {'reservation_id':ident,'state':'released'}
            finally:db.close()

    def reconcile_uncertain(self,ident):
        with self._locked():
            raw,total=self._legacy();db=self._db(raw,total,False)
            if db is None:raise BudgetError('reservation unavailable')
            try:
                db.execute('BEGIN IMMEDIATE');row=db.execute('SELECT * FROM reservations WHERE id=?',(ident,)).fetchone()
                if row is None or row['state'] not in ('reserved','sent') or _alive(row['owner']):raise BudgetError('only dead-owner uncertainty can be charged at worst case')
                db.execute("UPDATE reservations SET state='uncertain',actual=worst WHERE id=?",(ident,))
                self._event(db,'uncertain_worst_case',row['worst'],'dead owner uncertain attempt; no refund',ident)
                db.commit();self._sync(db)
                return {'reservation_id':ident,'state':'uncertain','charged_usd':_money(row['worst'])}
            finally:db.close()

    def add(self,usd,note):
        amount=_nanos(usd)
        if not isinstance(note,str) or not 0<len(note)<=1000 or any(c in note for c in '\r\n\x00'):raise BudgetError('legacy report note invalid')
        with self._locked():
            raw,total=self._legacy();db=self._db(raw,total,True)
            try:
                db.execute('BEGIN IMMEDIATE');spent,held=self._totals(db)
                if spent+held+amount>CAP:raise BudgetError('programme ceiling would be exceeded')
                self._event(db,'legacy_unreserved_reporting',amount,note)
                db.commit();self._sync(db)
                return {'state':'reported_not_authorized','spent_usd':_money(spent+amount),'warning':'legacy add is reporting only; reserve before every future paid call'}
            finally:db.close()


def main(argv):
    if len(argv)<2:return 2
    try:
        coordinator=ProgrammeLedger(argv[0],_caller_pid=os.getppid())
        command=argv[1];args=argv[2:]
        if command=='total' and not args:
            print(format(decimal.Decimal(coordinator.status()['spent_usd']).quantize(decimal.Decimal('.0001')),'f'));return 0
        if command=='status' and not args:result=coordinator.status()
        elif command=='add' and len(args)==2:result=coordinator.add(args[0],args[1])
        else:
            raw=sys.stdin.buffer.read(65537)
            if len(raw)>65536:raise BudgetError('budget request oversized')
            request=_json(raw)
            if not isinstance(request,dict):raise BudgetError('budget request invalid')
            if command=='reserve' and not args and set(request)=={'worst_usd','run_id','cell_id'}:
                result=coordinator.reserve(request['worst_usd'],request['run_id'],request['cell_id'])
            elif command=='mark-sent' and not args and set(request)=={'reservation_id'}:
                result=coordinator.mark_sent(request['reservation_id'])
            elif command=='settle' and not args and set(request)=={'reservation_id','actual_usd'}:
                result=coordinator.settle(request['reservation_id'],request['actual_usd'])
            elif command=='incident' and not args and set(request)=={'reservation_id','actual_usd','reason'}:
                result=coordinator.incident(request['reservation_id'],request['actual_usd'],request['reason'])
            elif command=='release' and not args and set(request)=={'reservation_id'}:
                result=coordinator.release(request['reservation_id'])
            elif command=='reconcile-uncertain' and not args and set(request)=={'reservation_id'}:
                result=coordinator.reconcile_uncertain(request['reservation_id'])
            else:raise BudgetError('budget command or closed request schema invalid')
        print(json.dumps(result,sort_keys=True));return 0
    except (BudgetError,OSError,sqlite3.Error,decimal.InvalidOperation):
        print(json.dumps({'error':'programme_budget_refused','message':'budget request refused; no inference authority granted'}),file=sys.stderr)
        return 2


if __name__=='__main__':sys.exit(main(sys.argv[1:]))
