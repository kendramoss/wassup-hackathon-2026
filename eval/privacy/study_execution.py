#!/usr/bin/env python3
"""Execution validity only: complete rows do not establish scientific eligibility."""
import re
import copy
import decimal
import json
import os
import pathlib
import stat


def canonical(value):
    return json.dumps(value,sort_keys=True,separators=(',',':'),ensure_ascii=True,allow_nan=False).encode()


class PrivateRun:
    def __init__(self,path):
        self._directory=None
        self.path=pathlib.Path(path).absolute()
        self.path.mkdir(mode=0o700,parents=False,exist_ok=False)
        self._directory=os.open(self.path,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW)
    def write_bytes(self,name,raw):
        if not re.fullmatch(r'[A-Za-z0-9_.-]{1,100}',name):raise ValueError('invalid private artifact name')
        fd=os.open(name,os.O_WRONLY|os.O_CREAT|os.O_EXCL|os.O_NOFOLLOW,0o600,dir_fd=self._directory)
        try:
            with os.fdopen(fd,'wb',closefd=False) as stream:stream.write(raw);stream.flush();os.fsync(fd)
            os.fsync(self._directory)
        finally:os.close(fd)
    def write_json(self,name,value):self.write_bytes(name,canonical(value)+b'\n')
    def close(self):
        if self._directory is not None:os.close(self._directory);self._directory=None
    def __del__(self):self.close()


def reconcile_attempts(raw,ledger):
    """Join only this run's authoritative reservations; never erase unknown SENT."""
    captured={};ids=set()
    for record in raw:
        record=copy.deepcopy(record);ident=record.get('id');financial=record.get('programme_reservation_id')
        if not isinstance(ident,str) or ident in ids or not isinstance(financial,str) or financial in captured or type(record.get('cost_nanos')) is not int or record['cost_nanos']<0:
            raise ValueError('invalid or duplicate captured attempt')
        ids.add(ident);captured[financial]=record
    result=[];uncertain=0;seen=set();consistent=True
    for entry in ledger:
        ident=entry.get('id');worst=entry.get('worst');actual=entry.get('actual');state=entry.get('state')
        if not isinstance(ident,str) or ident in seen or type(worst) is not int or worst<0 or state not in ('reserved','sent','settled','released','incident','uncertain') or actual is not None and (type(actual) is not int or actual<0):
            raise ValueError('invalid own-run financial record')
        seen.add(ident);record=captured.pop(ident,None)
        unresolved=state not in ('settled','released') or actual is None
        value=max(worst,actual or 0) if unresolved else actual
        if record is None:
            record={'id':'recovered_'+ident,'programme_reservation_id':ident,'cell_id':entry.get('cell_id'),'status':'error','error_class':'transport_error','cost_nanos':value,'charge_basis':'reserve_bound_uncertain' if unresolved else 'recovered_ledger_charge','latency_ms':0,'recovered':True}
            consistent=False
        elif record.get('cell_id')!=entry.get('cell_id'):raise ValueError('cross-cell financial record')
        elif record['cost_nanos']!=value:
            record['cost_nanos']=max(value,record['cost_nanos']);record['charge_basis']='reserve_bound_uncertain';record['status']='error';consistent=False
        if unresolved:uncertain+=1;record['cost_nanos']=max(value,record['cost_nanos']);record['charge_basis']='reserve_bound_uncertain';record['status']='error'
        result.append(record)
    if captured:raise ValueError('captured attempt missing authoritative reservation')
    return result,{'complete':consistent and uncertain==0,'uncertain_reservations':uncertain,'cost_nanos':sum(r['cost_nanos'] for r in result),'attempts':len(result)}


def cell_accounting(identity,attempts):
    cell='/'.join(map(str,identity));selected=[copy.deepcopy(a) for a in attempts if a.get('cell_id')==cell]
    ids=set();cost=0;out=[]
    for attempt in selected:
        ident=attempt.get('id');value=attempt.get('cost_nanos')
        if not isinstance(ident,str) or ident in ids or type(value) is not int or value<0:raise ValueError('invalid cell attempt accounting')
        ids.add(ident);cost+=value
        out.append({'attempt_id':ident,'status':'answered' if attempt.get('status')=='answered' else 'error','cost_usd':float(decimal.Decimal(value)/1000000000)})
    return {'cost_usd':float(decimal.Decimal(cost)/1000000000),'attempts':out,'raw_cost_nanos':cost}

CONTRACT='rolling-raw-reservation-complete-run-v1'
_HALTS={'programme_admission_refused':'ABORTED_PROGRAMME_ADMISSION',
        'pricing_invalid':'ABORTED_PRICING','authorization_withdrawn':'ABORTED_AUTHORIZATION',
        'source_changed':'ABORTED_SOURCE','attempt_bound_exceeded':'ABORTED_ATTEMPT_BOUND',
        'adapter_failed':'ABORTED_ADAPTER','artifact_write_failed':'ABORTED_ARTIFACT'}
_ID=re.compile('[A-Za-z0-9_.-]{1,160}')
_MODES={'original','automatic_tokenization','stronger_minimization'}
_OUTCOMES={'answered','abstained','blocked','error','refused'}

class RunHalt(RuntimeError):
    def __init__(self,reason):
        if reason not in _HALTS:raise ValueError('unsupported execution halt')
        self.reason=reason
        super().__init__('privacy study execution halted')


def _key(job):
    if not isinstance(job,dict) or not isinstance(job.get('case_id'),str) or not _ID.fullmatch(job['case_id']) or job.get('mode') not in _MODES or type(job.get('repeat')) is not int or job['repeat'] not in (0,1,2):
        raise ValueError('planned cell identity invalid')
    if any(key in job for key in ('expected','expected_origin','label','gold','known_values','preserved_spans')):
        raise ValueError('scoring labels cannot be execution inputs')
    return job['case_id'],job['mode'],job['repeat']


def execute(jobs,dispatch,emit,*,attempts=None):
    """Dispatch an immutable plan; halt fills its tail but cannot create a pass.

    The real caller must persist the plan before dispatch and retain raw attempts
    independently. This function grants no pricing, budget or provider authority.
    """
    if not isinstance(jobs,list) or not jobs or len(jobs)>10000:raise ValueError('planned inventory invalid')
    jobs=copy.deepcopy(jobs)
    keys=[_key(job) for job in jobs]
    if len(set(keys))!=len(keys):raise ValueError('duplicate planned cells')
    halted=None;attempted=0;unexecuted=0;written=0
    for job,identity in zip(jobs,keys):
        if halted:
            row={'outcome':'blocked','origin':'','confidence':0,'in_scope':False,'cost_usd':0,
                 'attempts':[],'error_class':'unexecuted_after_halt','executed':False}
            unexecuted+=1
        else:
            attempted+=1
            try:
                row=dispatch(copy.deepcopy(job))
                if not isinstance(row,dict) or any(key in row and row[key]!=job[key] for key in ('case_id','mode','repeat')) or row.get('outcome') not in _OUTCOMES:
                    raise RunHalt('adapter_failed')
                row=dict(row);row['executed']=True
            except RunHalt as failure:
                halted=failure.reason
                row={'outcome':'error','origin':'','confidence':0,'in_scope':False,'cost_usd':0,
                     'attempts':[],'error_class':halted,'executed':True}
            except Exception:
                halted='adapter_failed'
                row={'outcome':'error','origin':'','confidence':0,'in_scope':False,'cost_usd':0,
                     'attempts':[],'error_class':'adapter_failed','executed':True}
        if attempts is not None:row.update(cell_accounting(identity,attempts()))
        row.update(case_id=identity[0],mode=identity[1],repeat=identity[2])
        if row['outcome']!='answered':row.update(origin='',confidence=0,in_scope=False)
        try:emit(row)
        except Exception:raise RunHalt('artifact_write_failed') from None
        written+=1
    return {'schema_version':1,'execution_contract':CONTRACT,
            'status':_HALTS[halted] if halted else 'COMPLETE','halt_reason':halted,
            'planned_cells':len(jobs),'attempted_cells':attempted,'unexecuted_cells':unexecuted,
            'written_cells':written,'execution_eligible':halted is None,
            'scientific_eligibility':'NOT_ESTABLISHED_BY_EXECUTION_STATUS'}
