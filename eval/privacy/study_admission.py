#!/usr/bin/env python3
"""Offline validation primitives. No shared coordinator or inference authority."""
import datetime
import decimal
import hashlib
import importlib.util
import json
import pathlib
import re
import subprocess

_HEX40=re.compile(r'[0-9a-f]{40}')
_HEX64=re.compile(r'[0-9a-f]{64}')
_PRICE_KEYS={'schema_version','model','resolved_models','input_usd_per_million','output_usd_per_million',
             'max_output_enforced','output_includes_reasoning','verified_at','valid_until','price_basis',
             'public_source_sha256','gateway_metadata_sha256'}


def sha256(raw):
    return hashlib.sha256(raw).hexdigest()


def _git(root,*args):
    try:
        return subprocess.check_output(['git','-C',str(root),*args],stderr=subprocess.DEVNULL)
    except (OSError,subprocess.CalledProcessError):
        raise ValueError('study Git object or repository unavailable') from None


def _commit(root,ref):
    if not isinstance(ref,str) or not _HEX40.fullmatch(ref):
        raise ValueError('exact committed Git object required')
    if _git(root,'cat-file','-t',ref).strip()!=b'commit':
        raise ValueError('actual Git commit required')
    return ref


def _clean(root):
    if _git(root,'status','--porcelain').strip():
        raise ValueError('study requires clean committed source')


def _source_path(path):
    p=pathlib.PurePosixPath(path)
    if str(p)!=path or p.is_absolute() or any(part in ('..','.','') for part in p.parts):
        return False
    if path.startswith('backend/'):
        return True
    return path.startswith('eval/privacy/') and (p.suffix=='.py' or path in (
        'eval/privacy/protocol.json','eval/privacy/sources.json','eval/privacy/FREEZE.sha256','eval/privacy/preservation-role-annex-v2.json','eval/privacy/supplement-execution.json','eval/privacy/live-profile.json',
        'eval/privacy/supplemental-v1/FREEZE.sha256','eval/privacy/supplemental-v1/cases.jsonl','eval/privacy/supplemental-v1/manifest.json'))


def source_fingerprint(root,commit):
    _commit(root,commit)
    raw=_git(root,'ls-tree','-rz',commit)
    entries=[]
    for item in raw.split(b'\x00'):
        if not item:
            continue
        meta,name=item.split(b'\t',1)
        mode,kind,ident=meta.decode('ascii').split()
        path=name.decode('utf8')
        if not _source_path(path):
            continue
        if mode not in ('100644','100755') or kind!='blob':
            raise ValueError('study source cannot be a symlink or submodule')
        entries.append((path,mode,ident))
    if not entries:
        raise ValueError('study source inventory is empty')
    return sha256(json.dumps(sorted(entries),separators=(',',':')).encode())


def verify_checkpoint(root,commit,expected):
    root=pathlib.Path(root)
    _clean(root)
    _commit(root,commit)
    if not isinstance(expected,str) or not _HEX64.fullmatch(expected):
        raise ValueError('source fingerprint missing')
    try:
        subprocess.run(['git','-C',str(root),'merge-base','--is-ancestor',commit,'HEAD'],
                       stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL,check=True)
    except (OSError,subprocess.CalledProcessError):
        raise ValueError('source checkpoint is not an ancestor') from None
    head=_git(root,'rev-parse','HEAD').decode().strip()
    if source_fingerprint(root,commit)!=expected or source_fingerprint(root,head)!=expected:
        raise ValueError('study source differs from the committed checkpoint')
    return commit


def read_committed_selection(root,commit,path,expected_sha256):
    _clean(root)
    _commit(root,commit)
    if not isinstance(path,str) or not re.fullmatch(r'[A-Za-z0-9_./-]+',path):
        raise ValueError('selection Git path invalid')
    p=pathlib.PurePosixPath(path)
    if p.is_absolute() or '..' in p.parts or str(p)!=path or p.suffix!='.json':
        raise ValueError('selection Git path invalid')
    mode=_git(root,'ls-tree',commit,'--',path).split(b' ',1)[0]
    if mode!=b'100644':
        raise ValueError('selection must be a committed ordinary JSON file')
    try:
        subprocess.run(['git','-C',str(root),'merge-base','--is-ancestor',commit,'HEAD'],
                       stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL,check=True)
    except (OSError,subprocess.CalledProcessError):
        raise ValueError('selection is not committed in current history') from None
    raw=_git(root,'show',commit+':'+path)
    if len(raw)>1<<20 or not isinstance(expected_sha256,str) or not _HEX64.fullmatch(expected_sha256) or sha256(raw)!=expected_sha256:
        raise ValueError('selection Git blob hash mismatch')
    try:
        record=json.loads(raw)
    except (ValueError,UnicodeError):
        raise ValueError('selection JSON invalid') from None
    if not isinstance(record,dict) or type(record.get('schema_version')) is not int or record['schema_version']!=2 or record.get('split')!='dev' or record.get('mode') not in ('automatic_tokenization','stronger_minimization'):
        raise ValueError('selection does not identify a protected development choice')
    if 'committed_selection' in record:
        raise ValueError('selection file must not claim its own commit')
    for key in ('candidate_commit','harness_commit'):
        _commit(root,record.get(key))
        try:
            subprocess.run(['git','-C',str(root),'merge-base','--is-ancestor',record[key],commit],
                           stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL,check=True)
        except (OSError,subprocess.CalledProcessError):
            raise ValueError('selection code is not in selection history') from None
    for key in ('protocol_sha256','config_sha256','alias_sha256','dev_receipts_sha256'):
        if not isinstance(record.get(key),str) or not _HEX64.fullmatch(record[key]):
            raise ValueError('selection hash binding missing')
    record['committed_selection']=commit
    return record


def _timestamp(value):
    try:
        result=datetime.datetime.fromisoformat(value.replace('Z','+00:00'))
    except (ValueError,AttributeError):
        raise ValueError('price validity timestamp invalid') from None
    if result.tzinfo is None or result.utcoffset()!=datetime.timedelta(0):
        raise ValueError('price timestamps must be UTC')
    return result


def _sibling(name):
    spec=importlib.util.spec_from_file_location(name,pathlib.Path(__file__).resolve().parent/(name+'.py'))
    module=importlib.util.module_from_spec(spec);spec.loader.exec_module(module)
    return module


def plan_cost_bound(proof,*,now,ends_by,max_raw_attempts,input_upper,max_output):
    if isinstance(proof,dict) and type(proof.get('schema_version')) is int and proof['schema_version']==2:
        module=_sibling('absolute_pricing')
        return module.absolute_plan_cost_bound(proof,now=now,ends_by=ends_by,max_raw_attempts=max_raw_attempts,
                                               input_upper=input_upper,max_output=max_output,timestamp=_timestamp)
    if not isinstance(proof,dict) or set(proof)!=_PRICE_KEYS or type(proof.get('schema_version')) is not int or proof['schema_version']!=1:
        raise ValueError('complete closed pricing proof required')
    if not isinstance(proof.get('model'),str) or not re.fullmatch(r'[A-Za-z0-9_./-]{1,160}',proof['model']):
        raise ValueError('priced alias invalid')
    ids=proof.get('resolved_models')
    if not isinstance(ids,list) or not ids or any(not isinstance(x,str) or not re.fullmatch(r'[A-Za-z0-9_./-]{1,160}',x) for x in ids) or len(ids)!=len(set(ids)):
        raise ValueError('priced resolved models missing')
    if proof.get('max_output_enforced') is not True or proof.get('output_includes_reasoning') is not True or proof.get('price_basis')!='worst_applicable_tier':
        raise ValueError('worst-tier bounded output price required')
    if any(not isinstance(proof.get(k),str) or not _HEX64.fullmatch(proof[k]) for k in ('public_source_sha256','gateway_metadata_sha256')):
        raise ValueError('sanitized price-source hashes required')
    current,end,verified,expiry=map(_timestamp,(now,ends_by,proof.get('verified_at'),proof.get('valid_until')))
    if not current<end<=expiry or not verified<=current or current-verified>datetime.timedelta(hours=72):
        raise ValueError('price proof does not cover the whole run')
    values=[]
    for key in ('input_usd_per_million','output_usd_per_million'):
        values.append(_sibling('absolute_pricing').strict_price(proof[key]))
    for value,bound in ((max_raw_attempts,64),(input_upper,1_000_000),(max_output,32768)):
        if type(value) is not int or not 0<value<=bound:
            raise ValueError('raw attempt/token bound invalid')
    logical=540+2160+162
    attempts=logical*max_raw_attempts
    nano=decimal.Decimal('.000000001')
    per=sum((v*n/1_000_000).quantize(nano,rounding=decimal.ROUND_CEILING) for v,n in zip(values,(input_upper,max_output)))+decimal.Decimal('.001')
    return {'logical_cells':logical,'max_raw_attempts':attempts,'worst_case_usd':format((per*attempts).normalize(),'f'),
            'per_raw_attempt_usd':format(per.normalize(),'f'),'budget_status':'UNRESERVED_NOT_AUTHORIZED',
            'forecast_scope':'synthetic_scalar_compat_not_final_admission_authority',
            'pricing_sha256':sha256(json.dumps(proof,sort_keys=True,separators=(',',':')).encode())}


def profile_sha256(profile):
    checked=_sibling('study_profile').validate_profile(profile)
    return sha256(json.dumps(checked,sort_keys=True,separators=(',',':')).encode())


def profile_plan_forecast(profile,proofs,floors,charge_rates,*,now,ends_by):
    """Profile-bound full worst-case SUM. Forecast only: no reservation, funding or inference authority.

    Every raw attempt is priced at the dearest alias reserve bound, which dominates any per-route alias mix.
    The numeric policy floor is a minimum check, not proof of authenticated price provenance."""
    profile_module=_sibling('study_profile')
    checked=profile_module.validate_profile(profile)
    bounds=profile_module.raw_call_bounds(checked)
    aliases=set(checked['models'].values())
    if not all(isinstance(x,dict) for x in (proofs,floors,charge_rates)) or any(set(x)!=aliases for x in (proofs,floors,charge_rates)):
        raise ValueError('pricing proof, policy floor and charge rate required for exactly the profile aliases')
    pricing=_sibling('absolute_pricing')
    quality=checked['quality']
    need_cap=max(v for k,v in quality.items() if k.endswith('_output_tokens'))
    per_alias={}
    for alias in sorted(aliases):
        proof=proofs[alias]
        if not isinstance(proof,dict) or proof.get('model')!=alias:
            raise ValueError('pricing proof does not name the profile alias')
        bound=plan_cost_bound(proof,now=now,ends_by=ends_by,max_raw_attempts=1,input_upper=1,max_output=1)
        if proof['outbound_output_cap']<need_cap:
            raise ValueError('pricing proof outbound cap is below the profile quality settings')
        rates={}
        for label,source in (('floor',floors[alias]),('charge',charge_rates[alias])):
            if not isinstance(source,dict) or set(source)!={'input_usd_per_million','output_usd_per_million'}:
                raise ValueError('closed rate pair required')
            rates[label]=tuple(pricing.strict_price(source[k]) for k in ('input_usd_per_million','output_usd_per_million'))
        reserve=tuple(pricing.strict_price(proof[k]) for k in ('input_usd_per_million','output_usd_per_million'))
        if any(r<f for r,f in zip(reserve,rates['floor'])):
            raise ValueError('reservation rate is below the applicable policy floor')
        if any(c>r for c,r in zip(rates['charge'],reserve)):
            raise ValueError('charge rate exceeds the reservation rate')
        text=lambda pair:tuple(format(v,'f') for v in pair)
        per_alias[alias]={'pricing_sha256':bound['pricing_sha256'],'per_raw_attempt_usd':bound['per_raw_attempt_usd'],
            'reservation_input_usd_per_million':proof['input_usd_per_million'],'reservation_output_usd_per_million':proof['output_usd_per_million'],
            'policy_floor_input_usd_per_million':text(rates['floor'])[0],'policy_floor_output_usd_per_million':text(rates['floor'])[1],
            'charge_input_usd_per_million':text(rates['charge'])[0],'charge_output_usd_per_million':text(rates['charge'])[1],
            'billed_input_upper':bound['billed_input_upper'],'billed_output_and_thinking_upper':bound['billed_output_and_thinking_upper'],
            'model_capability_output_tokens':bound['model_capability_output_tokens'],'billable_output_scope':bound['billable_output_scope'],
            'outbound_output_cap':proof['outbound_output_cap']}
    dominating=max(per_alias,key=lambda a:(decimal.Decimal(per_alias[a]['per_raw_attempt_usd']),a))
    per=decimal.Decimal(per_alias[dominating]['per_raw_attempt_usd'])
    attempts=bounds['whole_plan_raw_attempts']
    return {'forecast_kind':'profile_bound_full_worst_case_sum','profile_id':checked['profile_id'],'profile_sha256':profile_sha256(checked),
            'raw_call_bounds':bounds,'whole_plan_raw_attempts':attempts,'aliases':per_alias,'dominating_alias':dominating,
            'dominating_per_raw_attempt_usd':format(per.normalize(),'f'),
            'full_worst_case_basis':'whole_plan_raw_attempts_x_dominating_alias_reserve_bound',
            'full_worst_case_sum_usd':format((per*attempts).normalize(),'f'),
            'expected_spend_usd':None,'expected_spend_status':'NOT_ESTIMATED',
            'simultaneous_holds':{'whole_plan_hold_required':False,'max_in_flight':quality['max_in_flight'],
                                  'max_in_flight_hold_usd':format((per*quality['max_in_flight']).normalize(),'f')},
            'budget_status':'UNRESERVED_NOT_AUTHORIZED','completion_affordability_guaranteed':False,
            'price_provenance':'numeric_floor_check_only_not_authenticated_provenance','b2_must_verify_fresh_metadata_and_tiers':True}


def authorize_live(manifest):
    try:
        return _sibling('live_admission').authorize(manifest)
    except Exception:
        raise ValueError('study coordinator or live admission unavailable') from None
