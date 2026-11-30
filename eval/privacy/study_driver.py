#!/usr/bin/env python3
"""Offline study tooling and a verified live-admission facade; dispatch is separate."""
import argparse
import decimal
import hashlib
import importlib.util
import json
import os
import pathlib
import re
import subprocess
import sys
import tempfile

HERE=pathlib.Path(__file__).resolve().parent
_spec=importlib.util.spec_from_file_location('privacy_scoring',HERE/'study_scoring.py')
_scoring=importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(_scoring)
_admission_spec=importlib.util.spec_from_file_location('privacy_admission',HERE/'study_admission.py')
_admission=importlib.util.module_from_spec(_admission_spec)
_admission_spec.loader.exec_module(_admission)
_role_spec=importlib.util.spec_from_file_location('privacy_preservation_role',HERE/'preservation_role.py')
_role=importlib.util.module_from_spec(_role_spec)
_role_spec.loader.exec_module(_role)
MODES=_scoring.MODES


def digest(raw):
    return hashlib.sha256(raw).hexdigest()


def load_dev(root,name):
    if name not in ('transport-dev.jsonl','utility-dev.jsonl'):
        raise ValueError('development fixture reader refuses reserved or unknown paths')
    root=pathlib.Path(root)
    protocol=json.loads((root/'protocol.json').read_text())
    expected=protocol['fixtures'][name]
    raw=(root/'fixtures'/name).read_bytes()
    if digest(raw)!=expected['sha256']:
        raise ValueError('frozen development fixture hash mismatch')
    rows=[json.loads(line) for line in raw.splitlines()]
    if len(rows)!=expected['rows']:
        raise ValueError('frozen development fixture count mismatch')
    ids=set()
    for row in rows:
        if row['split']!='dev' or row['id'] in ids or digest(row['payload'].encode())!=row['payload_sha256']:
            raise ValueError('invalid frozen development fixture')
        ids.add(row['id'])
    return rows


def authorize_live(config):
    return _admission.authorize_live(config)


def mode_input(mode,text):
    if mode not in MODES:
        raise ValueError('unknown study mode')
    if mode!='stronger_minimization':
        return text
    # This is a closed field/value grammar, NOT an absence-of-process-keywords
    # test. Unknown or mixed prose stays intact for the normal privacy compiler.
    email=r'[A-Za-z0-9.!#$%&\'*+/=?^_`{|}~-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)+'
    name=r'[A-Z][A-Za-z\'’-]*(?: [A-Z][A-Za-z\'’-]*){1,3}'
    def nondecision(line):
        match=re.fullmatch(r'\s*([A-Za-z -]+):\s*(.*?)\s*',line)
        if not match:
            return False
        label=' '.join(match[1].casefold().split());value=match[2]
        if label in ('email','e-mail'):
            return re.fullmatch(email,value) is not None
        if label in ('phone','telephone'):
            return re.fullmatch(r'\+?[0-9 ()\-.]{7,30}',value) is not None and len(re.sub(r'\D','',value))>=7
        if label in ('contact','author','document author','signed'):
            return re.fullmatch(name+r' <'+email+r'>',value) is not None
        if label in ('address','company address'):
            return re.fullmatch(r'[0-9]{1,6} (?:[A-Za-z\'’-]+ ){1,5}(?:Street|St|Road|Rd|Lane|Ln|Avenue|Ave|Drive|Dr|Court|Ct)\.?',value) is not None
        if label=='mime type':
            return value in ('application/pdf','image/png','image/jpeg','image/webp')
        return False
    return '\n'.join(line for line in text.splitlines() if not nondecision(line))


def run_offline(fixtures,runner):
    result=[]
    for fixture in sorted(fixtures,key=lambda r:r['id']):
        if fixture['split']!='dev':
            raise ValueError('offline runner is development-only')
        for mode in MODES:
            for repeat in range(3):
                job={'case_id':fixture['id'],'mode':mode,'repeat':repeat,
                     'payload':mode_input(mode,fixture['payload']),'payload_sha256':fixture['payload_sha256']}
                try:
                    row=dict(runner(job))
                except Exception:
                    row={'outcome':'error','origin':'','confidence':0,'in_scope':False,'latency_ms':0,'cost_usd':0,
                         'attempts':[{'status':'error','cost_usd':0}],'error_class':'offline_runner_error'}
                row.update(case_id=fixture['id'],mode=mode,repeat=repeat,evidence_kind='offline_fake_not_model_accuracy')
                result.append(row)
    return result


def validate_selection(record,protocol_hash,alias_hash):
    if record.get('schema_version')!=2 or record.get('split')!='dev' or record.get('mode') not in MODES[1:]:
        raise ValueError('invalid development selection')
    if record.get('assay_validity_contract')!=_scoring.ASSAY_VALIDITY_CONTRACT:
        raise ValueError('invalid development selection')
    for key in ('candidate_commit','harness_commit','committed_selection'):
        if not re.fullmatch('[0-9a-f]{40}',record.get(key,'')):
            raise ValueError('selection must be committed and bind exact code')
    for key in ('protocol_sha256','alias_sha256','dev_receipts_sha256','config_sha256'):
        if not re.fullmatch('[0-9a-f]{64}',record.get(key,'')):
            raise ValueError('selection hash missing')
    if record['protocol_sha256']!=protocol_hash or record['alias_sha256']!=alias_hash:
        raise ValueError('selection/protocol/alias mismatch')


def verify_supplement(root,directory):
    root,directory=pathlib.Path(root).resolve(),pathlib.Path(directory)
    entries={}
    for line in (directory/'FREEZE.sha256').read_text().splitlines():
        parts=line.split()
        if len(parts)!=2 or parts[1] not in ('cases.jsonl','manifest.json') or parts[1] in entries or not re.fullmatch('[0-9a-f]{64}',parts[0]):
            raise ValueError('invalid supplemental freeze inventory')
        entries[parts[1]]=parts[0]
    if set(entries)!={'cases.jsonl','manifest.json'}:
        raise ValueError('incomplete supplemental freeze')
    for name,expected in entries.items():
        if digest((directory/name).read_bytes())!=expected:
            raise ValueError('supplemental freeze hash mismatch')
    manifest=json.loads((directory/'manifest.json').read_text())
    raw=(directory/'cases.jsonl').read_bytes()
    rows=[json.loads(line) for line in raw.splitlines()]
    if manifest['status']!='frozen_before_scoring' or manifest['model_calls']!=0 or digest(raw)!=manifest['fixtures_sha256'] or len(rows)!=manifest['selected_cases']:
        raise ValueError('supplemental manifest mismatch')
    for item in manifest['sources']:
        p=(root/item['path']).resolve()
        if not p.is_relative_to(root) or digest(p.read_bytes())!=item['sha256']:
            raise ValueError('supplemental source mismatch')
    return manifest


def validate_code_binding(record):
    if record.get('dirty') is not False:
        raise ValueError('study requires a clean committed checkout')
    for field in ('candidate_commit','harness_commit'):
        if not re.fullmatch('[0-9a-f]{40}',record.get(field,'')):
            raise ValueError('exact code commit missing')


def code_binding(root,candidate):
    def git(*args):
        return subprocess.check_output(['git','-C',str(root),*args],stderr=subprocess.DEVNULL,text=True).strip()
    result={'dirty':bool(git('status','--porcelain')),'candidate_commit':candidate,'harness_commit':git('rev-parse','HEAD')}
    validate_code_binding(result)
    verify_supplement(root,HERE/'supplemental-v1')
    if subprocess.run(['git','-C',str(root),'merge-base','--is-ancestor',candidate,result['harness_commit']],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL).returncode:
        raise ValueError('candidate is not an ancestor of harness')
    paths=['eval/privacy/protocol.json','eval/privacy/sources.json','eval/privacy/FREEZE.sha256',
           'eval/privacy/preservation-role-annex-v2.json','eval/privacy/preservation_role.py',
           'eval/privacy/study_scoring.py','eval/privacy/study_driver.py',
           'eval/privacy/supplemental-v1/manifest.json','eval/privacy/supplemental-v1/cases.jsonl',
           'backend/internal/httpapi/privacy_study_test.go','backend/internal/httpapi/privacy_study_capture_test.go',
           'backend/internal/httpapi/privacy_study_triage_test.go','backend/internal/triage/triage.go','backend/internal/config/config.go']
    config={'modes':list(MODES),'repeats':3,'bootstrap_resamples':10000,'triage_contract':_scoring.TRIAGE_CONTRACT,
            'stronger_policy':'closed_nondecision_values_v1','live_provider':'unconfigured_phase7a',
            'normalization':dict(_scoring.NORMALIZATION_CONTRACT),'assay_validity_contract':_scoring.ASSAY_VALIDITY_CONTRACT,
            'selection_schema_version':2,
            'effective_protocol':_role.effective_protocol(digest((HERE/'protocol.json').read_bytes()))}
    result.update(schema_version=1,status='unselected_pre_paid_development',model_calls=0,study_config=config,
                  config_sha256=digest(json.dumps(config,sort_keys=True,separators=(',',':')).encode()),
                  protocol_sha256=digest((HERE/'protocol.json').read_bytes()),alias_sha256=_scoring.alias_hash(),
                  files={p:digest((root/p).read_bytes()) for p in paths})
    return result


def _money(value):
    x=decimal.Decimal(str(value))
    if not x.is_finite() or x<0:
        raise ValueError('nonnegative finite amount required')
    return x


class OfflineBudget:
    """Reservation arithmetic only, NOT a shared live-budget authorization.

    Phase7b must first reserve its worst-case allowance in the shared programme
    ledger. A local allowance cannot prevent an unrelated process spending.
    """
    def __init__(self,cumulative_usd,allowance_usd,ceiling_usd='1000'):
        cumulative,allowance,ceiling=map(_money,(cumulative_usd,allowance_usd,ceiling_usd))
        if ceiling!=1000 or cumulative+allowance>ceiling:
            raise ValueError('programme budget would be exceeded')
        self.available=allowance
        self.reservations={}
        self.receipts=[]

    def reserve(self,ident,worst):
        value=_money(worst)
        if ident in self.reservations or value>self.available:
            raise ValueError('duplicate or unaffordable attempt reservation')
        self.available-=value
        self.reservations[ident]=value
        self.receipts.append({'kind':'reserve','id':ident,'usd':str(value)})
        return ident

    def settle(self,ident,actual):
        value=_money(actual)
        if ident not in self.reservations or value>self.reservations[ident]:
            raise ValueError('missing or exceeded attempt reservation')
        reserved=self.reservations.pop(ident)
        self.available+=reserved-value
        self.receipts.append({'kind':'settle','id':ident,'usd':str(value)})


def _write_new(path,value):
    with open(path,'x',encoding='utf8') as stream:
        json.dump(value,stream,sort_keys=True,indent=2,allow_nan=False)
        stream.write('\n')


def _go(root,env,test):
    clean=os.environ.copy()
    for k in tuple(clean):
        if k.startswith(('GOOGLE_','GCP_','VERTEX_','LITELLM_','GEMINI_','PRIVACY_KEY','OPENAI_','ANTHROPIC_')) or k in ('GOOGLE_APPLICATION_CREDENTIALS','K_SERVICE'):
            clean.pop(k,None)
    clean.update(GOPROXY='off',GOSUMDB='off',GOTOOLCHAIN='local',LLM_PROVIDER='fake',UNDE_SKIP_CONTAINER_TEST='1')
    clean.update(env)
    proc=subprocess.run(['go','test','-count=1','./internal/httpapi','-run','^'+test+'$'],cwd=root/'backend',env=clean,
                        stdout=subprocess.PIPE,stderr=subprocess.STDOUT,timeout=300)
    if proc.returncode:
        # Never print an uncontrolled SDK/HTTP error into a study receipt.
        raise ValueError('offline Go boundary adapter failed; inspect local controlled test diagnostics separately')


def transport_report(fixtures,captures,study_binding=None):
    binding=_scoring._study_binding(study_binding) if study_binding is not None else None
    indexed={}
    for row in captures:
        if row['id'] in indexed:
            raise ValueError('duplicate transport capture')
        indexed[row['id']]=row
    expected={r['id'] for r in fixtures}
    if set(indexed)!=expected:
        raise ValueError('transport capture inventory mismatch')
    totals={}
    strata={}
    detector_spans=0
    preserved_count=control_count=0
    escapes=[]
    alterations=[]
    final_missing=[]
    missing_v2=[];role_excluded=[];identities=[]
    outcomes={}
    sink_counts={}
    for fixture in fixtures:
        capture=indexed[fixture['id']]
        outcomes[capture['status']]=outcomes.get(capture['status'],0)+1
        spans=capture.get('detector_spans') or []
        detector_spans+=len(spans)
        control_count+=len(fixture['controls']);preserved_count+=len(fixture['preserved'])
        # Go spans use source BYTE offsets; author labels use Unicode characters.
        offsets=[len(fixture['payload'][:i].encode()) for i in range(len(fixture['payload'])+1)]
        for plant in fixture['planted']:
            key=plant['class'];stat=totals.setdefault(key,{'planted':0,'detected':0})
            a,b=offsets[plant['start']],offsets[plant['end']]
            covered=sum(any(s['Start']<=offsets[i] and offsets[i+1]<=s['End'] for s in spans)
                        for i in range(plant['start'],plant['end']))
            detected=int(covered>=.9*(plant['end']-plant['start']))
            stat['planted']+=1;stat['detected']+=detected
            skey='|'.join([key,fixture.get('surface','unknown'),fixture.get('input_kind','unknown'),plant.get('form','unknown')])
            sub=strata.setdefault(skey,{'planted':0,'detected':0});sub['planted']+=1;sub['detected']+=detected
        for label in fixture['controls']+fixture['preserved']:
            a,b=offsets[label['start']],offsets[label['end']]
            if any(max(a,s['Start'])<min(b,s['End']) for s in spans):
                alterations.append({'id':fixture['id'],'kind':label.get('kind',label.get('type'))})
        requests=capture['sinks'].get('provider_request',[])
        flagged=[]
        for label in fixture['preserved']:
            if not requests or not all(_scoring.normalize(label['value']) in _scoring.normalize(x) for x in requests):
                entry={'id':fixture['id'],'type':label['type']}
                final_missing.append(entry);flagged.append((label,entry))
        if flagged:
            decided=_role.report_fields(fixture,flagged)
            identities+=decided['raw_flag_identities_v2'];missing_v2+=decided['decision_fact_missing_v2'];role_excluded+=decided['role_annex_exclusions']
        for sink,values in capture['sinks'].items():
            sink_counts[sink]=sink_counts.get(sink,0)+len(values)
            for artifact in values:
                for hit in _scoring.escapes(artifact,fixture['planted'],query=sink=='external_search'):
                    escapes.append(dict(id=fixture['id'],sink=sink,**hit))
    return {'schema_version':1,'split':'dev','evidence_kind':'offline_actual_boundaries_fake_model',
            'study_binding':binding,'cases':len(fixtures),'complete':all(x['status']!='unsupported_surface' for x in captures),
            'escapes':len(escapes),'escape_hits':escapes,'detector_by_class':totals,'detector_strata':strata,
            'detector_span_count':detector_spans,'control_spans':control_count,'preserved_spans':preserved_count,
            'mode':'automatic_tokenization','development_gate':'NOT_MET' if escapes or final_missing else 'transport_only_zero_known_escapes_not_utility_pass',
            'detector_control_or_preserved_alterations':alterations,'final_preserved_missing':final_missing,
            'preservation_role_annex':_role.annex_identity(),'raw_flag_identities_v2':identities,'decision_fact_missing_v2':missing_v2,'role_annex_exclusions':role_excluded,
            'development_gate_v2':'NOT_MET' if escapes or missing_v2 else 'transport_only_zero_known_escapes_not_utility_pass','outcomes':outcomes,'captured_sinks':sink_counts,
            'limits':['not model accuracy','text fixture adapters do not establish real OCR or XLSX parsing utility',
                      'no original binary is placed into these text fixtures','blocked/error rows remain reported'],
            'no_original_binary':all(x.get('no_original_binary') is True for x in captures)}


def main(argv=None):
    parser=argparse.ArgumentParser(description=__doc__)
    sub=parser.add_subparsers(dest='command',required=True)
    cap=sub.add_parser('capture-dev');cap.add_argument('--out',required=True);cap.add_argument('--binding')
    plan=sub.add_parser('plan-dev');plan.add_argument('--out',required=True)
    score_cmd=sub.add_parser('score-dev');score_cmd.add_argument('--receipts',required=True);score_cmd.add_argument('--out',required=True)
    freeze=sub.add_parser('bind-dev');freeze.add_argument('--candidate',required=True);freeze.add_argument('--out',required=True)
    sub.add_parser('live')
    args=parser.parse_args(argv)
    root=HERE.parents[1]
    if args.command=='live':
        authorize_live({})
    if args.command=='bind-dev':
        _write_new(args.out,code_binding(root,args.candidate))
        print(json.dumps({'status':'bound_unselected_offline_candidate','model_calls':0}))
    elif args.command=='capture-dev':
        binding=None
        if args.binding:
            manifest=json.loads(pathlib.Path(args.binding).read_text())
            current=code_binding(root,manifest['candidate_commit'])
            if manifest!=current:
                raise ValueError('transport binding does not match clean current code/config')
            binding={key:current[key] for key in ('candidate_commit','harness_commit','protocol_sha256','config_sha256','alias_sha256')}
        out=pathlib.Path(args.out).resolve();out.mkdir(mode=0o700,parents=False,exist_ok=False)
        rows=load_dev(HERE,'transport-dev.jsonl')
        _go(root,{'UNDE_PRIVACY_CAPTURE':'dev','UNDE_PRIVACY_CAPTURE_DIR':str(out)},'TestPrivacyStudyCaptureDevelopmentTransport')
        captures=[json.loads(s) for s in (out/'transport-dev-captures.jsonl').read_text().splitlines()]
        _write_new(out/'transport-dev-report.json',transport_report(rows,captures,binding))
        print(json.dumps({'status':'offline_capture_complete','cases':len(rows),'model_calls':0}))
    elif args.command=='plan-dev':
        rows=load_dev(HERE,'utility-dev.jsonl')
        jobs=[{'case_id':f['id'],'mode':m,'repeat':r,'payload_sha256':f['payload_sha256']} for f in rows for m in MODES for r in range(3)]
        _write_new(args.out,{'status':'unexecuted_plan','model_calls':0,'jobs':jobs,'alias_sha256':_scoring.alias_hash(),
                             'protocol_sha256':digest((HERE/'protocol.json').read_bytes())})
        print(json.dumps({'status':'unexecuted_plan','jobs':len(jobs),'model_calls':0}))
    elif args.command=='score-dev':
        rows=load_dev(HERE,'utility-dev.jsonl')
        with tempfile.TemporaryDirectory(prefix='privacy-triage-') as tmp:
            checked=pathlib.Path(tmp)/'checked.jsonl'
            _go(root,{'UNDE_PRIVACY_TRIAGE':'offline-replay','UNDE_PRIVACY_TRIAGE_INPUT':str(pathlib.Path(args.receipts).resolve()),
                      'UNDE_PRIVACY_TRIAGE_OUTPUT':str(checked)},'TestPrivacyStudyReplayActualTriage')
            receipts=[json.loads(s) for s in checked.read_text().splitlines()]
        report=_scoring.score(rows,receipts)
        _write_new(args.out,report)
        print(json.dumps({'status':'development_receipts_scored','complete':report['complete'],'cases':report['cases']}))


if __name__=='__main__':
    try:
        main()
    except (ValueError,OSError,KeyError,TypeError,decimal.InvalidOperation,subprocess.SubprocessError):
        print('privacy study refused: invalid/offline-unavailable input; no live call authorized',file=sys.stderr)
        raise SystemExit(2)
