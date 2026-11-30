#!/usr/bin/env python3
"""Documented absolute model-call arithmetic, not inference authorization."""
import decimal
import hashlib
import json
import re
import urllib.parse

_KEYS={'schema_version','model','resolved_models','input_usd_per_million','output_usd_per_million',
       'outbound_output_cap','billing_bound','verified_at','valid_until','price_basis',
       'public_source_sha256','gateway_metadata_sha256'}
_BOUND_KEYS={'basis','input_tokens','output_and_thinking_tokens','model_capability_output_tokens','billable_output_scope',
             'max_upstream_calls','source_url','source_sha256','reasoning_included','multiplication_policy'}
BILLABLE_SEGMENT_TOKENS=65536
CAPABILITY_OUTPUT_TOKENS=1048576
BILLABLE_SCOPE='documented_normal_single_foreground_segment'
_HASH=re.compile('[0-9a-f]{64}')
_MODEL=re.compile('[A-Za-z0-9_./-]{1,160}')
_PRICE=re.compile(r'[0-9]{1,4}(?:\.[0-9]{1,9})?')
_DOC_HOSTS={'aistudio.google.com','ai.google.dev','docs.cloud.google.com','cloud.google.com','docs.litellm.ai'}


def strict_price(value):
    if type(value) is not str or not _PRICE.fullmatch(value):raise ValueError('price invalid')
    price=decimal.Decimal(value)
    if not 0<price<=1000:raise ValueError('price invalid')
    return price


def absolute_plan_cost_bound(proof,*,now,ends_by,max_raw_attempts,input_upper,max_output,timestamp):
    if not isinstance(proof,dict) or set(proof)!=_KEYS or type(proof.get('schema_version')) is not int or proof['schema_version']!=2:
        raise ValueError('closed absolute-billing pricing proof required')
    if not isinstance(proof['model'],str) or not _MODEL.fullmatch(proof['model']):
        raise ValueError('priced alias invalid')
    resolved=proof['resolved_models']
    if not isinstance(resolved,list) or not resolved or any(not isinstance(x,str) or not _MODEL.fullmatch(x) for x in resolved) or len(resolved)!=len(set(resolved)):
        raise ValueError('priced resolved models missing')
    if proof['price_basis']!='worst_applicable_tier':raise ValueError('worst applicable tier required')
    bound=proof['billing_bound']
    if not isinstance(bound,dict) or set(bound)!=_BOUND_KEYS or bound['basis']!='documented_absolute_including_thinking' or bound['reasoning_included'] is not True:
        raise ValueError('documented absolute reasoning-inclusive bound required')
    if type(bound['max_upstream_calls']) is not int or bound['max_upstream_calls']!=1 or bound['multiplication_policy']!='single_outbound_model_request_no_adapter_continuation':
        raise ValueError('unsupported upstream call multiplication')
    if bound['billable_output_scope']!=BILLABLE_SCOPE:raise ValueError('documented normal foreground segment scope required')
    for value,limit in ((bound['input_tokens'],1048576),(bound['output_and_thinking_tokens'],BILLABLE_SEGMENT_TOKENS),(bound['model_capability_output_tokens'],CAPABILITY_OUTPUT_TOKENS)):
        if type(value) is not int or not 0<value<=limit:raise ValueError('absolute model bound invalid')
    if bound['model_capability_output_tokens']<bound['output_and_thinking_tokens']:raise ValueError('absolute model bound invalid')
    if type(proof['outbound_output_cap']) is not int or not 0<proof['outbound_output_cap']<=32768 or proof['outbound_output_cap']>bound['output_and_thinking_tokens']:
        raise ValueError('outbound quality cap exceeds documented billing bound')
    for key in ('public_source_sha256','gateway_metadata_sha256'):
        if not isinstance(proof[key],str) or not _HASH.fullmatch(proof[key]):raise ValueError('pricing source hash missing')
    if not isinstance(bound['source_sha256'],str) or not _HASH.fullmatch(bound['source_sha256']):raise ValueError('model-bound source hash missing')
    if not isinstance(bound['source_url'],str):raise ValueError('public model-limit source invalid')
    try:url=urllib.parse.urlsplit(bound['source_url'])
    except (ValueError,TypeError):raise ValueError('public model-limit source invalid') from None
    if url.scheme!='https' or url.hostname not in _DOC_HOSTS or url.netloc!=url.hostname or not url.path or url.query or url.fragment:
        raise ValueError('only public model-limit references are allowed')
    current,end,verified,expiry=map(timestamp,(now,ends_by,proof['verified_at'],proof['valid_until']))
    if not current<end<=expiry or not verified<=current or (current-verified).total_seconds()>72*3600:
        raise ValueError('pricing proof does not cover whole run')
    prices=[]
    for key in ('input_usd_per_million','output_usd_per_million'):
        prices.append(strict_price(proof[key]))
    for value,limit in ((max_raw_attempts,8192),(input_upper,bound['input_tokens']),(max_output,proof['outbound_output_cap'])):
        if type(value) is not int or not 0<value<=limit:raise ValueError('raw attempt or outbound token bound invalid')
    nano=decimal.Decimal('.000000001')
    per=sum((price*tokens/1000000).quantize(nano,rounding=decimal.ROUND_CEILING) for price,tokens in zip(prices,(bound['input_tokens'],bound['output_and_thinking_tokens'])))+decimal.Decimal('.001')
    logical=540+2160+162;attempts=logical*max_raw_attempts
    return {'logical_cells':logical,'max_raw_attempts':attempts,'per_raw_attempt_usd':format(per.normalize(),'f'),
            'worst_case_usd':format((per*attempts).normalize(),'f'),'budget_status':'UNRESERVED_NOT_AUTHORIZED',
            'outbound_output_cap':proof['outbound_output_cap'],'billed_input_upper':bound['input_tokens'],
            'billed_output_and_thinking_upper':bound['output_and_thinking_tokens'],
            'model_capability_output_tokens':bound['model_capability_output_tokens'],'billable_output_scope':bound['billable_output_scope'],
            'completion_affordability_guaranteed':False,'forecast_scope':'synthetic_scalar_compat_not_final_admission_authority',
            'bound_scope':'documented_single_model_call_not_unverified_gateway_internal_multiplication',
            'pricing_sha256':hashlib.sha256(json.dumps(proof,sort_keys=True,separators=(',',':')).encode()).hexdigest()}
