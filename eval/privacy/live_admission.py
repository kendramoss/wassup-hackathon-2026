#!/usr/bin/env python3
"""Source-bound gateway admission. No inference or programme writes.

The CLI sends connection material only through an inherited anonymous pipe.
It never accepts an endpoint, credential, tariff, copied balance or approval flag.
"""
import datetime
import decimal
import hashlib
import html
from html.parser import HTMLParser
import importlib.util
import json
import os
import pathlib
import re
import shlex
import sqlite3
import stat
import subprocess
import sys
import urllib.parse
import urllib.request

HERE=pathlib.Path(__file__).resolve().parent
ALIASES=('gemini-4-argon','gemini-3.8-flash')
REVIEWED_SOURCES={
 'https://aistudio.google.com/docs/pricing':'25c38f04bee177640f35fa4dc8b88bdd5c140574bd500fd91110d18b476160db',
 'https://aistudio.google.com/docs/models/gemini-4-argon':'d875c7a2f6b0a54523a0b0625b9bb3989a11558952fa51d251cf0f9a64e9152b',
 'https://aistudio.google.com/docs/models/gemini-3.8-flash':'586a8c17a6e5e8659b4f2bcd270fc171b17e283905963c687d7c1f402f2875f9',
 'https://aistudio.google.com/docs/thinking':'a964d5cf09c78e857929495388c4b425bfe1901f83f415b2c6239fd8130d2588',
 'https://aistudio.google.com/docs/long-decode':'a23174377b3034954a84f4af7be3fe930bb2a75b5da54e7c779b23462d8fbf8a',
 'https://docs.litellm.ai/docs/providers/gemini':'2af6a1eb985f5ffba09addf3bb095352e9f4e0d891af62786d93af03b0eaf038'}
ERROR='privacy study: live admission refused'
APPROVED_REFERENCE_CONTEXT_SHA256='474ec7548d8c2fe2ae9f9aa6053e6e40837ba37a04a5c76bb9dbe3cb364bce3d'
_REFERENCE_PATH=re.compile(r'~?/[^\s`\"\x27<>]+')
REVIEWED_MARKDOWN_URLS=frozenset((
 'https://aistudio.google.com/docs/pricing',
 'https://aistudio.google.com/docs/models/gemini-4-argon',
 'https://aistudio.google.com/docs/models/gemini-3.8-flash',
 'https://aistudio.google.com/docs/thinking',
 'https://aistudio.google.com/docs/long-decode'))
_REVIEWED_RAW_URL='https://docs.litellm.ai/docs/providers/gemini'
_SOURCE_MAX_BYTES=4*1024*1024
_SOURCE_HEADER='> ## AI Agent Context\n> - Full documentation index: https://aistudio.google.com/llms.txt\n'


def _module(name):
 spec=importlib.util.spec_from_file_location(name,HERE/(name+'.py'))
 result=importlib.util.module_from_spec(spec);spec.loader.exec_module(result);return result


def _canonical(value):return json.dumps(value,sort_keys=True,separators=(',',':'),allow_nan=False).encode()
def _hash(value):return hashlib.sha256(value).hexdigest()


class _ReviewedDocumentParser(HTMLParser):
 _INERT=frozenset(('script','style','textarea','title','xmp','iframe','noembed','noframes','template'))
 def __init__(self,text):
  super().__init__(convert_charrefs=False)
  self.text=text;self.lines=[0]+[match.end() for match in re.finditer('\n',text)]
  self.inert=[];self.ns_start=None;self.has_pre=False;self.blocks=[];self.events=0
 def _tick(self):
  self.events+=1
  if self.events>100000:raise ValueError(ERROR)
 def _offset(self):
  line,column=self.getpos();return self.lines[line-1]+column
 def handle_starttag(self,tag,attrs):
  self._tick()
  if self.inert:
   if tag in self._INERT:
    self.inert.append(tag)
    if len(self.inert)>64:raise ValueError(ERROR)
   return
  if tag in self._INERT:self.inert.append(tag);return
  if tag=='noscript':
   opening=self.get_starttag_text()
   if self.ns_start is not None or attrs or re.fullmatch(r'<noscript\s*>',opening,re.IGNORECASE) is None:raise ValueError(ERROR)
   self.ns_start=self._offset()+len(opening);self.has_pre=False
  elif tag=='pre' and self.ns_start is not None:self.has_pre=True
 def handle_endtag(self,tag):
  self._tick()
  if self.inert:
   if self.inert[-1]==tag:self.inert.pop()
   return
  if tag=='noscript':
   offset=self._offset()
   if self.ns_start is None or re.match(r'</noscript\s*>',self.text[offset:],re.IGNORECASE) is None:raise ValueError(ERROR)
   if self.has_pre:
    match=re.fullmatch(r'\s*<pre\s*>([^<]*)</pre\s*>\s*',self.text[self.ns_start:offset],re.IGNORECASE|re.DOTALL)
    if match is None:raise ValueError(ERROR)
    self.blocks.append(match[1])
    if len(self.blocks)>1:raise ValueError(ERROR)
   self.ns_start=None;self.has_pre=False
  elif tag=='pre' and self.ns_start is not None:self.has_pre=True
 def handle_startendtag(self,tag,attrs):
  if not self.inert and tag in ('noscript','pre'):raise ValueError(ERROR)
  self.handle_starttag(tag,attrs);self.handle_endtag(tag)
 def handle_data(self,data):
  self._tick()
  if not self.inert and self.ns_start is None and re.search(r'</?(?:noscript|pre)\b',data,re.IGNORECASE):raise ValueError(ERROR)
 def document(self):
  self.feed(self.text);self.close()
  if self.ns_start is not None or self.inert or len(self.blocks)!=1:raise ValueError(ERROR)
  # Raw source offsets avoid the parser decoding character references first.
  decoded=html.unescape(self.blocks[0])
  if not decoded.startswith(_SOURCE_HEADER):raise ValueError(ERROR)
  raw=decoded.encode('utf8')
  if len(raw)>_SOURCE_MAX_BYTES:raise ValueError(ERROR)
  return raw


def reviewed_source_surface(url,raw):
 """Validate the exact reviewed representation; return stable and raw audit hashes."""
 if type(url) is not str or type(raw) is not bytes or not 0<len(raw)<=_SOURCE_MAX_BYTES or url not in REVIEWED_SOURCES:raise ValueError(ERROR)
 try:
  if url in REVIEWED_MARKDOWN_URLS:
   content=_ReviewedDocumentParser(raw.decode('utf8')).document()
   representation='aistudio_noscript_pre_html_unescape_once_utf8'
  elif url==_REVIEWED_RAW_URL:
   content=raw;representation='raw_http_bytes'
  else:raise ValueError(ERROR)
  stable=_hash(content)
  if stable!=REVIEWED_SOURCES[url]:raise ValueError(ERROR)
  return {'sha256':stable,'raw_sha256':_hash(raw),'representation':representation}
 except Exception:raise ValueError(ERROR) from None


def _keys(value,keys):
 if type(value) is not dict or set(value)!=set(keys):raise ValueError(ERROR)
 return value

LOGICAL_ARTIFACT_LIMIT=67108864

def _read(path,limit=1048576):
 fd=os.open(path,os.O_RDONLY|os.O_NOFOLLOW)
 try:
  info=os.fstat(fd)
  if not stat.S_ISREG(info.st_mode) or info.st_uid!=os.getuid() or info.st_mode&0o022 or info.st_size>limit:raise ValueError(ERROR)
  with os.fdopen(fd,'rb',closefd=False) as stream:raw=stream.read(limit+1)
  if len(raw)>limit:raise ValueError(ERROR)
  return raw
 finally:os.close(fd)

class _Connection:
 __slots__=('base','key')
 def __init__(self,base,key):self.base,self.key=base,key
 def __repr__(self):return '<approved gateway connection>'


def _approved_reference(rules):
 try:text=_read(rules).decode()
 except (OSError,ValueError,UnicodeError):raise ValueError(ERROR) from None
 references=[]
 for line in text.splitlines():
  context=' '.join(_REFERENCE_PATH.sub('<approved-reference>',line).split())
  if _hash(context.encode())!=APPROVED_REFERENCE_CONTEXT_SHA256:continue
  paths=_REFERENCE_PATH.findall(line)
  if len(paths)!=1:raise ValueError(ERROR)
  references.append(paths[0])
 if len(references)!=1:raise ValueError(ERROR)
 return pathlib.Path(references[0].rstrip('.,;:)')).expanduser()


def _configuration(rules):
 try:raw=_read(_approved_reference(rules)).decode()
 except (OSError,ValueError,UnicodeError):raise ValueError(ERROR) from None
 values={}
 for line in raw.splitlines():
  match=re.fullmatch(r'\s*(?:export\s+)?(LITELLM_BASE_URL|LITELLM_API_KEY)\s*=\s*(.*?)\s*',line)
  if not match:continue
  key,value=match.groups()
  if key in values:raise ValueError(ERROR)
  if len(value)>=2 and value[0]==value[-1] and value[0] in '\"\x27':value=value[1:-1]
  values[key]=value
 if set(values)!={'LITELLM_BASE_URL','LITELLM_API_KEY'}:raise ValueError(ERROR)
 base,key=values['LITELLM_BASE_URL'],values['LITELLM_API_KEY']
 url=urllib.parse.urlsplit(base)
 if url.scheme!='https' or not url.hostname or '.' not in url.hostname or url.hostname=='localhost' or url.username or url.password or url.query or url.fragment or url.path not in ('','/','/v1','/v1/') or url.port not in (None,443):raise ValueError(ERROR)
 if re.fullmatch(r'[0-9.]+',url.hostname) or not re.fullmatch(r'[A-Za-z0-9.-]+',url.hostname):raise ValueError(ERROR)
 if not key or len(key)>8192 or any(c.isspace() or ord(c)<33 or ord(c)>126 for c in key):raise ValueError(ERROR)
 return _Connection('https://'+url.netloc,key)

class _NoRedirect(urllib.request.HTTPRedirectHandler):
 def redirect_request(self,*args,**kwargs):raise ValueError(ERROR)


def _fetch(url,key=None):
 try:
  opener=urllib.request.build_opener(urllib.request.ProxyHandler({}),_NoRedirect())
  headers={'Accept':'application/json' if key else 'text/html','User-Agent':'PrivacyStudy/1'}
  if key:headers['Authorization']='Bearer '+key
  with opener.open(urllib.request.Request(url,headers=headers),timeout=30) as response:
   if response.status!=200:raise ValueError(ERROR)
   raw=response.read(4194305)
  if len(raw)>4194304:raise ValueError(ERROR)
  return raw
 except Exception:raise ValueError(ERROR) from None


def _decimal(value):
 try:result=decimal.Decimal(str(value))
 except Exception:raise ValueError(ERROR) from None
 if not result.is_finite() or result<=0 or result>1000:raise ValueError(ERROR)
 return result


def _metadata(rows):
 if type(rows) is not list or len(rows)>1000:raise ValueError(ERROR)
 selected={}
 for row in rows:
  if type(row) is not dict or row.get('model_name') not in ALIASES:continue
  name=row['model_name'];info=row.get('model_info');params=row.get('litellm_params')
  if name in selected or type(info) is not dict or type(params) is not dict or params.get('model')!='vertex_ai/'+name:raise ValueError(ERROR)
  if info.get('supports_continuation') not in (None,False) or params.get('supports_continuation') not in (None,False):raise ValueError(ERROR)
  for field in ('num_retries','max_retries'):
   if field in params and (type(params[field]) is not int or params[field]!=0):raise ValueError(ERROR)
  output=1048576 if name==ALIASES[0] else 65536
  if type(info.get('max_input_tokens')) is not int or info['max_input_tokens']!=1048576 or type(info.get('max_output_tokens')) is not int or info['max_output_tokens']!=output:raise ValueError(ERROR)
  prices=[];upper=[]
  for field in ('input_cost_per_token','output_cost_per_token'):
   base=_decimal(info.get(field))*1000000
   prices.append(format(base.normalize(),'f'));maximum=base
   for key,value in info.items():
    if key.startswith(field+'_') and value is not None:
     try:rate=decimal.Decimal(str(value))*1000000
     except Exception:raise ValueError(ERROR) from None
     if not rate.is_finite() or rate<0 or rate>1000:raise ValueError(ERROR)
     maximum=max(maximum,rate)
   upper.append(format(maximum.normalize(),'f'))
  selected[name]={'resolved_model':'vertex_ai/'+name,'input_usd_per_million':prices[0],'output_usd_per_million':prices[1],
   'observed_upper_input_usd_per_million':upper[0],'observed_upper_output_usd_per_million':upper[1],'max_input_tokens':1048576,'max_output_tokens':output}
 if set(selected)!=set(ALIASES):raise ValueError(ERROR)
 return selected


def _pricing(profile,metadata,sources,*,now,ends_by):
 a=_module('study_admission');pricing=_module('absolute_pricing')
 current,end=map(a._timestamp,(now,ends_by))
 if sources!=REVIEWED_SOURCES or not datetime.datetime(2026,11,29,tzinfo=datetime.timezone.utc)<=current<end<datetime.datetime(2027,1,1,tzinfo=datetime.timezone.utc) or end-current>datetime.timedelta(hours=72):raise ValueError(ERROR)
 meta_hash=_hash(_canonical(metadata));proofs={};charges={};floors={}
 for name in ALIASES:
  item=metadata[name];minimum=('2','10') if name==ALIASES[0] and current<datetime.datetime(2026,12,1,tzinfo=datetime.timezone.utc) else (('4','20') if name==ALIASES[0] else ('.75','3.75'))
  rates=tuple(_decimal(item[k]) for k in ('input_usd_per_million','output_usd_per_million'))
  if any(x<decimal.Decimal(y) for x,y in zip(rates,minimum)):raise ValueError(ERROR)
  published_priority=(('7.2','36') if end>=datetime.datetime(2026,12,1,tzinfo=datetime.timezone.utc) else ('3.6','18')) if name==ALIASES[0] else ('1.35','6.75')
  reserve=(decimal.Decimal('7.2'),decimal.Decimal('36'))
  observed=tuple(_decimal(item[k]) for k in ('observed_upper_input_usd_per_million','observed_upper_output_usd_per_million'))
  charge=tuple(max(base,upper,decimal.Decimal(published)) for base,upper,published in zip(rates,observed,published_priority))
  if any(x>y for x,y in zip(charge,reserve)):raise ValueError(ERROR)
  charges[name]=dict(zip(('input_usd_per_million','output_usd_per_million'),map(lambda x:format(x.normalize(),'f'),charge)))
  floors[name]={'input_usd_per_million':'7.2','output_usd_per_million':'36'}
  source='https://aistudio.google.com/docs/models/'+name
  proofs[name]={'schema_version':2,'model':name,'resolved_models':[item['resolved_model']],
   'input_usd_per_million':'7.2','output_usd_per_million':'36','outbound_output_cap':8192,
   'billing_bound':{'basis':'documented_absolute_including_thinking','input_tokens':1048576,'output_and_thinking_tokens':65536,'model_capability_output_tokens':item['max_output_tokens'],'billable_output_scope':'documented_normal_single_foreground_segment','max_upstream_calls':1,'source_url':source,'source_sha256':sources[source],'reasoning_included':True,'multiplication_policy':'single_outbound_model_request_no_adapter_continuation'},
   'verified_at':now,'valid_until':ends_by,'price_basis':'worst_applicable_tier','public_source_sha256':sources['https://aistudio.google.com/docs/pricing'],'gateway_metadata_sha256':meta_hash}
 forecast=a.profile_plan_forecast(profile,proofs,floors,charges,now=now,ends_by=ends_by)
 return {'proofs':proofs,'floors':floors,'charge_rates':charges,'forecast':forecast,'metadata_sha256':meta_hash,'public_sources':dict(sources),
  'charge_estimate_basis':'maximum_unexcluded_observed_and_reviewed_published_tiers_over_run_window',
  'contract_assumptions':['documented_normal_single_foreground_segment_65536_thinking_and_visible_output','model_capability_1048576_is_not_the_billable_bound','documented_single_upstream_model_call','gateway_internal_retries_and_continuations_not_attested','no_adapter_continuation_or_streaming','contract_violation_records_known_charge_and_shared_halt']}


def _programme(helper,expected):
 _keys(expected,('programme_id','coordinator_sha256'))
 module=pathlib.Path(helper).with_name('llm-budget-coordinator.py')
 actual=_hash(_read(module,2097152))
 if actual!=expected['coordinator_sha256'] or actual!=_hash(_read(HERE/'programme_budget.py',2097152)):raise ValueError(ERROR)
 wrapper=_read(helper).decode()
 if 'llm-budget-coordinator.py' not in wrapper or 'python3 -I' not in wrapper:raise ValueError(ERROR)
 try:
  result=subprocess.run([str(helper),'status'],stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL,timeout=10,check=True)
  if len(result.stdout)>65536:raise ValueError(ERROR)
  status=json.loads(result.stdout)
 except Exception:raise ValueError(ERROR) from None
 if type(status) is not dict or status.get('scope')!='programme' or status.get('writer_protocol')!='atomic-ceiling-reserve-settle-v1' or status.get('ceiling_usd')!='1000' or status.get('programme_id')!=expected['programme_id'] or status.get('coordinator_sha256')!=actual or status.get('calls_authorized') is not True or status.get('halted') is not False:raise ValueError(ERROR)
 spent,held=(_decimal_nonnegative(status.get(k)) for k in ('spent_usd','reserved_usd'))
 if spent+held>=1000:raise ValueError(ERROR)
 return status


def _decimal_nonnegative(value):
 try:result=decimal.Decimal(value)
 except Exception:raise ValueError(ERROR) from None
 if type(value) is not str or not result.is_finite() or result<0:raise ValueError(ERROR)
 return result


def _programme_run_rows(helper,run_id):
 if not isinstance(run_id,str) or not re.fullmatch(r'[A-Za-z0-9_.-]{1,96}',run_id):raise ValueError(ERROR)
 wrapper=_read(helper).decode()
 commands=[line for line in wrapper.splitlines() if line.startswith('exec python3 -I ')]
 if len(commands)!=1:raise ValueError(ERROR)
 operands=shlex.split(commands[0])
 if len(operands)<6 or operands[-1]!='$@':raise ValueError(ERROR)
 value=operands[-2]
 if re.fullmatch(r'\$[A-Z][A-Z0-9_]*',value):
  name=value[1:];matches=re.findall(r'(?m)^'+name+r'=(.*?)(?:;|$)',wrapper)
  if len(matches)!=1:raise ValueError(ERROR)
  tokens=shlex.split(matches[0])
  if len(tokens)!=1:raise ValueError(ERROR)
  value=tokens[0]
 value=value.replace('${HOME}',str(pathlib.Path.home())).replace('$HOME',str(pathlib.Path.home()))
 if '$' in value or '`' in value:raise ValueError(ERROR)
 path=pathlib.Path(value).expanduser()
 if not path.is_absolute():raise ValueError(ERROR)
 budget=_module('programme_budget');ledger=budget.ProgrammeLedger(path)
 with ledger._locked():
  _read(ledger.dbpath,67108864)
  db=sqlite3.connect(ledger.dbpath.as_uri()+'?mode=ro',uri=True)
  try:rows=db.execute('SELECT id,cell_id,state,actual,worst FROM reservations WHERE run_id=? LIMIT 50001',(run_id,)).fetchall()
  finally:db.close()
 if len(rows)>50000:raise ValueError(ERROR)
 return [dict(zip(('id','cell_id','state','actual','worst'),row)) for row in rows]


def _programme_receipts(helper,execution,wire):
 entries=_programme_run_rows(helper,execution.get('run_id'))
 rows=[(entry['id'],entry['cell_id'],entry['state'],entry['actual']) for entry in entries]
 if len(rows)!=len(wire):raise ValueError(ERROR)
 actual={row[0]:row[1:] for row in rows}
 if len(actual)!=len(rows):raise ValueError(ERROR)
 seen=set()
 for attempt in wire:
  ident=attempt.get('programme_reservation_id');row=actual.get(ident)
  if ident in seen or row is None or row!=(attempt.get('cell_id'),'settled',attempt.get('cost_nanos')) or type(attempt.get('cost_nanos')) is not int:raise ValueError(ERROR)
  seen.add(ident)


def _validate_execution(record,binding):
 if type(record) is not dict or record.get('execution_status')!='COMPLETE' or record.get('execution_eligible') is not True or record.get('evidence_kind')!='gateway_model_receipt' or record.get('phase')!='dev' or record.get('study_binding')!=binding or not isinstance(record.get('run_id'),str) or not re.fullmatch(r'[A-Za-z0-9_.-]{1,96}',record['run_id']) or not isinstance(record.get('admission_sha256'),str) or not re.fullmatch('[0-9a-f]{64}',record['admission_sha256']):raise ValueError(ERROR)


def _dev_selection(root,request,binding,config,helper):
 a=_module('study_admission');driver=_module('study_driver');scoring=_module('study_scoring')
 _keys(request,('commit','path','sha256','evidence_directory'))
 selection=a.read_committed_selection(root,request['commit'],request['path'],request['sha256'])
 driver.validate_selection(selection,binding['protocol_sha256'],binding['alias_sha256'])
 for key,value in binding.items():
  if selection.get(key)!=value:raise ValueError(ERROR)
 directory=pathlib.Path(request['evidence_directory'])
 execution_raw=_read(directory/'run.json',16777216)
 transport_raw=_read(directory/'transport.json',LOGICAL_ARTIFACT_LIMIT)
 wire_raw=_read(directory/'attempts.jsonl',LOGICAL_ARTIFACT_LIMIT)
 raw=_read(directory/'utility.jsonl',LOGICAL_ARTIFACT_LIMIT)
 for field,data in (('dev_execution_sha256',execution_raw),('dev_transport_sha256',transport_raw),('dev_wire_sha256',wire_raw),('dev_receipts_sha256',raw)):
  if selection.get(field)!=_hash(data):raise ValueError(ERROR)
 execution=json.loads(execution_raw);_validate_execution(execution,binding)
 if execution.get('config')!=config:raise ValueError(ERROR)
 rows=[json.loads(line) for line in raw.splitlines()]
 transport=json.loads(transport_raw)
 wire=[json.loads(line) for line in wire_raw.splitlines()]
 captured={}
 for attempt in wire:
  ident=attempt.get('id')
  if not isinstance(ident,str) or ident in captured or attempt.get('evidence_kind')!='gateway_model_receipt' or attempt.get('admission_sha256')!=execution.get('admission_sha256') or not re.fullmatch(r'reservation_[0-9a-f]{32}',attempt.get('programme_reservation_id','')):raise ValueError(ERROR)
  captured[ident]=attempt
 referenced=set()
 for row in rows:
  if row.get('evidence_kind')!='gateway_model_receipt' or row.get('study_binding')!=binding:raise ValueError(ERROR)
  for attempt in row.get('attempts',[]):
   ident=attempt.get('attempt_id');actual=captured.get(ident)
   cell=str(row.get('case_id'))+'/'+str(row.get('mode'))+'/'+str(row.get('repeat'))
   if actual is None or actual.get('cell_id')!=cell or ident in referenced or not isinstance(attempt.get('cost_usd'),(int,float)) or abs(decimal.Decimal(str(attempt['cost_usd']))-decimal.Decimal(actual['cost_nanos'])/1000000000)>decimal.Decimal('.000000001'):raise ValueError(ERROR)
   if attempt.get('status')=='answered' and actual.get('status')!='answered':raise ValueError(ERROR)
   referenced.add(ident)
 if referenced!=set(captured):raise ValueError(ERROR)
 _programme_receipts(helper,execution,wire)
 fixtures=driver.load_dev(root/'eval/privacy','utility-dev.jsonl')
 if len(fixtures)!=60:raise ValueError(ERROR)
 report=scoring.score(fixtures,rows,resamples=10000)
 chosen=scoring.select(report,transport)
 if chosen['mode']!=selection['mode']:raise ValueError(ERROR)
 return {'selection_commit':request['commit'],'selection_sha256':request['sha256'],'mode':chosen['mode'],'dev_receipts_sha256':_hash(raw),'execution_sha256':_hash(_canonical(execution)),'wire_sha256':_hash(_canonical(wire)),'transport_sha256':_hash(_canonical(transport))}


def _manifest(value):
 required={'schema_version','repository_root','phase','run_id','candidate_commit','harness_commit','source_fingerprint','protocol_sha256','profile_sha256','ends_by','programme'}
 if type(value) is not dict or set(value)!=(required|({'selection'} if value.get('phase')=='reserved' else set())) or type(value.get('schema_version')) is not int or value['schema_version']!=1 or value.get('phase') not in ('dev','reserved') or not isinstance(value.get('run_id'),str) or not re.fullmatch(r'[A-Za-z0-9_.-]{1,96}',value['run_id']):raise ValueError(ERROR)
 for key,length in (('candidate_commit',40),('harness_commit',40),('source_fingerprint',64),('protocol_sha256',64),('profile_sha256',64)):
  if type(value.get(key)) is not str or not re.fullmatch('[0-9a-f]{'+str(length)+'}',value[key]):raise ValueError(ERROR)
 return value


def _evaluate(manifest,root,profile,metadata,sources,programme,*,now,helper=None):
 a=_module('study_admission');scoring=_module('study_scoring')
 pricing=_pricing(profile,metadata,sources,now=now,ends_by=manifest['ends_by'])
 protocol=_read(root/'eval/privacy/protocol.json')
 if _hash(protocol)!=manifest['protocol_sha256'] or a.profile_sha256(profile)!=manifest['profile_sha256']:raise ValueError(ERROR)
 config={'profile_sha256':manifest['profile_sha256'],'protocol_sha256':manifest['protocol_sha256'],'alias_sha256':scoring.alias_hash(),
  'public_sources':dict(sources),'rates_and_limits':json.loads(_canonical(pricing['forecast']['aliases'])),'supplement_execution_sha256':_hash(_read(root/'eval/privacy/supplement-execution.json')),
  'effective_protocol':_module('preservation_role').effective_protocol(manifest['protocol_sha256']),
 'source_default_client_timeouts':'primary_and_shared30_engine_fallback60_not_measured_deployed_configuration','execution_contract':'complete_grid_three_modes_three_repeats_fresh_raw_attempts_v1','response_identity_policy':'exact_requested_alias_or_metadata_upstream_id'}
 # Verification timestamps are run-specific; semantic rates/limits are not.
 for entry in config['rates_and_limits'].values():entry.pop('pricing_sha256',None)
 binding={k:manifest[k] for k in ('candidate_commit','harness_commit','protocol_sha256')}
 binding.update(config_sha256=_hash(_canonical(config)),alias_sha256=scoring.alias_hash())
 selected=_dev_selection(root,manifest['selection'],binding,config,helper) if manifest['phase']=='reserved' else None
 public={'schema_version':1,'status':'ADMITTED_NOT_SENT','phase':manifest['phase'],'run_id':manifest['run_id'],'study_binding':binding,'source_fingerprint':manifest['source_fingerprint'],
  'profile_sha256':manifest['profile_sha256'],'verified_at':now,'ends_by':manifest['ends_by'],'programme':{k:programme[k] for k in ('programme_id','coordinator_sha256','ceiling_usd')},
  'pricing':pricing,'config':config,'selection':selected}
 public['admission_sha256']=_hash(_canonical(public))
 return public


def _acquire(manifest):
 a=_module('study_admission');root=pathlib.Path(manifest['repository_root']).resolve()
 if root!=HERE.parents[1].resolve():raise ValueError(ERROR)
 a.verify_checkpoint(root,manifest['candidate_commit'],manifest['source_fingerprint'])
 a.verify_checkpoint(root,manifest['harness_commit'],manifest['source_fingerprint'])
 external=root.parents[1]
 helper=external/'llm-spend.sh';programme=_programme(helper,manifest['programme'])
 connection=_configuration(external/'review-followup-RULES.md')
 profile=json.loads(_read(root/'eval/privacy/live-profile.json'))
 models=json.loads(_fetch(connection.base+'/v1/models',connection.key))
 if type(models) is not dict or type(models.get('data')) is not list or any(sum(type(r) is dict and r.get('id')==name for r in models['data'])!=1 for name in ALIASES):raise ValueError(ERROR)
 info=json.loads(_fetch(connection.base+'/model/info',connection.key),parse_float=decimal.Decimal)
 if type(info) is not dict:raise ValueError(ERROR)
 metadata=_metadata(info.get('data'))
 sources={url:reviewed_source_surface(url,_fetch(url))['sha256'] for url in REVIEWED_SOURCES}
 now=datetime.datetime.now(datetime.timezone.utc).isoformat()
 public=_evaluate(manifest,root,profile,metadata,sources,programme,now=now,helper=helper)
 public['connection_binding_sha256']=_hash(_canonical({'base_url':connection.base,'key':connection.key}))
 public.pop('admission_sha256',None);public['admission_sha256']=_hash(_canonical(public))
 # Recheck shared authority and source after network and scientific recomputation.
 _programme(helper,manifest['programme']);a.verify_checkpoint(root,manifest['candidate_commit'],manifest['source_fingerprint'])
 return public,connection,str(helper)


def authorize(manifest):
 try:
  _manifest(manifest)
  return _acquire(manifest)[0]
 except Exception:raise ValueError(ERROR) from None


def main(argv):
 try:
  if len(argv)!=1 or argv[0]!='--private-fd=3' or not stat.S_ISFIFO(os.fstat(3).st_mode):raise ValueError(ERROR)
  raw=sys.stdin.buffer.read(1048577)
  if len(raw)>1048576:raise ValueError(ERROR)
  manifest=_manifest(json.loads(raw));public,connection,helper=_acquire(manifest)
  private={'admission':public,'connection':{'base_url':connection.base,'key':connection.key},'helper':helper,'profile':json.loads(_read(pathlib.Path(manifest['repository_root'])/'eval/privacy/live-profile.json'))}
  data=_canonical(private)
  if len(data)>65536:raise ValueError(ERROR)
  with os.fdopen(3,'wb') as stream:stream.write(data)
  return 0
 except Exception:
  sys.stderr.write(ERROR+'\n');return 2

if __name__=='__main__':sys.exit(main(sys.argv[1:]))
