#!/usr/bin/env python3
"""Deterministic frozen-protocol scoring. This module performs no inference/network I/O."""
import collections
import hashlib
import importlib.util
import html
import json
import math
import pathlib
import random
import re
import statistics
import unicodedata
import urllib.parse

MODES = ('original', 'automatic_tokenization', 'stronger_minimization')
REPEATS = 3
TRIAGE_CONTRACT = 'privacy-v2-base-a42d9d05-general-cal090-stated092-specialist-review'
ASSAY_VALIDITY_CONTRACT = 'prepaid-v1-original-answer-and-successful-live-attempt'
ALIASES = {
    'usa': 'united states', 'u.s.a.': 'united states', 'u.s.': 'united states',
    'us': 'united states', 'united states of america': 'united states',
    "people's republic of china": 'china', 'peoples republic of china': 'china',
    'prc': 'china', 'p.r.c.': 'china', 'viet nam': 'vietnam',
    'republic of korea': 'south korea', 'korea, south': 'south korea',
    'korea': 'south korea', 'uk': 'united kingdom', 'great britain': 'united kingdom',
    'czechia': 'czech republic', 'republic of china (taiwan)': 'taiwan',
    'hong kong sar': 'hong kong', 'the netherlands': 'netherlands',
}
OUTCOMES = ('answered_match', 'answered_mismatch', 'abstained', 'blocked', 'error')
SEED = int.from_bytes(hashlib.sha256(b'privacy-default-on-v1').digest(), 'big')


def sha256(raw):
    return hashlib.sha256(raw).hexdigest()


def alias_hash():
    return sha256(json.dumps(ALIASES, sort_keys=True, separators=(',', ':')).encode())


def country(value):
    if not isinstance(value, str):
        raise ValueError('origin must be text')
    key = unicodedata.normalize('NFKC', value).casefold().strip().replace('’', "'")
    key = ' '.join(key.split())
    return ALIASES.get(key, key)


def _finite(value, lo=0, hi=None):
    if isinstance(value, bool) or not isinstance(value, (int, float)) or not math.isfinite(value):
        raise ValueError('metric must be finite numeric data')
    if value < lo or (hi is not None and value > hi):
        raise ValueError('metric outside its contract')
    return value


def expected_route(cell):
    """Receipt integrity check; orchestration obtains routes from Go's real triage chain."""
    c = _finite(cell.get('confidence', 0), 0, 1)
    cal = cell.get('calibrated_confidence')
    if cal is not None:
        _finite(cal, 0, 1)
    if not isinstance(cell.get('in_scope'), bool):
        raise ValueError('missing boolean scope receipt')
    regime = cell.get('regime', 'general')
    if regime not in ('general', 'textile', 'usmca', 'pharma'):
        raise ValueError('unknown frozen triage regime')
    if not cell['in_scope'] or regime != 'general':
        return 'needs_review'
    return 'auto' if (cal >= 0.90 if cal is not None else c >= 0.92) else 'needs_review'


def _study_binding(value):
    expected={'candidate_commit':40,'harness_commit':40,'protocol_sha256':64,'config_sha256':64,'alias_sha256':64}
    if not isinstance(value,dict) or set(value)!=set(expected):
        raise ValueError('candidate/protocol/config/evidence binding missing')
    for key,length in expected.items():
        if not isinstance(value[key],str) or not re.fullmatch('[0-9a-f]{'+str(length)+'}',value[key]):
            raise ValueError('invalid study binding')
    if value['alias_sha256']!=alias_hash():
        raise ValueError('country alias binding differs from scorer')
    return dict(value)


def _cell(raw, gold):
    c = dict(raw)
    origin = c.get('origin', '')
    if not isinstance(origin, str):
        raise ValueError('origin must be text')
    state = c.get('outcome')
    if state not in ('answered', 'abstained', 'blocked', 'error'):
        raise ValueError('cell outcome must be unscored raw status')
    _finite(c.get('confidence', 0), 0, 1)
    latency = _finite(c.get('latency_ms', 0))
    cost = _finite(c.get('cost_usd', 0))
    attempts = c.get('attempts')
    if not isinstance(attempts, list):
        raise ValueError('raw attempt ledger missing')
    for attempt in attempts:
        if not isinstance(attempt, dict) or attempt.get('status') not in ('answered', 'error', 'blocked', 'timeout', 'parse_error'):
            raise ValueError('invalid raw attempt')
        _finite(attempt.get('cost_usd'))
    if c.get('cache_hit',False) is not False or any(a.get('cache_hit',False) is not False for a in attempts):
        raise ValueError('cached answers are not fresh model repeats')
    if c.get('evidence_kind')=='gateway_model_receipt':
        ids=[a.get('attempt_id') for a in attempts]
        if any(not isinstance(i,str) or not re.fullmatch(r'[A-Za-z0-9_.:-]{1,200}',i) for i in ids) or len(set(ids))!=len(ids):
            raise ValueError('raw attempts need unique bounded IDs')
        if state=='answered' and not any(a.get('attempt_id')==c.get('answer_attempt_id') and a['status']=='answered' for a in attempts):
            raise ValueError('answered live cell has no corresponding successful raw attempt')
    if not math.isclose(math.fsum(a['cost_usd'] for a in attempts), cost, abs_tol=1e-9, rel_tol=1e-9):
        raise ValueError('cell/attempt cost ledger mismatch')
    error_class = c.get('error_class', 'unspecified')
    allowed_errors = {'unspecified','timeout','provider_error','parse_failure','offline_runner_error',
                      'unknown_caller_classification','privacy_service_unavailable','invalid_policy_or_key',
                      'unsafe_or_unreadable_media','sanitization_failed','unknown_or_forged_token',
                      'stale_or_deleted_context','budget_exhausted','transport_error'}
    if error_class not in allowed_errors:
        raise ValueError('error class must be closed/value-free')
    if state == 'answered' and not origin.strip():
        raise ValueError('answered cell has no answer')
    if state != 'answered' and origin.strip():
        raise ValueError('nonanswer cell carries an origin')
    if c.get('triage_contract') != TRIAGE_CONTRACT or c.get('triage_route') != expected_route(c):
        raise ValueError('triage receipt differs from frozen contract')
    outcome = ('answered_match' if country(origin) == country(gold) else 'answered_mismatch') if state == 'answered' else state
    return {'outcome': outcome, 'agreement': int(outcome == 'answered_match'),
            'coverage': int(state == 'answered'), 'unsafe': int(outcome == 'answered_mismatch' and c['triage_route'] == 'auto'),
            'confident_correct': int(outcome == 'answered_match' and c['triage_route'] == 'auto'),
            'latency_ms': latency, 'cost_usd': cost, 'raw_attempts': len(attempts), 'error_class': error_class,
            'successful_live_attempts':sum(a['status']=='answered' for a in attempts) if c.get('evidence_kind')=='gateway_model_receipt' else 0}


def _mean(xs):
    return math.fsum(xs) / len(xs)


def _percentile(xs, p):
    values = sorted(xs)
    return values[max(0, min(len(values)-1, math.ceil(p*len(values))-1))]


def _comparison(deltas, countries, rng, resamples):
    observed = _mean(deltas)
    boot = [_mean([deltas[rng.randrange(len(deltas))] for _ in deltas]) for _ in range(resamples)]
    groups = collections.defaultdict(list)
    for value, label in zip(deltas, countries):
        groups[label].append(value)
    names = sorted(groups)
    clustered = []
    for _ in range(resamples):
        chosen = [names[rng.randrange(len(names))] for _ in names]
        vals = [v for name in chosen for v in groups[name]]
        clustered.append(_mean(vals))
    lower = _percentile(boot, .05)
    disposition = 'fail' if observed < -.02-1e-12 else ('supported' if lower >= -.02-1e-12 else 'inconclusive')
    return {'delta_pp': observed*100, 'case_cluster_lower_pp': lower*100,
            'country_cluster_lower_pp': _percentile(clustered, .05)*100, 'disposition': disposition,
            'resamples': resamples, 'country_clusters': len(names)}


def score(fixtures, rows, resamples=10000):
    if not fixtures or isinstance(resamples, bool) or not isinstance(resamples, int) or resamples < 1:
        raise ValueError('nonempty cases and positive resampling count required')
    by_id = {}
    for f in fixtures:
        if f['id'] in by_id or not country(f['expected_origin']['country']):
            raise ValueError('duplicate fixture or empty label')
        by_id[f['id']] = f
    indexed = {}
    evidence_kinds = set()
    attempt_ids=set()
    bindings={}
    for raw in rows:
        evidence_kinds.add(raw.get('evidence_kind', 'unverified_receipt'))
        key = (raw.get('case_id'), raw.get('mode'), raw.get('repeat'))
        if key[0] not in by_id or key[1] not in MODES or type(key[2]) is not int or key[2] not in range(REPEATS):
            raise ValueError('unplanned case, mode or repeat')
        if key in indexed:
            raise ValueError('duplicate cell; retries belong in attempts')
        indexed[key] = _cell(raw, by_id[key[0]]['expected_origin']['country'])
        if raw.get('evidence_kind')=='gateway_model_receipt':
            binding=_study_binding(raw.get('study_binding'))
            bindings[json.dumps(binding,sort_keys=True)]=binding
            if len(bindings)>1:
                raise ValueError('logical cells mix candidate/protocol/config bindings')
            for attempt in raw['attempts']:
                ident=attempt['attempt_id']
                if ident in attempt_ids:
                    raise ValueError('raw attempt reused across logical cells/repeats')
                attempt_ids.add(ident)
    missing = []
    for ident in sorted(by_id):
        for mode in MODES:
            for repeat in range(REPEATS):
                key = (ident, mode, repeat)
                if key not in indexed:
                    missing.append(key)
                    indexed[key] = dict(outcome='error', agreement=0, coverage=0, unsafe=0,
                                        confident_correct=0, latency_ms=None, cost_usd=0, raw_attempts=0, error_class='missing_receipt',successful_live_attempts=0)
    splits = {f.get('split') for f in fixtures}
    if len(splits) != 1 or not splits <= {'dev', 'reserved'}:
        raise ValueError('mixed or unknown fixture split')
    ids = sorted(by_id)
    countries = [country(by_id[i]['expected_origin']['country']) for i in ids]
    report = {'schema_version': 1, 'evidence_kind': 'scored_receipts_not_independent_accuracy',
              'input_evidence_kinds': sorted(evidence_kinds), 'split': next(iter(splits)), 'complete': not missing, 'missing_cells': [list(x) for x in missing], 'cases': len(ids),
              'repeats': REPEATS, 'alias_sha256': alias_hash(), 'triage_contract': TRIAGE_CONTRACT,
              'bootstrap_resamples':resamples,'study_binding':next(iter(bindings.values())) if bindings else None,'modes': {}}
    rng = random.Random(SEED)
    for mode in MODES:
        cells = [indexed[(i, mode, r)] for i in ids for r in range(REPEATS)]
        measured = [c['latency_ms'] for c in cells if c['latency_ms'] is not None]
        result = {k: _mean([c[k] for c in cells]) for k in ('agreement', 'coverage')}
        result.update(cells=len(cells), outcomes=dict(collections.Counter(c['outcome'] for c in cells)),
                      unsafe_confident=sum(c['unsafe'] for c in cells), confident_correct=sum(c['confident_correct'] for c in cells),
                      cost_usd=round(math.fsum(c['cost_usd'] for c in cells), 12), raw_attempts=sum(c['raw_attempts'] for c in cells),
                      latency_ms={'measured_cells':len(measured), 'unmeasured_cells':len(cells)-len(measured),
                                  'mean':_mean(measured) if measured else None,
                                  'median':statistics.median(measured) if measured else None,
                                  'p95':_percentile(measured,.95) if measured else None})
        result['error_classes'] = dict(collections.Counter(c['error_class'] for c in cells if c['outcome'] in ('blocked','error')))
        result['per_repeat'] = [{k: _mean([indexed[(i, mode, r)][k] for i in ids]) for k in ('agreement', 'coverage')} for r in range(REPEATS)]
        result['new_unsafe_confident'] = sum(indexed[(i, mode, r)]['unsafe'] and not indexed[(i, 'original', r)]['unsafe'] for i in ids for r in range(REPEATS)) if mode != 'original' else 0
        if mode != 'original':
            result['comparison'] = {}
            for metric in ('agreement', 'coverage'):
                deltas = [_mean([indexed[(i, mode, r)][metric]-indexed[(i, 'original', r)][metric] for r in range(REPEATS)]) for i in ids]
                result['comparison'][metric] = _comparison(deltas, countries, rng, resamples)
            for r in range(REPEATS):
                result['per_repeat'][r]['delta_pp'] = {k: 100*_mean([indexed[(i, mode, r)][k]-indexed[(i, 'original', r)][k] for i in ids]) for k in ('agreement', 'coverage')}
        report['modes'][mode] = result
    reference=[indexed[(i,'original',r)] for i in ids for r in range(REPEATS)]
    answered=sum(c['coverage'] for c in reference)
    successes=sum(c['successful_live_attempts'] for c in reference)
    valid=answered>0 and successes>0
    report['assay_validity']={'contract':ASSAY_VALIDITY_CONTRACT,'status':'VALID_REFERENCE_EVIDENCE' if valid else 'INVALID_INSUFFICIENT_REFERENCE_EVIDENCE',
                              'original_answered_cells':answered,'original_successful_live_attempts':successes,
                              'rule':'at least one original answered cell and successful raw live attempt; no coverage-floor tuning'}
    return report


def _preservation_clear(t):
    # Legacy reports without the annex retain strict v1 semantics. A v2 report must carry
    # the exact committed annex, keep every raw v1 flag visible and account for each one.
    if 'preservation_role_annex' not in t and 'decision_fact_missing_v2' not in t and 'role_annex_exclusions' not in t:
        return t.get('final_preserved_missing')==[]
    try:
        spec=importlib.util.spec_from_file_location('privacy_role_for_selection',pathlib.Path(__file__).resolve().with_name('preservation_role.py'))
        role=importlib.util.module_from_spec(spec);spec.loader.exec_module(role)
        expected=role.annex_identity()
    except Exception:
        return False
    v1=t.get('final_preserved_missing');v2=t.get('decision_fact_missing_v2');excluded=t.get('role_annex_exclusions')
    return (t.get('preservation_role_annex')==expected and type(v1) is list and v2==[] and type(excluded) is list
            and len(v1)==len(excluded) and all(type(x) is dict and x.get('type')=='country' and type(x.get('label_start')) is int for x in excluded))


def select(report, transport):
    if report.get('split') != 'dev':
        raise ValueError('selection is development-only')
    if not report.get('complete'):
        return {'mode': None, 'reason': 'incomplete development receipts'}
    if report.get('input_evidence_kinds') != ['gateway_model_receipt']:
        return {'mode': None, 'reason': 'offline or unverified receipts are not model utility evidence'}
    if report.get('assay_validity',{}).get('status')!='VALID_REFERENCE_EVIDENCE':
        return {'mode':None,'reason':'INVALID_INSUFFICIENT_REFERENCE_EVIDENCE'}
    if report.get('bootstrap_resamples')!=10000:
        return {'mode':None,'reason':'eligibility requires frozen 10000 bootstrap resamples'}
    binding=_study_binding(report.get('study_binding'))
    for mode in MODES[1:]:
        m = report['modes'][mode]
        t = transport.get(mode, {})
        if (t.get('schema_version')==1 and t.get('split')=='dev' and t.get('mode')==mode
                and t.get('evidence_kind')=='offline_actual_boundaries_fake_model' and t.get('study_binding')==binding
                and t.get('cases')==114 and t.get('complete') is True and t.get('no_original_binary') is True
                and type(t.get('escapes')) is int and t['escapes']==0 and _preservation_clear(t)
                and t.get('detector_control_or_preserved_alterations')==[] and m['new_unsafe_confident']==0
                and all(m['comparison'][k]['disposition']=='supported' and m['comparison'][k].get('resamples')==10000 for k in ('agreement','coverage'))):
            return {'mode': mode, 'reason': 'development gates supported; reserved unscored'}
    return {'mode': None, 'reason': 'no development mode supports every gate'}


def _json_shape(text):
    stripped=text.lstrip()
    return stripped.startswith(('{','"')) or bool(re.match(r'^\[\s*(?:[\[\{"\]0-9\-]|true\b|false\b|null\b)',stripped))


NORMALIZATION_CONTRACT={'encoded_layers':8,'structural_depth':64,'nodes':100000,
                        'string_bytes':4*1024*1024,'inspected_text_bytes':32*1024*1024,
                        'json_numbers':'exact_lexemes_v1','text_query_framing':'literal_text_form_queries_v1'}


class _JSONNumber:
    """A decoder-owned numeric lexeme, never a float or another JSON layer."""
    __slots__=('text',)

    def __init__(self,text):
        self.text=text


_QUERY_KEYS={'q','query','query_string','search_query'}
_URL_QUERY=re.compile(r'(?:https?://[^\s<>"#?]+|/[^\s<>"#?]*)\?[^\s<>"#]*',re.I)


def _query_key(key):
    folded=unicodedata.normalize('NFKC',key).casefold()
    return ''.join(c for c in unicodedata.normalize('NFD',folded) if not unicodedata.combining(c)).replace('-','_')


def _form_text(text,layers,structural,budget):
    # A query frame is decoded ONCE. Later percent layers retain literal '+';
    # a decoded %2B must never be mistaken for an original form-space marker.
    query=text[1:] if text.startswith('?') else text
    if re.fullmatch(r'[A-Za-z_][A-Za-z0-9_.-]*=[^\r\n]*',query):
        pairs=urllib.parse.parse_qsl(query,keep_blank_values=True,errors='strict',max_num_fields=1000)
        return ' '.join(_artifact_text(k,layers+1,structural+1,budget,False,False,True)+' '+
                        _artifact_text(v,layers+1,structural+1,budget,False,False,True) for k,v in pairs)
    decoded=urllib.parse.unquote_plus(query,errors='strict')
    return _artifact_text(decoded,layers+1,structural,budget,False,False,True)


def _artifact_text(value,layers=0,structural=0,budget=None,strict_root=True,query_value=False,form_decoded=False):
    if budget is None:
        budget=[0,0]
    budget[0]+=1
    if structural>NORMALIZATION_CONTRACT['structural_depth'] or budget[0]>NORMALIZATION_CONTRACT['nodes']:
        raise ValueError('artifact exceeds structural inspection bound')
    if layers>NORMALIZATION_CONTRACT['encoded_layers']:
        raise ValueError('artifact exceeds encoded inspection bound')
    if isinstance(value,dict):
        if not all(isinstance(k,str) for k in value):
            raise ValueError('artifact keys must be text')
        return ' '.join(_artifact_text(k,layers,structural+1,budget,False)+' '+
                        _artifact_text(v,layers,structural+1,budget,False,_query_key(k) in _QUERY_KEYS)
                        for k,v in value.items())
    if isinstance(value,(list,tuple)):
        return ' '.join(_artifact_text(v,layers,structural+1,budget,False,query_value,form_decoded) for v in value)
    if isinstance(value,_JSONNumber):
        size=len(value.text.encode('ascii'))
        budget[1]+=size
        if size>NORMALIZATION_CONTRACT['string_bytes'] or budget[1]>NORMALIZATION_CONTRACT['inspected_text_bytes']:
            raise ValueError('numeric artifact exceeds byte inspection bound')
        return value.text
    if value is None or isinstance(value,(bool,int,float)):
        if isinstance(value,float) and not math.isfinite(value):
            raise ValueError('nonfinite JSON artifact')
        return str(value)
    if not isinstance(value,str):
        raise ValueError('artifact is not inspectable JSON/text')
    if any(0xD800<=ord(c)<=0xDFFF for c in value):
        raise ValueError('unpaired Unicode surrogate in artifact')
    size=len(value.encode('utf8'))
    budget[1]+=size
    if size>NORMALIZATION_CONTRACT['string_bytes'] or budget[1]>NORMALIZATION_CONTRACT['inspected_text_bytes']:
        raise ValueError('artifact exceeds byte inspection bound')
    text=value
    if _json_shape(text):
        if layers==NORMALIZATION_CONTRACT['encoded_layers']:
            raise ValueError('artifact exceeds encoded inspection bound')
        try:
            decoder=json.JSONDecoder(parse_int=_JSONNumber,parse_float=_JSONNumber)
            documents=[]
            rest=text.lstrip()
            while rest:
                item,end=decoder.raw_decode(rest)
                documents.append(item)
                rest=rest[end:].lstrip()
            if not documents:
                raise ValueError('empty JSON artifact')
        except (json.JSONDecodeError,ValueError,RecursionError):
            html_layer=html.unescape(text)
            if html_layer!=text:
                return _artifact_text(html_layer,layers+1,structural,budget,strict_root,query_value,form_decoded)
            if strict_root:
                raise ValueError('malformed structured artifact') from None
            documents=None
        # A nested text value may be a legitimate truncated display-name or
        # prose excerpt, not encoded JSON. Inspect ALL of that text below; do
        # not drop it. A malformed claimed ROOT artifact still fails closed.
        if documents is not None:
            return ' '.join(_artifact_text(item,layers+1,structural,budget,False,query_value,form_decoded) for item in documents)
    new=html.unescape(text)
    if new!=text:
        return _artifact_text(new,layers+1,structural,budget,strict_root,query_value,form_decoded)
    urls=list(_URL_QUERY.finditer(text)) if not form_decoded else []
    if urls:
        pieces=[];end=0
        for match in urls:
            pieces.append(_artifact_text(text[end:match.start()],layers,structural,budget,False,False,True))
            prefix,_,query=match.group().partition('?')
            pieces.append(_artifact_text(prefix,layers,structural,budget,False,False,True))
            pieces.append(_form_text(query,layers,structural,budget))
            end=match.end()
        pieces.append(_artifact_text(text[end:],layers,structural,budget,False,False,True))
        return ' '.join(pieces)
    if query_value and not form_decoded:
        return _form_text(text,layers,structural,budget)
    # Ordinary prose/JSON facts are literal text, not a form query. Percent
    # decoding preserves '+' in both literals and already-decoded form values.
    new=urllib.parse.unquote(text,errors='strict')
    if new!=text:
        return _artifact_text(new,layers+1,structural,budget,strict_root,query_value,form_decoded)
    if re.search(r'\\u(?![0-9a-fA-F]{4})',text):
        raise ValueError('malformed Unicode escape in artifact')
    new=re.sub(r'(?:\\u[0-9a-fA-F]{4})+',lambda m:json.loads('"'+m.group()+'"'),text)
    if new!=text:
        return _artifact_text(new,layers+1,structural,budget,strict_root,query_value,form_decoded)
    return text


def normalize(value,*,query=False):
    text = unicodedata.normalize('NFKC',_artifact_text(value,query_value=query))
    text = ''.join(c for c in unicodedata.normalize('NFD', text) if not unicodedata.combining(c))
    text = re.sub(r'\s*\[at\]\s*', '@', text, flags=re.I)
    return ' '.join(text.casefold().split())


def _components(plant):
    value = normalize(plant.get('canonical', plant['value']))
    kind = plant['class']
    if kind == 'phone':
        return [re.sub(r'\D', '', value)]
    if kind == 'person_name':
        return value.split()
    if kind == 'company_name':
        return [value, value.split()[0]]
    if kind == 'document_metadata':
        return value.split()
    if kind == 'email':
        local, _, host = value.partition('@')
        return [value, local, host.split('.')[0]]
    if kind == 'url':
        # Identify host/path in the authored canonical URL BEFORE inspection
        # renders its query fields; query data must not become part of an ID.
        u = urllib.parse.urlsplit(html.unescape(plant.get('canonical',plant['value'])))
        parts = [p for p in u.path.split('/') if p]
        return [normalize(u.netloc)] + [normalize(p) for p in parts[-1:]]
    if kind == 'postal_address':
        parts = [s.strip() for s in value.split(',')]
        words = parts[0].split()
        return [parts[0], words[1] if len(words) > 1 else parts[0]] + parts[1:2]
    return [value]


def escapes(artifact, planted,*,query=False):
    text = normalize(artifact,query=query)
    hits = []
    numeric = {'phone', 'tax_id', 'bank_account', 'order_reference', 'ip_address'}
    for n, plant in enumerate(planted):
        for component in _components(plant):
            needle, hay = component, text
            if plant['class'] in numeric:
                needle = re.sub(r'[\s.()\-]', '', needle)
                pattern = r'[\s.()\-]*'.join(re.escape(c) for c in needle)
            else:
                pattern = re.escape(needle)
            if needle and re.search(r'(?<![^\W_])'+pattern+r'(?![^\W_])', hay, flags=re.UNICODE):
                hits.append({'plant_index': n, 'class': plant['class']})
                break
    return hits
