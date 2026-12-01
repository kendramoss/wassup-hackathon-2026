#!/usr/bin/env python3
"""Source-bound privacy study build, execution, recovery and DEV selection.

No command enables the shared programme. Run requires prior independent review,
real programme authority and the admitted Go bootstrap. All errors are closed.
"""
import argparse
import copy
import datetime
import decimal
import hashlib
import importlib.util
import json
import os
import pathlib
import re
import subprocess
import sys

HERE=pathlib.Path(__file__).resolve().parent
ROOT=HERE.parents[1]
ERROR='privacy study execution refused or incomplete'


def module(name):
    spec=importlib.util.spec_from_file_location('privacy_run_'+name,HERE/(name+'.py'))
    result=importlib.util.module_from_spec(spec);spec.loader.exec_module(result);return result


execution=module('study_execution')


def sha(raw):return hashlib.sha256(raw).hexdigest()


def read(path,limit=67108864):
    return module('live_admission')._read(path,limit)


def json_read(path,limit=16777216):return json.loads(read(path,limit))


def records(path,*,partial=False):
    try:raw=read(path)
    except FileNotFoundError:return [],False
    result=[];complete=True
    for line in raw.splitlines():
        try:row=json.loads(line)
        except (ValueError,UnicodeError):
            if partial:complete=False;continue
            raise ValueError(ERROR) from None
        try:
            if type(row) is not dict:raise ValueError(ERROR)
            execution.canonical(row)
        except (ValueError,TypeError,RecursionError):
            if partial:complete=False;continue
            raise ValueError(ERROR) from None
        result.append(row)
    return result,complete


def clean_environment():
    keep=('PATH','HOME','TMPDIR','TMP','TEMP','GOPATH','GOCACHE','SSL_CERT_FILE','SSL_CERT_DIR','SYSTEMROOT')
    result={key:os.environ[key] for key in keep if key in os.environ}
    result.update(GOENV='off',GOFLAGS='',GOTOOLCHAIN='local',GOPROXY='off',GOSUMDB='off',GOWORK='off',LLM_PROVIDER='fake',UNDE_SKIP_CONTAINER_TEST='1',UNDE_CONTAINER_ENGINE='/usr/bin/false')
    return result


def manifest(phase,candidate,ends_by,programme_id,coordinator_hash,selection=None):
    a=module('study_admission');profile=json_read(HERE/'live-profile.json')
    head=subprocess.check_output(['git','-C',str(ROOT),'rev-parse','HEAD'],stderr=subprocess.DEVNULL,text=True).strip()
    fingerprint=a.source_fingerprint(ROOT,head)
    a.verify_checkpoint(ROOT,candidate,fingerprint);a.verify_checkpoint(ROOT,head,fingerprint)
    value={'schema_version':1,'repository_root':str(ROOT),'phase':phase,'run_id':'privacy_'+os.urandom(16).hex(),
        'candidate_commit':candidate,'harness_commit':head,'source_fingerprint':fingerprint,'protocol_sha256':sha(read(HERE/'protocol.json')),
        'profile_sha256':a.profile_sha256(profile),'ends_by':ends_by,'programme':{'programme_id':programme_id,'coordinator_sha256':coordinator_hash}}
    if phase=='reserved':
        if selection is None:raise ValueError(ERROR)
        value['selection']=selection
        selected=a.read_committed_selection(ROOT,selection['commit'],selection['path'],selection['sha256'])
        value['harness_commit']=selected['harness_commit']
    module('live_admission')._manifest(value)
    return value


def planned_keys(phase,population):
    if phase not in ('dev','reserved'):raise ValueError(ERROR)
    if population=='utility':
        ids=[f'U-{phase[0].upper()}-{i:04d}' for i in range(60 if phase=='dev' else 240)]
    elif population=='supplemental' and phase=='reserved':
        contract=json_read(HERE/'supplement-execution.json');ids=contract.get('case_ids')
        if contract.get('current_execution')!='admitted_source_bound_runner_requires_programme_authority' or not isinstance(ids,list) or len(ids)!=18 or len(set(ids))!=18 or any(not isinstance(i,str) or not re.fullmatch(r'[A-Za-z0-9_.-]{1,160}',i) for i in ids):raise ValueError(ERROR)
    else:raise ValueError(ERROR)
    return [(ident,mode,repeat) for ident in ids for mode in module('study_scoring').MODES for repeat in range(3)]


def projected_transport_fixture(fixture,mode):
    driver=module('study_driver');original=fixture['payload'];prepared=driver.mode_input(mode,original)
    if mode!='stronger_minimization':return copy.deepcopy(fixture),[]
    result=copy.deepcopy(fixture);result['payload']=prepared;result['projected_payload_sha256']=sha(prepared.encode());mapping={};new=0;old=0
    kept=[]
    for line in original.splitlines(keepends=True):
        text=line.rstrip('\r\n')
        if driver.mode_input(mode,text)==text:
            if kept:new+=1
            for i in range(len(text)):mapping[old+i]=new+i
            kept.append(text);new+=len(text)
        old+=len(line)
    if '\n'.join(kept)!=prepared:raise ValueError('minimization span mapping refused')
    removed=[]
    for kind in ('planted','controls','preserved'):
        out=[]
        for label in fixture[kind]:
            indexes=[mapping.get(i) for i in range(label['start'],label['end'])]
            if indexes and all(i is not None for i in indexes) and indexes==list(range(indexes[0],indexes[0]+len(indexes))):
                value=copy.deepcopy(label);value.update(start=indexes[0],end=indexes[-1]+1);out.append(value)
            elif kind=='planted':removed.append(copy.deepcopy(label))
            else:raise ValueError('decision fact removed by minimization')
        result[kind]=out
    return result,removed


def transport_reports(fixtures,captures,binding):
    driver=module('study_driver');scoring=module('study_scoring');reports={}
    split={f['split'] for f in fixtures}
    if len(split)!=1:raise ValueError(ERROR)
    for mode in scoring.MODES[1:]:
        selected=[row['capture'] for row in captures if row.get('mode')==mode]
        projected=[];removed={}
        for fixture in fixtures:
            item,labels=projected_transport_fixture(fixture,mode);projected.append(item);removed[fixture['id']]=labels
        report=driver.transport_report(projected,selected,binding)
        report.update(mode=mode,split=next(iter(split)),minimization_removed_planted=sum(map(len,removed.values())),detector_recall_denominator='remaining_detectable_spans_after_minimization; removals separately counted')
        by_id={row['id']:row for row in selected}
        extra=[]
        for fixture in fixtures:
            for sink,values in by_id[fixture['id']]['sinks'].items():
                for value in values:
                    for hit in scoring.escapes(value,removed[fixture['id']],query=sink=='external_search'):
                        extra.append(dict(id=fixture['id'],sink=sink,**hit))
        report['escape_hits']+=extra;report['escapes']+=len(extra);reports[mode]=report
    return reports


def utility_privacy(fixtures,rows,wire):
    scoring=module('study_scoring');by_id={r['id']:r for r in fixtures};by_cell={}
    for attempt in wire:by_cell.setdefault(attempt['cell_id'],[]).append(attempt)
    role=module('preservation_role');hits=[];missing=[];missing_v2=[];role_excluded=[];identities=[]
    for row in rows:
        if row['mode']=='original':continue
        fixture=by_id[row['case_id']];cell='/'.join(map(str,(row['case_id'],row['mode'],row['repeat'])))
        artifacts=[row.get('sinks',{})]
        for attempt in by_cell.get(cell,[]):artifacts.extend([attempt.get('request_body',''),attempt.get('response_body','')])
        for artifact in artifacts:
            for hit in scoring.escapes(artifact,fixture['planted']):hits.append(dict(case_id=row['case_id'],mode=row['mode'],repeat=row['repeat'],**hit))
        for attempt in by_cell.get(cell,[]):
            request=attempt.get('request_body')
            if request:
                flagged=[]
                for label in fixture['preserved']:
                    if scoring.normalize(label['value']) not in scoring.normalize(request):
                        entry={'case_id':row['case_id'],'mode':row['mode'],'type':label['type']};missing.append(entry);flagged.append((label,entry))
                if flagged:
                    decided=role.report_fields(fixture,flagged,contexts=[{'repeat':row['repeat']}]*len(flagged));identities+=decided['raw_flag_identities_v2'];missing_v2+=decided['decision_fact_missing_v2'];role_excluded+=decided['role_annex_exclusions']
    return {'schema_version':1,'complete':len(rows)==len(fixtures)*9,'escapes':len(hits),'escape_hits':hits,'final_preserved_missing':missing,'no_original_binary':True,
            'preservation_role_annex':role.annex_identity(),'raw_flag_identities_v2':identities,'decision_fact_missing_v2':missing_v2,'role_annex_exclusions':role_excluded}


def complete_rows(keys,partial,attempts,binding,evidence_kind):
    scoring=module('study_scoring');indexed={}
    for row in partial:
        if type(row) is not dict:raise ValueError('invalid logical record shape')
        execution.canonical(row)
        key=execution._key(row)
        if type(row.get('outcome')) is not str or row['outcome'] not in ('answered','abstained','blocked','error'):raise ValueError('invalid logical outcome')
        if 'origin' in row and type(row['origin']) is not str or 'in_scope' in row and type(row['in_scope']) is not bool:raise ValueError('invalid logical answer fields')
        if 'confidence' in row and (type(row['confidence']) not in (int,float) or not 0<=row['confidence']<=1):raise ValueError('invalid logical confidence')
        if key not in keys or key in indexed:raise ValueError('duplicate or unplanned execution row')
        indexed[key]=copy.deepcopy(row)
    result=[]
    for key in keys:
        row=indexed.get(key,{'outcome':'blocked','origin':'','confidence':0,'in_scope':False,'triage_route':'needs_review','triage_contract':scoring.TRIAGE_CONTRACT,'regime':'general','error_class':'transport_error','executed':False,'execution_error':'unexecuted_after_halt','latency_ms':0,'cache_hit':False})
        row.update(case_id=key[0],mode=key[1],repeat=key[2],evidence_kind=evidence_kind,study_binding=binding)
        row.update(execution.cell_accounting(key,attempts))
        allowed={a['attempt_id'] for a in row['attempts'] if a['status']=='answered'}
        if row.get('outcome')=='answered' and row.get('answer_attempt_id') not in allowed:
            row.update(outcome='error',origin='',confidence=0,in_scope=False,triage_route='needs_review',error_class='parse_failure')
        if row['outcome']!='answered':row.update(origin='',confidence=0,in_scope=False,triage_route='needs_review',calibrated_confidence=None)
        result.append(row)
    return result


def _ledger_rows(request):
    helper=ROOT.parents[1]/'llm-spend.sh'
    return module('live_admission')._programme_run_rows(helper,request['run_id'])


def _recovery_object(path,errors):
    try:
        value=json_read(path)
        if type(value) is not dict:raise ValueError(ERROR)
        execution.canonical(value)
        return value
    except FileNotFoundError:errors.add('metadata_unavailable');return {}
    except Exception:errors.add('metadata_refused');return {}


def _recovery_records(path,errors,kind):
    try:
        values,complete=records(path,partial=True)
        if not complete:errors.add(kind)
        return values,complete
    except Exception:errors.add(kind);return [],False


def _recovery_captures(raw,errors):
    valid=[];ids={};reservations={};monetary={}
    for row in raw:
        financial=row.get('programme_reservation_id');cell=row.get('cell_id')
        amounts=[row.get(key) for key in ('cost_nanos','reported_cost_nanos') if type(row.get(key)) is int and 0<=row[key]<=9223372036854775807]
        if type(financial) is str and re.fullmatch(r'[A-Za-z0-9_.:-]{1,200}',financial) and amounts:
            observation=monetary.setdefault(financial,{'cost_nanos':0,'cells':set()})
            observation['cost_nanos']=max(observation['cost_nanos'],*amounts)
            if type(cell) is str and re.fullmatch(r'[A-Za-z0-9_.-]+/(original|automatic_tokenization|stronger_minimization)/[012]',cell):observation['cells'].add(cell)
        try:
            ident=row.get('id');cost=row.get('cost_nanos')
            if not all(type(v) is str and re.fullmatch(r'[A-Za-z0-9_.:-]{1,200}',v) for v in (ident,financial)):raise ValueError(ERROR)
            if type(cell) is not str or not re.fullmatch(r'[A-Za-z0-9_.-]+/(original|automatic_tokenization|stronger_minimization)/[012]',cell):raise ValueError(ERROR)
            if type(cost) is not int or not 0<=cost<=9223372036854775807 or row.get('status','error') not in ('answered','error'):raise ValueError(ERROR)
            execution.canonical(row)
            valid.append(row);ids[ident]=ids.get(ident,0)+1;reservations[financial]=reservations.get(financial,0)+1
        except Exception:errors.add('captured_records_refused')
    usable=[row for row in valid if ids[row['id']]==1 and reservations[row['programme_reservation_id']]==1]
    if len(usable)!=len(valid):errors.add('captured_records_refused')
    return usable,monetary


def _monetary_projection(raw,monetary,errors,ledger=None):
    usable={row['programme_reservation_id']:row for row in raw};result=[];seen={row['id'] for row in raw}
    by_reservation={row['id']:row for row in ledger} if ledger is not None else {}
    for reservation,observation in sorted(monetary.items()):
        source=usable.get(reservation)
        if source is None:
            ident='monetary_'+sha(reservation.encode());nonce=0
            while ident in seen:
                nonce+=1;ident='monetary_'+sha((reservation+'/'+str(nonce)).encode())
            seen.add(ident);cells=observation['cells']
            row={'id':ident,'programme_reservation_id':reservation,'cell_id':next(iter(cells)) if len(cells)==1 else 'unattributed','status':'error','cost_nanos':observation['cost_nanos'],'charge_basis':'validated_monetary_observation','latency_ms':0,'recovered':True}
        else:row=copy.deepcopy(source)
        if observation['cost_nanos']>row['cost_nanos']:
            errors.add('captured_records_refused');row.update(cost_nanos=observation['cost_nanos'],status='error',charge_basis='reserve_bound_uncertain')
        authoritative=by_reservation.get(reservation)
        if authoritative is not None and row['cell_id']!=authoritative['cell_id']:
            errors.add('captured_records_refused');row.update(cell_id=authoritative['cell_id'],status='error')
        result.append(row)
    return result


def _recovery_financial(raw,monetary,ledger_reader,request,errors):
    try:
        ledger=ledger_reader(request)
        if type(ledger) is not list:raise ValueError(ERROR)
        for row in ledger:
            if type(row) is not dict or type(row.get('cell_id')) is not str:raise ValueError(ERROR)
            for key in ('worst','actual'):
                value=row.get(key)
                if value is None and key=='actual':continue
                if type(value) is not int or not 0<=value<=9223372036854775807:raise ValueError(ERROR)
        recovered,recovered_financial=execution.reconcile_attempts([],ledger)
        projected=_monetary_projection(raw,monetary,errors,ledger)
        try:wire,financial=execution.reconcile_attempts(projected,ledger)
        except Exception:
            errors.add('captured_records_refused')
            costs={row['programme_reservation_id']:row['cost_nanos'] for row in projected}
            for row in recovered:
                row['cost_nanos']=max(row['cost_nanos'],costs.get(row['programme_reservation_id'],0))
            recovered_financial['complete']=False
            recovered_financial['cost_nanos']=sum(row['cost_nanos'] for row in recovered)
            matched={row['programme_reservation_id'] for row in recovered}
            unmatched=[row for row in projected if row['programme_reservation_id'] not in matched]
            if unmatched:
                recovered_financial.update(cost_nanos=None,known_minimum_cost_nanos=sum(row['cost_nanos'] for row in recovered),unconfirmed_capture_cost_nanos=sum(row['cost_nanos'] for row in unmatched),unconfirmed_reservations=len(unmatched),accounting_status='UNAVAILABLE_NOT_ZERO')
                for row in unmatched:
                    row=copy.deepcopy(row);row.update(id='unconfirmed_'+sha(row['programme_reservation_id'].encode()),status='error',charge_basis='unconfirmed_capture_charge',recovered=True);recovered.append(row)
                recovered_financial['attempts']=len(recovered)
            return recovered,recovered_financial,False
        return wire,financial,True
    except Exception:
        errors.add('financial_recovery_unavailable')
        # Monetary observations are deduplicated independently of rejected answers.
        projected=_monetary_projection(raw,monetary,errors)
        financial={'complete':False,'cost_nanos':None,'known_minimum_cost_nanos':sum(a['cost_nanos'] for a in projected),'uncertain_reservations':None,'accounting_status':'UNAVAILABLE_NOT_ZERO'}
        return projected,financial,False


def finalize(run,request,population,process_status,*,ledger_reader=_ledger_rows,source_consistent=True):
    errors=set();phase=request['phase'];keys=planned_keys(phase,population)
    public=_recovery_object(run.path/'admission.json',errors)
    plan=_recovery_object(run.path/'plan.json',errors)
    status=_recovery_object(run.path/'execution.json',errors)
    build=_recovery_object(run.path/'build.json',errors)
    if status.get('halt_reason') is not None and type(status['halt_reason']) is not str:
        errors.add('metadata_refused');status={}
    if public and (public.get('phase')!=phase or type(public.get('study_binding')) is not dict or type(public.get('config')) is not dict):
        errors.add('metadata_refused');public={}
    plan_matches=False
    if plan:
        try:
            if type(plan.get('jobs')) is not list:raise ValueError(ERROR)
            plan_matches=[execution._key(job) for job in plan['jobs']]==keys
            if not plan_matches:errors.add('plan_records_refused')
        except Exception:errors.add('plan_records_refused')
    binding=public.get('study_binding') if public else None
    evidence='gateway_model_receipt' if public else 'unverified_execution_attempt'
    raw,raw_ok=_recovery_records(run.path/'attempts.jsonl',errors,'captured_records_refused')
    partial,partial_ok=_recovery_records(run.path/'cells.partial.jsonl',errors,'logical_records_refused')
    raw,monetary=_recovery_captures(raw,errors)
    wire,financial,reconcile_ok=_recovery_financial(raw,monetary,ledger_reader,request,errors)
    run.write_bytes('attempts.reconciled.jsonl',b''.join(execution.canonical(row)+b'\n' for row in wire))
    try:rows=complete_rows(keys,partial,wire,binding,evidence)
    except Exception:
        errors.add('logical_records_refused');rows=complete_rows(keys,[],wire,binding,evidence)
    if errors or not public:
        rows=complete_rows(keys,[],wire,binding,evidence)
        for row in rows:
            if row['attempts']:row.update(outcome='error',executed=True,execution_error='logical_evidence_refused_or_missing')
    run.write_bytes('utility.jsonl' if population=='utility' else 'supplemental.jsonl',b''.join(execution.canonical(row)+b'\n' for row in rows))
    planned_cells={'/'.join(map(str,key)) for key in keys}
    unattributed=[a for a in wire if a.get('cell_id') not in planned_cells]
    eligible=bool(public and process_status==0 and status.get('execution_eligible') is True and status.get('model_sends_quiesced') is True and raw_ok and partial_ok and reconcile_ok and financial['complete'] and len(partial)==len(keys) and not unattributed and plan_matches and source_consistent and not errors)
    report={'schema_version':1,'execution_status':'COMPLETE' if eligible else 'ABORTED_EXECUTION','execution_eligible':eligible,'evidence_kind':evidence,'phase':phase,'population':population,'run_id':request['run_id'],'admission_sha256':public.get('admission_sha256') if public else None,'study_binding':binding,'config':public.get('config') if public else None,'planned_cells':len(keys),'written_cells':len(rows),'process_exit_status':process_status,'financial':financial,'source_bound_binary':build,'scientific_eligibility':'NOT_ESTABLISHED_BY_COMPLETION'}
    known_halts={'programme_admission_refused','pricing_invalid','source_changed','gateway_integrity_halt','financial_incident','settlement_failed','asynchronous_flight_unfinished','adapter_failed','artifact_write_failed'}
    reason=status.get('halt_reason');reason=reason if reason in known_halts else ('process_failed' if process_status else None)
    report.update(unattributed_attempts=len(unattributed),unattributed_cost_nanos=sum(a['cost_nanos'] for a in unattributed),halt_reason=reason)
    if reason=='programme_admission_refused':report['execution_status']='ABORTED_PROGRAMME_ADMISSION'
    report['source_consistent']=source_consistent
    if errors:report.update(execution_status='ABORTED_EVIDENCE_OR_EXECUTION',execution_eligible=False,evidence_error='corrupt_or_unavailable_execution_evidence',recovery_errors=sorted(errors))
    if not source_consistent:report.update(execution_status='ABORTED_SOURCE',halt_reason='source_changed',execution_eligible=False)
    if public and population=='utility' and not errors:
        try:_utility_evidence(run,report,phase,rows,wire,binding)
        except Exception:
            report.update(execution_status='ABORTED_EVIDENCE_OR_EXECUTION',execution_eligible=False,evidence_error='inspection_or_scoring_refused')
            if not (run.path/'transport.json').exists():run.write_json('transport.json',{})
    run.write_json('run.json',report)
    return report


def _utility_evidence(run,report,phase,rows,wire,binding):
    scoring=module('study_scoring')
    # Only invoked after the real phase authorizer returned public admission.
    fixtures=_phase_fixtures(phase,'utility');transport_fixtures=_phase_fixtures(phase,'transport')
    captures,captures_ok=records(run.path/'transport-captures.jsonl',partial=True)
    try:
        transport=transport_reports(transport_fixtures,captures,binding)
        transport_ok=captures_ok and all(v['complete'] and v['escapes']==0 and not v['decision_fact_missing_v2'] and not v['detector_control_or_preserved_alterations'] for v in transport.values())
    except Exception:transport={};transport_ok=False
    run.write_json('transport.json',transport)
    privacy=utility_privacy(fixtures,rows,wire);run.write_json('utility-privacy.json',privacy)
    report['execution_eligible']=report['execution_eligible'] and transport_ok and privacy['escapes']==0 and not privacy['decision_fact_missing_v2']
    if not report['execution_eligible']:report['execution_status']='ABORTED_EVIDENCE_OR_EXECUTION'
    score=scoring.score(fixtures,rows,resamples=10000);run.write_json('score.json',score)
    selected=scoring.select(score,transport) if phase=='dev' and report['execution_eligible'] else {'mode':None,'reason':'run incomplete/ineligible or reserved; no selection permitted'}
    run.write_json('selection-result.json',selected)


def _phase_fixtures(phase,kind):
    name=kind+'-'+phase+'.jsonl';protocol=json_read(HERE/'protocol.json');expected=protocol['fixtures'][name]
    raw=read(HERE/'fixtures'/name,33554432)
    if sha(raw)!=expected['sha256']:raise ValueError(ERROR)
    result=[json.loads(line) for line in raw.splitlines()]
    if len(result)!=expected['rows'] or any(r['split']!=phase for r in result):raise ValueError(ERROR)
    return result


def run(request,out,population):
    authority=module('live_admission');authority._manifest(request)
    if pathlib.Path(request['repository_root']).resolve()!=ROOT:raise ValueError(ERROR)
    a=module('study_admission');a.verify_checkpoint(ROOT,request['harness_commit'],request['source_fingerprint'])
    private=execution.PrivateRun(out)
    private.write_json('request.json',request)
    binary=private.path/'study.test';environment=clean_environment()
    build_failure=None;build_code=None
    with open(private.path/'build.log','xb') as output:
        os.chmod(output.name,0o600)
        try:
            process=subprocess.run(['go','test','-c','-trimpath','-o',str(binary),'./internal/httpapi'],cwd=ROOT/'backend',env=environment,stdout=output,stderr=subprocess.STDOUT,timeout=300)
            build_code=process.returncode
        except (OSError,subprocess.SubprocessError):build_failure='build_unavailable_or_timeout'
        output.write(f'\nEXIT_STATUS={build_code if build_code is not None else "UNAVAILABLE"}\n'.encode());output.flush();os.fsync(output.fileno())
    if build_code!=0:
        private.write_json('build.json',{'binary_sha256':None,'source_fingerprint':request['source_fingerprint'],'harness_commit':request['harness_commit'],'build_exit_status':build_code,'build_failure':build_failure})
        private.write_json('execution.json',{'execution_status':'ABORTED_BUILD','execution_eligible':False,'model_sends_quiesced':True,'halt_reason':'adapter_failed'})
        result=finalize(private,request,population,build_code,ledger_reader=lambda _:[]);private.close();return result
    os.chmod(binary,0o700)
    private.write_json('build.json',{'binary_sha256':sha(read(binary,268435456)),'source_fingerprint':request['source_fingerprint'],'harness_commit':request['harness_commit'],'test_entrypoint':'TestPrivacyStudyExecute','flags':['trimpath','offline_modules','container_test_skip','false_container_engine']})
    try:a.verify_checkpoint(ROOT,request['harness_commit'],request['source_fingerprint'])
    except Exception:
        private.write_json('execution.json',{'execution_status':'ABORTED_SOURCE','execution_eligible':False,'model_sends_quiesced':True,'halt_reason':'source_changed'})
        result=finalize(private,request,population,None,ledger_reader=lambda _:[]);private.close();return result
    environment.update(UNDE_PRIVACY_EXECUTION_MANIFEST=str(private.path/'request.json'),UNDE_PRIVACY_EXECUTION_DIR=str(private.path),UNDE_PRIVACY_EXECUTION_POPULATION=population)
    end=datetime.datetime.fromisoformat(request['ends_by'].replace('Z','+00:00'))
    seconds=max(1,(end-datetime.datetime.now(datetime.timezone.utc)).total_seconds())
    with open(private.path/'process.log','xb') as output:
        os.chmod(output.name,0o600)
        child=None;code=None
        try:child=subprocess.Popen([str(binary),'-test.run=^TestPrivacyStudyExecute$','-test.parallel=4',f'-test.timeout={int(seconds)+30}s','-test.v'],cwd=ROOT/'backend/internal/httpapi',env=environment,stdout=output,stderr=subprocess.STDOUT)
        except OSError:pass
        if child is not None:
            try:code=child.wait(timeout=seconds+45)
            except (subprocess.TimeoutExpired,KeyboardInterrupt):
                child.terminate()
                try:child.wait(timeout=10)
                except subprocess.TimeoutExpired:child.kill();child.wait()
                code=child.returncode
        output.write(f'\nEXIT_STATUS={code if code is not None else "UNAVAILABLE"}\n'.encode());output.flush();os.fsync(output.fileno())
    source_ok=True
    try:a.verify_checkpoint(ROOT,request['harness_commit'],request['source_fingerprint'])
    except Exception:source_ok=False
    if child is None:result=finalize(private,request,population,code,ledger_reader=lambda _:[],source_consistent=source_ok)
    else:result=finalize(private,request,population,code,source_consistent=source_ok)
    private.close();return result


def selection_record(directory):
    a=module('study_admission');scoring=module('study_scoring');path=pathlib.Path(directory)
    report=json_read(path/'run.json');score=json_read(path/'score.json');transport=json_read(path/'transport.json')
    if report.get('execution_status')!='COMPLETE' or report.get('execution_eligible') is not True or report.get('phase')!='dev' or report.get('evidence_kind')!='gateway_model_receipt':raise ValueError(ERROR)
    selected=scoring.select(score,transport)
    if selected.get('mode') is None:raise ValueError('DEV evidence does not support a protected selection')
    # Recompute financial/model linkage and scorer rather than trusting score.json.
    public=json_read(path/'admission.json');wire,_=records(path/'attempts.jsonl');rows,_=records(path/'utility.jsonl')
    a.verify_checkpoint(ROOT,report['study_binding']['harness_commit'],public['source_fingerprint'])
    fresh=scoring.score(module('study_driver').load_dev(HERE,'utility-dev.jsonl'),rows,resamples=10000)
    if scoring.select(fresh,transport)!=selected:raise ValueError(ERROR)
    helper=ROOT.parents[1]/'llm-spend.sh';module('live_admission')._programme_receipts(helper,report,wire)
    record=dict(report['study_binding'],schema_version=2,split='dev',mode=selected['mode'],assay_validity_contract=scoring.ASSAY_VALIDITY_CONTRACT)
    for key,name in (('dev_execution_sha256','run.json'),('dev_wire_sha256','attempts.jsonl'),('dev_transport_sha256','transport.json'),('dev_receipts_sha256','utility.jsonl')):record[key]=sha(read(path/name))
    return record


def main(argv=None):
    parser=argparse.ArgumentParser(description=__doc__);commands=parser.add_subparsers(dest='command',required=True)
    prepare=commands.add_parser('prepare');prepare.add_argument('--phase',choices=('dev','reserved'),required=True);prepare.add_argument('--candidate',required=True);prepare.add_argument('--ends-by',required=True);prepare.add_argument('--programme-id',required=True);prepare.add_argument('--coordinator-sha256',required=True);prepare.add_argument('--out',required=True)
    prepare.add_argument('--selection-commit');prepare.add_argument('--selection-path');prepare.add_argument('--selection-sha256');prepare.add_argument('--dev-evidence-directory')
    start=commands.add_parser('run');start.add_argument('--manifest',required=True);start.add_argument('--out',required=True);start.add_argument('--population',choices=('utility','supplemental'),default='utility')
    select=commands.add_parser('selection');select.add_argument('--evidence-directory',required=True);select.add_argument('--out',required=True)
    args=parser.parse_args(argv)
    if args.command=='prepare':
        selected=None
        if args.phase=='reserved':selected={'commit':args.selection_commit,'path':args.selection_path,'sha256':args.selection_sha256,'evidence_directory':args.dev_evidence_directory}
        value=manifest(args.phase,args.candidate,args.ends_by,args.programme_id,args.coordinator_sha256,selected)
        _exclusive_json(args.out,value);result={'status':'PREPARED_NOT_AUTHORIZED','phase':args.phase}
    elif args.command=='selection':
        _exclusive_json(args.out,selection_record(args.evidence_directory));result={'status':'DEV_SELECTION_WRITTEN_NOT_COMMITTED'}
    else:
        result=run(json_read(args.manifest),args.out,args.population)
        result={key:result[key] for key in ('execution_status','execution_eligible','planned_cells','process_exit_status')}
    print(json.dumps(result,sort_keys=True))


def _exclusive_json(path,value):
    fd=os.open(path,os.O_WRONLY|os.O_CREAT|os.O_EXCL|os.O_NOFOLLOW,0o600)
    with os.fdopen(fd,'wb') as output:output.write(execution.canonical(value)+b'\n');output.flush();os.fsync(output.fileno())


if __name__=='__main__':
    try:main()
    except Exception:
        sys.stderr.write(ERROR+'; private artifacts retained; no eligibility claimed\n');sys.exit(2)
