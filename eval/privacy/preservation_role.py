#!/usr/bin/env python3
"""Prospective preservation-role annex v2: original-source party-name proof only.

A country label is excluded from the NAMED v2 decision-fact gate only when its
verified original-source offsets lie wholly inside a source-explicit company
name (legal-suffix grammar, with an explicit role cue when the country word is
the first name token). Independent of production detectors and model output.
Uncertain role keeps the raw v1 constraint. Raw v1 flags are never replaced.
"""
import hashlib
import json
import pathlib
import re

HERE=pathlib.Path(__file__).resolve().parent
ANNEX_PATH=HERE/'preservation-role-annex-v2.json'
_WORD=re.compile(r"[A-Za-z0-9&][A-Za-z0-9&'’.\-/]*")


def _sha(raw):return hashlib.sha256(raw).hexdigest()


def _annex():
    raw=ANNEX_PATH.read_bytes();value=json.loads(raw)
    if value.get('annex_version')!='preservation-role-annex-v2' or value.get('status')!='prospective_not_retroactive':raise ValueError('annex invalid')
    return raw,value


def annex_identity():
    raw,value=_annex()
    return {'version':value['annex_version'],'sha256':_sha(raw),'v1_protocol_sha256':value['v1_protocol_sha256']}


def effective_protocol(v1_protocol_sha256):
    identity=annex_identity()
    if type(v1_protocol_sha256) is not str or not re.fullmatch('[0-9a-f]{64}',v1_protocol_sha256) or v1_protocol_sha256!=identity['v1_protocol_sha256']:raise ValueError('v1 protocol hash invalid')
    value={'v1_protocol_sha256':v1_protocol_sha256,'preservation_role_annex_version':identity['version'],'preservation_role_annex_sha256':identity['sha256']}
    value['tuple_sha256']=_sha(json.dumps(value,sort_keys=True,separators=(',',':')).encode())
    return value


def _tokens(text):return [(m.start(),m.end(),m.group()) for m in _WORD.finditer(text)]


def party_name_spans(payload):
    _,annex=_annex();g=annex['party_name_grammar']
    suffixes=set(g['legal_suffixes']);stops=set(g['run_breaking_capitalized_function_words']);connectors=set(g['connectors'])
    cue=re.compile(g['role_cue_pattern'],re.I);toks=_tokens(payload);spans=[]
    def key(t):return t.strip(".,;:").lower().rstrip('.')
    def capital(t):return t[:1].isupper()
    def gap_ok(a,b,allow_comma):
        gap=payload[toks[a][1]:toks[b][0]]
        return bool(re.fullmatch(r'[ \t]+',gap)) or (allow_comma and bool(re.fullmatch(r',[ \t]+',gap)))
    for j,(js,je,jt) in enumerate(toks):
        if key(jt) not in suffixes or not capital(jt):continue
        if j+1<len(toks) and key(toks[j+1][2]) in suffixes and capital(toks[j+1][2]) and gap_ok(j,j+1,True):continue
        end=j;first=j
        while first-1>=0:
            k=first-1;t=toks[k][2];kk=key(t)
            comma=key(toks[first][2]) in suffixes
            if not gap_ok(k,first,comma):break
            if capital(t) and kk not in stops:first=k
            elif kk in connectors and t.islower() or t=='&':
                if k-1<0 or not capital(toks[k-1][2]) or not gap_ok(k-1,k,False):break
                first=k
            else:break
        while toks[first][2].islower() or key(toks[first][2]) in connectors:first+=1
        count=end-first+1
        if count<g['min_name_tokens'] or count>g['max_name_tokens']:continue
        before=payload[max(0,toks[first][0]-g['role_cue_lookback_characters']):toks[first][0]]
        spans.append({'start':toks[first][0],'end':toks[end][1],'first_token_end':toks[first][1],'cued':bool(cue.search(before))})
    return spans


def exclusion(fixture,label):
    try:
        if type(label) is not dict or label.get('type')!='country':return None
        payload=fixture['payload'];start,end,value=label['start'],label['end'],label['value']
        accepted={fixture.get('payload_sha256'),fixture.get('projected_payload_sha256')}-{None}
        if _sha(payload.encode()) not in accepted or type(start) is not int or type(end) is not int or not 0<=start<end<=len(payload) or payload[start:end]!=value:return None
        if start>0 and payload[start-1].isalnum() or end<len(payload) and payload[end].isalnum():return None
        for span in party_name_spans(payload):
            if span['start']<=start and end<=span['end']:
                if start<span['first_token_end'] and not span['cued']:continue
                return {'span_start':span['start'],'span_end':span['end'],'rule':'legal_suffix_party_name'+('_with_role_cue' if start<span['first_token_end'] else '')}
    except (KeyError,TypeError,ValueError,AttributeError):return None
    return None


RULES=('legal_suffix_party_name','legal_suffix_party_name_with_role_cue')
_HEX=re.compile('[0-9a-f]{64}')
_IDENTITY_KEYS={'flag','label_start','label_end','label_value_sha256','source_payload_sha256'}


def _canon(value):return json.dumps(value,sort_keys=True,separators=(',',':'),allow_nan=False)


def report_fields(fixture,flagged,contexts=None):
    """flagged: [(label,v1_entry)]; the raw v1 entries are untouched. Each flag gets an exact v2 identity."""
    missing=[];excluded=[];identities=[]
    source=_sha(fixture['payload'].encode())
    for index,(label,entry) in enumerate(flagged):
        identity={'flag':dict(entry),'label_start':label['start'],'label_end':label['end'],'label_value_sha256':_sha(label['value'].encode()),'source_payload_sha256':source}
        if contexts:identity['repeat']=contexts[index]['repeat']
        identities.append(identity)
        found=exclusion(fixture,label)
        if found:excluded.append(dict(identity,**found))
        else:missing.append(dict(identity))
    return {'preservation_role_annex':annex_identity(),'raw_flag_identities_v2':identities,'decision_fact_missing_v2':missing,'role_annex_exclusions':excluded}


def _identity_ok(item,extra=()):
    if type(item) is not dict or not _IDENTITY_KEYS<=set(item) or set(item)-_IDENTITY_KEYS-{'repeat'}-set(extra):return False
    flag=item['flag']
    if type(flag) is not dict or flag.get('type')!='country' or any(type(k) is not str or type(v) not in (str,int) for k,v in flag.items()):return False
    if any(type(item[k]) is not int or type(item[k]) is bool for k in ('label_start','label_end')) or not 0<=item['label_start']<item['label_end']:return False
    if 'repeat' in item and (type(item['repeat']) is not int or type(item['repeat']) is bool):return False
    return all(type(item[k]) is str and _HEX.fullmatch(item[k]) for k in ('label_value_sha256','source_payload_sha256'))


def verify_report(t):
    """Exact multiset correspondence raw v1 flag == bound identity == exclusion; fail closed."""
    try:
        if t.get('preservation_role_annex')!=annex_identity() or t.get('decision_fact_missing_v2')!=[]:return False
        raw,identities,excluded=t.get('final_preserved_missing'),t.get('raw_flag_identities_v2'),t.get('role_annex_exclusions')
        if not all(type(x) is list for x in (raw,identities,excluded)) or not len(raw)==len(identities)==len(excluded):return False
        if not all(_identity_ok(i) for i in identities):return False
        bare=[]
        for item in excluded:
            if not _identity_ok(item,('span_start','span_end','rule')) or item.get('rule') not in RULES:return False
            if type(item.get('span_start')) is not int or type(item.get('span_end')) is not int or not 0<=item['span_start']<=item['label_start']<item['label_end']<=item['span_end']:return False
            bare.append({k:v for k,v in item.items() if k not in ('span_start','span_end','rule')})
        from collections import Counter
        return (Counter(_canon(x) for x in raw)==Counter(_canon(i['flag']) for i in identities)
                and Counter(_canon(i) for i in identities)==Counter(_canon(b) for b in bare))
    except (TypeError,ValueError,KeyError,AttributeError):return False
