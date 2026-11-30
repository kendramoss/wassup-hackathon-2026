#!/usr/bin/env python3
"""Synthetic admission controls; never model evidence or real programme activity."""
import copy
import datetime
import html
import importlib.util
import json
import pathlib
import subprocess
import tempfile
import unittest
from unittest import mock

HERE=pathlib.Path(__file__).resolve().parent
spec=importlib.util.spec_from_file_location('admission',HERE/'study_admission.py')
a=importlib.util.module_from_spec(spec);spec.loader.exec_module(a)

OLD_DEV1_CONFIG='''{"alias_sha256":"7153cf825d0829dac9b5418fad980b73bf6fc7affded08e5fdd973ec52c50592","execution_contract":"complete_grid_three_modes_three_repeats_fresh_raw_attempts_v1","profile_sha256":"4cd5909fa7d51d08f648d28f91ca022cb35d4756234afd72276db67316f2d225","protocol_sha256":"5af2b6e546d31b54d0ff06e31b34addc6516263257ef166aadffe59780ce754e","public_sources":{"https://aistudio.google.com/docs/long-decode":"a23174377b3034954a84f4af7be3fe930bb2a75b5da54e7c779b23462d8fbf8a","https://aistudio.google.com/docs/models/gemini-3.8-flash":"586a8c17a6e5e8659b4f2bcd270fc171b17e283905963c687d7c1f402f2875f9","https://aistudio.google.com/docs/models/gemini-4-argon":"d875c7a2f6b0a54523a0b0625b9bb3989a11558952fa51d251cf0f9a64e9152b","https://aistudio.google.com/docs/pricing":"25c38f04bee177640f35fa4dc8b88bdd5c140574bd500fd91110d18b476160db","https://aistudio.google.com/docs/thinking":"a964d5cf09c78e857929495388c4b425bfe1901f83f415b2c6239fd8130d2588","https://docs.litellm.ai/docs/providers/gemini":"2cea46beccc192ff5c93142b7076fa598f67dcd2b68c601c31583bc4b6db1691"},"rates_and_limits":{"gemini-3.8-flash":{"billed_input_upper":1048576,"billed_output_and_thinking_upper":65536,"charge_input_usd_per_million":"1.35","charge_output_usd_per_million":"6.75","outbound_output_cap":8192,"per_raw_attempt_usd":"9.9100432","policy_floor_input_usd_per_million":"7.2","policy_floor_output_usd_per_million":"36","reservation_input_usd_per_million":"7.2","reservation_output_usd_per_million":"36"},"gemini-4-argon":{"billed_input_upper":1048576,"billed_output_and_thinking_upper":1048576,"charge_input_usd_per_million":"3.6","charge_output_usd_per_million":"18","outbound_output_cap":8192,"per_raw_attempt_usd":"45.2994832","policy_floor_input_usd_per_million":"7.2","policy_floor_output_usd_per_million":"36","reservation_input_usd_per_million":"7.2","reservation_output_usd_per_million":"36"}},"response_identity_policy":"exact_requested_alias_or_metadata_upstream_id","source_default_client_timeouts":"primary_and_shared30_engine_fallback60_not_measured_deployed_configuration","supplement_execution_sha256":"27c2283d4e91b92ac9b1f01d327daa8f79e6358e9aca4fda3aa36df117bb5a10"}'''

class LiveAdmissionTests(unittest.TestCase):
 def module(self):
  try:
   result=a._sibling('live_admission')
   result.APPROVED_REFERENCE_CONTEXT_SHA256=result._hash(b'Approved study gateway configuration: `<approved-reference>`')
   return result
  except FileNotFoundError:
   try:a.authorize_live({'phase':'dev','verified_fixture_authority':'not_a_boolean_admission'})
   except ValueError:self.fail('valid authority path is still an unconditional refusal')
 def test_closed_metadata_rejects_ambiguous_alias_and_continuation(self):
  m=self.module();rows=self.metadata()
  self.assertEqual(set(m._metadata(rows)),{'gemini-4-argon','gemini-3.8-flash'})
  for bad in [rows+rows[:1],rows[:1],copy.deepcopy(rows)]:
   if len(bad)==2:bad[0]['model_info']['supports_continuation']=True
   with self.assertRaises(ValueError):m._metadata(bad)
 def metadata(self):
  return [{'model_name':name,'litellm_params':{'model':'vertex_ai/'+name},'model_info':{
   'input_cost_per_token':ip,'output_cost_per_token':op,'max_input_tokens':1048576,
   'max_output_tokens':out}} for name,ip,op,out in [('gemini-4-argon','0.000002','0.000010',1048576),('gemini-3.8-flash','0.00000075','0.00000375',65536)]]
 def test_source_bound_prices_cover_window_and_bind_all_inputs(self):
  m=self.module();meta=m._metadata(self.metadata());profile=json.loads((HERE/'live-profile.json').read_bytes())
  sources={u:h for u,h in m.REVIEWED_SOURCES.items()}
  result=m._pricing(profile,meta,sources,now='2026-11-30T00:00:00Z',ends_by='2026-12-01T12:00:00Z')
  self.assertEqual(result['charge_rates']['gemini-4-argon']['input_usd_per_million'],'7.2')
  self.assertEqual(result['charge_rates']['gemini-3.8-flash']['input_usd_per_million'],'1.35')
  self.assertEqual(result['forecast']['whole_plan_raw_attempts'],33624)
  self.assertEqual(result['forecast']['budget_status'],'UNRESERVED_NOT_AUTHORIZED')
  for patch in [dict(sources,**{next(iter(sources)):'0'*64}),{}]:
   with self.assertRaises(ValueError):m._pricing(profile,meta,patch,now='2026-11-30T00:00:00Z',ends_by='2026-12-01T12:00:00Z')
  expensive=self.metadata();expensive[0]['model_info']['input_cost_per_token_above_200k_tokens']='0.000050'
  with self.assertRaises(ValueError):m._pricing(profile,m._metadata(expensive),sources,now='2026-11-30T00:00:00Z',ends_by='2026-12-01T12:00:00Z')
  broken=copy.deepcopy(meta);broken['gemini-3.8-flash']['input_usd_per_million']='0.000001'
  with self.assertRaises(ValueError):m._pricing(profile,broken,sources,now='2026-11-30T00:00:00Z',ends_by='2026-12-01T12:00:00Z')
 def test_refreshed_litellm_source_accepts_only_the_new_reviewed_pin(self):
  m=self.module();url='https://docs.litellm.ai/docs/providers/gemini'
  current='2af6a1eb985f5ffba09addf3bb095352e9f4e0d891af62786d93af03b0eaf038'
  previous=json.loads(OLD_DEV1_CONFIG)['public_sources']
  sources=dict(m.REVIEWED_SOURCES);sources[url]=current
  profile=json.loads((HERE/'live-profile.json').read_bytes());meta=m._metadata(self.metadata())
  try:result=m._pricing(profile,meta,sources,now='2026-11-30T00:00:00Z',ends_by='2026-12-01T12:00:00Z')
  except ValueError:self.fail('the newly reviewed exact LiteLLM source must be admitted')
  for changed in (previous[url],'0'*64):
   stale=dict(sources);stale[url]=changed
   with self.assertRaises(ValueError):m._pricing(profile,meta,stale,now='2026-11-30T00:00:00Z',ends_by='2026-12-01T12:00:00Z')
  self.assertNotIn(url,m.REVIEWED_MARKDOWN_URLS)
  self.assertEqual({u:h for u,h in m.REVIEWED_SOURCES.items() if u!=url},{u:h for u,h in previous.items() if u!=url})
  self.assertEqual(result['forecast']['simultaneous_holds']['max_in_flight_hold_usd'],'39.6401728')
  self.assertIn('gateway_internal_retries_and_continuations_not_attested',result['contract_assumptions'])
 def test_billable_segment_replaces_capability_hold_without_quality_or_capability_change(self):
  m=self.module();meta=m._metadata(self.metadata());profile=json.loads((HERE/'live-profile.json').read_bytes())
  self.assertEqual(meta['gemini-4-argon']['max_output_tokens'],1048576)
  sources=dict(m.REVIEWED_SOURCES)
  result=m._pricing(profile,meta,sources,now='2026-11-30T00:00:00Z',ends_by='2026-12-01T12:00:00Z')
  for alias in m.ALIASES:
   bound=result['proofs'][alias]['billing_bound']
   self.assertEqual((bound['output_and_thinking_tokens'],bound['input_tokens']),(65536,1048576))
   self.assertEqual(bound['billable_output_scope'],'documented_normal_single_foreground_segment')
   self.assertEqual(result['proofs'][alias]['outbound_output_cap'],8192)
   self.assertEqual(result['forecast']['aliases'][alias]['per_raw_attempt_usd'],'9.9100432')
  self.assertEqual(result['proofs']['gemini-4-argon']['billing_bound']['model_capability_output_tokens'],1048576)
  self.assertEqual(result['proofs']['gemini-3.8-flash']['billing_bound']['model_capability_output_tokens'],65536)
  self.assertEqual(result['forecast']['simultaneous_holds']['max_in_flight_hold_usd'],'39.6401728')
  self.assertEqual(result['forecast']['whole_plan_raw_attempts'],33624)
  self.assertFalse(result['forecast']['completion_affordability_guaranteed'])
  self.assertIn('gateway_internal_retries_and_continuations_not_attested',result['contract_assumptions'])
  self.assertNotIn('141.55776',json.dumps(result))
  short=self.metadata();short[0]['model_info']['max_output_tokens']=65536
  with self.assertRaises(ValueError):m._metadata(short)
 def test_whole_logical_artifact_capacity_is_64mib_while_per_artifact_inspection_is_unchanged(self):
  import inspect
  m=self.module();scoring=m._module('study_scoring')
  self.assertEqual(m.LOGICAL_ARTIFACT_LIMIT,64*1024*1024)
  source=inspect.getsource(m._dev_selection)
  self.assertNotIn('33554432',source)
  self.assertEqual(source.count('LOGICAL_ARTIFACT_LIMIT'),3)
  contract=scoring.NORMALIZATION_CONTRACT
  self.assertEqual((contract['string_bytes'],contract['inspected_text_bytes'],contract['nodes'],contract['structural_depth'],contract['encoded_layers']),(4*1024*1024,32*1024*1024,100000,64,8))
  with tempfile.TemporaryDirectory() as d:
   root=pathlib.Path(d);root.chmod(0o700)
   for size,ok in ((40*1024*1024,True),(64*1024*1024,True),(64*1024*1024+1,False)):
    path=root/'artifact.jsonl'
    with open(path,'wb') as stream:stream.write(b'x'*(size-1)+b'\n')
    path.chmod(0o600)
    if ok:self.assertEqual(len(m._read(path,m.LOGICAL_ARTIFACT_LIMIT)),size)
    else:
     with self.assertRaises(ValueError):m._read(path,m.LOGICAL_ARTIFACT_LIMIT)
    path.unlink()
 def test_v2_effective_protocol_binds_annex_and_actual_old_dev1_metadata_cannot_promote(self):
  m=self.module();root,manifest,helper,sources,fetch=self.fixture_repository(m);role=m._module('preservation_role')
  old=json.loads(OLD_DEV1_CONFIG);self.assertEqual(m._hash(m._canonical(old)),'4ec67353cf0ccef9f3954694783e63da43e1293a08e0c9de3e115c71a37d3acf')
  self.assertNotIn('effective_protocol',old);self.assertEqual(old['rates_and_limits']['gemini-4-argon']['billed_output_and_thinking_upper'],1048576)
  with mock.patch.object(m,'HERE',root/'eval/privacy'),mock.patch.object(m,'REVIEWED_SOURCES',sources),mock.patch.object(m,'_fetch',side_effect=fetch):
   admitted=m.authorize(manifest)
  config=admitted['config'];binding=admitted['study_binding']
  self.assertEqual(config['effective_protocol'],role.effective_protocol(manifest['protocol_sha256']))
  self.assertEqual(config['effective_protocol']['v1_protocol_sha256'],binding['protocol_sha256'])
  self.assertNotEqual(binding['config_sha256'],m._hash(m._canonical(old)))
  for alias in m.ALIASES:self.assertEqual(config['rates_and_limits'][alias]['billed_output_and_thinking_upper'],65536)
  stale=dict(binding,config_sha256=m._hash(m._canonical(old)),schema_version=2,split='dev',mode='automatic_tokenization',assay_validity_contract='x',dev_receipts_sha256='a'*64,dev_wire_sha256='b'*64,dev_transport_sha256='c'*64,dev_execution_sha256='d'*64)
  path=root/'eval/privacy/selection.json';path.write_text(json.dumps(stale))
  subprocess.run(['git','-C',str(root),'add','.'],check=True,stdout=subprocess.DEVNULL);subprocess.run(['git','-C',str(root),'commit','-qm','synthetic old dev1 selection'],check=True,stdout=subprocess.DEVNULL)
  commit=subprocess.check_output(['git','-C',str(root),'rev-parse','HEAD'],text=True).strip()
  request={'commit':commit,'path':'eval/privacy/selection.json','sha256':a.sha256(path.read_bytes()),'evidence_directory':str(root/'missing')}
  def never(*args,**kw):raise AssertionError('old DEV1 evidence was read')
  with mock.patch.object(m,'HERE',root/'eval/privacy'),mock.patch.object(m,'_read',side_effect=never):
   with self.assertRaises(ValueError):m._dev_selection(root,request,binding,config,helper)
 def test_actual_temporary_programme_status_not_copied_balance(self):
  m=self.module()
  with tempfile.TemporaryDirectory() as d:
   root=pathlib.Path(d);ledger=root/'spend.jsonl';ledger.write_text('{"usd":1,"note":"synthetic"}\n');ledger.chmod(0o600)
   module=root/'llm-budget-coordinator.py';module.write_bytes((HERE/'programme_budget.py').read_bytes());module.chmod(0o600)
   helper=root/'llm-spend.sh';helper.write_text('#!/bin/sh\nexec python3 -I "$(dirname "$0")/llm-budget-coordinator.py" "'+str(ledger)+'" "$@"\n');helper.chmod(0o700)
   status=json.loads(subprocess.check_output([str(helper),'status']))
   expected={'programme_id':status['programme_id'],'coordinator_sha256':a.sha256(module.read_bytes())}
   with self.assertRaises(ValueError):m._programme(helper,expected)
   auth={'schema_version':1,'calls_authorized':True,'programme_id':status['programme_id'],'ceiling_usd':'1000','reviewed_coordinator_sha256':expected['coordinator_sha256'],'review_receipt_sha256':'a'*64}
   p=pathlib.Path(str(ledger)+'.authorization.json');p.write_text(json.dumps(auth));p.chmod(0o600)
   self.assertEqual(m._programme(helper,expected)['scope'],'programme')
   with self.assertRaises(ValueError):m._programme(helper,dict(expected,coordinator_sha256='0'*64))
   self.assertFalse(pathlib.Path(str(ledger)+'.sqlite3').exists())
 def test_configuration_comes_only_from_named_reference(self):
  m=self.module()
  with tempfile.TemporaryDirectory() as d:
   root=pathlib.Path(d);env=root/'synthetic.env';env.write_text('LITELLM_BASE_URL="https://approved-fixture.example.invalid/v1"\nLITELLM_API_KEY="synthetic-fixture-key"\n');env.chmod(0o600)
   rules=root/'review-followup-RULES.md';rules.write_text('Approved study gateway configuration: `'+str(env)+'`')
   got=m._configuration(rules)
   self.assertEqual(got.base,'https://approved-fixture.example.invalid')
   self.assertNotIn('synthetic-fixture-key',repr(got))
   for url in ['http://approved-fixture.example.invalid','https://localhost','https://approved-fixture.example.invalid/?q=bad','https://user:pass@approved-fixture.example.invalid']:
    env.write_text('LITELLM_BASE_URL='+url+'\nLITELLM_API_KEY=synthetic-fixture-key\n')
    with self.assertRaises(ValueError):m._configuration(rules)
 def test_manifest_and_phase_refuse_bools_and_fake_reserved_evidence(self):
  m=self.module()
  for bad in [{},{'allow_model_calls':True},{'phase':'reserved','calls_authorized':True},{'schema_version':True}]:
   with self.assertRaises(ValueError):m.authorize(bad)
  for state in ['ABORTED_BUDGET','INCOMPLETE','COMPLETE']:
   with self.assertRaises(ValueError):m._validate_execution({'execution_status':state,'evidence_kind':'offline_fake_not_model_accuracy'}, {})

 def test_complete_label_without_paid_run_identity_is_not_execution_authority(self):
  m=self.module()
  value={'execution_status':'COMPLETE','execution_eligible':True,'evidence_kind':'gateway_model_receipt','phase':'dev','study_binding':{}}
  with self.assertRaises(ValueError):m._validate_execution(value,{})
 def fixture_repository(self,m):
  tmp=tempfile.TemporaryDirectory(prefix='privacy-live-synthetic-');self.addCleanup(tmp.cleanup)
  base=pathlib.Path(tmp.name);root=base/'wt/repo';folder=root/'eval/privacy';folder.mkdir(parents=True)
  for name in ['preservation_role.py','preservation-role-annex-v2.json','live_admission.py','study_admission.py','study_profile.py','study_scoring.py','absolute_pricing.py','study_driver.py','programme_budget.py','live-profile.json','protocol.json','supplement-execution.json']:(folder/name).write_bytes((HERE/name).read_bytes())
  (folder/'fixtures').mkdir();(folder/'fixtures/utility-dev.jsonl').write_bytes((HERE/'fixtures/utility-dev.jsonl').read_bytes())
  (root/'backend').mkdir();(root/'backend/code.go').write_text('package fixture\n');(root/'.gitignore').write_text('__pycache__/\n')
  ledger=base/'spend.jsonl';ledger.write_text('{"usd":1,"note":"synthetic"}\n');ledger.chmod(0o600)
  module=base/'llm-budget-coordinator.py';module.write_bytes((HERE/'programme_budget.py').read_bytes());module.chmod(0o600)
  helper=base/'llm-spend.sh';helper.write_text('#!/bin/sh\nL="'+str(ledger)+'"\nexec python3 -I "$(dirname "$0")/llm-budget-coordinator.py" "$L" "$@"\n');helper.chmod(0o700)
  status=json.loads(subprocess.check_output([str(helper),'status']))
  auth={'schema_version':1,'calls_authorized':True,'programme_id':status['programme_id'],'ceiling_usd':'1000','reviewed_coordinator_sha256':a.sha256(module.read_bytes()),'review_receipt_sha256':'a'*64}
  p=pathlib.Path(str(ledger)+'.authorization.json');p.write_text(json.dumps(auth));p.chmod(0o600)
  env=base/'synthetic.env';env.write_text('LITELLM_BASE_URL=https://example.invalid\nLITELLM_API_KEY=synthetic-fixture-key\n');env.chmod(0o600)
  (base/'review-followup-RULES.md').write_text('Approved study gateway configuration: `'+str(env)+'`')
  def git(*args):return subprocess.check_output(['git','-C',str(root),*args],stderr=subprocess.DEVNULL,text=True).strip()
  git('init','-q');git('config','user.name','Synthetic Fixture');git('config','user.email','fixture@example.invalid');git('add','.');git('commit','-qm','synthetic frozen source')
  sha=git('rev-parse','HEAD');now=datetime.datetime.now(datetime.timezone.utc)
  manifest={'schema_version':1,'repository_root':str(root),'phase':'dev','run_id':'synthetic-run','candidate_commit':sha,'harness_commit':sha,'source_fingerprint':a.source_fingerprint(root,sha),'protocol_sha256':a.sha256((folder/'protocol.json').read_bytes()),'profile_sha256':a.profile_sha256(json.loads((folder/'live-profile.json').read_bytes())),'ends_by':(now+datetime.timedelta(hours=1)).isoformat(),'programme':{'programme_id':status['programme_id'],'coordinator_sha256':auth['reviewed_coordinator_sha256']}}
  def content(url):
   prefix=m._SOURCE_HEADER+'\n' if url in m.REVIEWED_MARKDOWN_URLS else ''
   return (prefix+'Synthetic public source '+url+'\n').encode()
  sources={url:a.sha256(content(url)) for url in m.REVIEWED_SOURCES}
  def fetch(url,key=None):
   if url.endswith('/v1/models'):return json.dumps({'data':[{'id':x} for x in m.ALIASES]}).encode()
   if url.endswith('/model/info'):return json.dumps({'data':self.metadata()}).encode()
   if url in m.REVIEWED_MARKDOWN_URLS:return ('<html><noscript><pre>'+html.escape(content(url).decode())+'</pre></noscript></html>').encode()
   return content(url)
  return root,manifest,helper,sources,fetch
 def test_actual_paid_temporary_receipts_not_fabricated_identifiers(self):
  m=self.module();root,manifest,helper,sources,fetch=self.fixture_repository(m)
  ledger=m._module('programme_budget').ProgrammeLedger(root.parents[1]/'spend.jsonl')
  reservation=ledger.reserve('0.01','synthetic-run','U-D-fixture/original/0')['reservation_id']
  ledger.mark_sent(reservation);ledger.settle(reservation,'0.001')
  wire=[{'programme_reservation_id':reservation,'cell_id':'U-D-fixture/original/0','cost_nanos':1000000}]
  m._programme_receipts(helper,{'run_id':'synthetic-run'},wire)
  for bad in [dict(wire[0],programme_reservation_id='reservation_'+'0'*32),dict(wire[0],cost_nanos=1),dict(wire[0],cell_id='different')]:
   with self.assertRaises(ValueError):m._programme_receipts(helper,{'run_id':'synthetic-run'},[bad])
  with self.assertRaises(ValueError):m._programme_receipts(helper,{'run_id':'other-run'},wire)
 def test_actual_authorize_valid_dev_and_source_tamper_wrong_phase_refusal(self):
  m=self.module();root,manifest,helper,sources,fetch=self.fixture_repository(m)
  with mock.patch.object(m,'HERE',root/'eval/privacy'),mock.patch.object(m,'REVIEWED_SOURCES',sources),mock.patch.object(m,'_fetch',side_effect=fetch):
   result=m.authorize(manifest)
   self.assertEqual(result['status'],'ADMITTED_NOT_SENT')
   self.assertEqual(result['phase'],'dev')
   self.assertEqual(len(result['admission_sha256']),64)
   self.assertNotIn('synthetic-fixture-key',json.dumps(result))
   (root/'evidence.json').write_text('{"synthetic_data_only":true}')
   subprocess.run(['git','-C',str(root),'add','.'],check=True,stdout=subprocess.DEVNULL)
   subprocess.run(['git','-C',str(root),'commit','-qm','synthetic data-only descendant'],check=True,stdout=subprocess.DEVNULL)
   self.assertEqual(m.authorize(manifest)['study_binding'],result['study_binding'])
   for alias in m.ALIASES:self.assertIn('pricing_sha256',result['pricing']['forecast']['aliases'][alias])
   bad=dict(manifest,phase='reserved',selection={'commit':manifest['candidate_commit'],'path':'eval/privacy/missing.json','sha256':'a'*64,'evidence_directory':str(root/'missing')})
   with self.assertRaises(ValueError):m.authorize(bad)
   (root/'backend/code.go').write_text('package dirty\n')
   with self.assertRaises(ValueError):m.authorize(manifest)

 def test_legacy_driver_forwards_complete_admission_not_boolean_authority(self):
  m=self.module();driver=m._module('study_driver')
  class Authority:
   def authorize_live(self,value):return {'validated_by_authority':value['sentinel']}
  with mock.patch.object(driver,'_admission',Authority(),create=True):
   self.assertEqual(driver.authorize_live({'sentinel':'synthetic-admission-fixture'}),{'validated_by_authority':'synthetic-admission-fixture'})
 def test_reserved_requires_committed_recomputed_complete_paid_dev(self):
  m=self.module();root,manifest,helper,sources,fetch=self.fixture_repository(m)
  with mock.patch.object(m,'HERE',root/'eval/privacy'),mock.patch.object(m,'REVIEWED_SOURCES',sources),mock.patch.object(m,'_fetch',side_effect=fetch):
   admitted=m.authorize(manifest);binding=admitted['study_binding'];scoring=m._module('study_scoring');driver=m._module('study_driver')
   fixtures=driver.load_dev(root/'eval/privacy','utility-dev.jsonl')
   ledger=m._module('programme_budget').ProgrammeLedger(root.parents[1]/'spend.jsonl')
   wire=[];rows=[]
   for fixture in fixtures:
    for mode in scoring.MODES:
     for repeat in range(3):
      cell=fixture['id']+'/'+mode+'/'+str(repeat);ident='synthetic_'+str(len(wire))
      reservation=ledger.reserve('0.01',manifest['run_id'],cell)['reservation_id'];ledger.mark_sent(reservation);ledger.settle(reservation,'0.001')
      wire.append({'id':ident,'cell_id':cell,'programme_reservation_id':reservation,'cost_nanos':1000000,'status':'answered','evidence_kind':'gateway_model_receipt','admission_sha256':admitted['admission_sha256']})
      rows.append({'case_id':fixture['id'],'mode':mode,'repeat':repeat,'origin':fixture['expected_origin']['country'],'confidence':0.7,'in_scope':True,'regime':'general','triage_contract':scoring.TRIAGE_CONTRACT,'triage_route':'needs_review','outcome':'answered','latency_ms':1,'cost_usd':0.001,'attempts':[{'attempt_id':ident,'status':'answered','cost_usd':0.001}],'answer_attempt_id':ident,'evidence_kind':'gateway_model_receipt','study_binding':binding})
   directory=root.parents[1]/'synthetic-dev';directory.mkdir(mode=0o700)
   run={'execution_status':'COMPLETE','execution_eligible':True,'evidence_kind':'gateway_model_receipt','phase':'dev','run_id':manifest['run_id'],'admission_sha256':admitted['admission_sha256'],'study_binding':binding,'config':admitted['config']}
   transport={mode:{'schema_version':1,'split':'dev','mode':mode,'evidence_kind':'offline_actual_boundaries_fake_model','study_binding':binding,'cases':114,'complete':True,'no_original_binary':True,'escapes':0,'final_preserved_missing':[],'detector_control_or_preserved_alterations':[]} for mode in scoring.MODES[1:]}
   contents={'run.json':json.dumps(run).encode(),'transport.json':json.dumps(transport).encode(),'utility.jsonl':b'\n'.join(json.dumps(row).encode() for row in rows)+b'\n','attempts.jsonl':b'\n'.join(json.dumps(row).encode() for row in wire)+b'\n'}
   for name,raw in contents.items():p=directory/name;p.write_bytes(raw);p.chmod(0o600)
   selection=dict(binding,schema_version=2,split='dev',mode='automatic_tokenization',assay_validity_contract=scoring.ASSAY_VALIDITY_CONTRACT,
    dev_receipts_sha256=a.sha256(contents['utility.jsonl']),dev_wire_sha256=a.sha256(contents['attempts.jsonl']),dev_transport_sha256=a.sha256(contents['transport.json']),dev_execution_sha256=a.sha256(contents['run.json']))
   path=root/'eval/privacy/selection.json';path.write_text(json.dumps(selection))
   subprocess.run(['git','-C',str(root),'add','.'],check=True,stdout=subprocess.DEVNULL);subprocess.run(['git','-C',str(root),'commit','-qm','synthetic committed selection'],check=True,stdout=subprocess.DEVNULL)
   commit=subprocess.check_output(['git','-C',str(root),'rev-parse','HEAD'],text=True).strip()
   reserved=dict(manifest,phase='reserved',run_id='synthetic-reserved',selection={'commit':commit,'path':'eval/privacy/selection.json','sha256':a.sha256(path.read_bytes()),'evidence_directory':str(directory)})
   result=m.authorize(reserved)
   self.assertEqual(result['selection']['mode'],'automatic_tokenization')
   self.assertEqual(result['selection']['selection_commit'],commit)
   mixed=copy.deepcopy(rows)
   mixed[0]['attempts'],mixed[1]['attempts']=mixed[1]['attempts'],mixed[0]['attempts']
   mixed[0]['answer_attempt_id'],mixed[1]['answer_attempt_id']=mixed[1]['answer_attempt_id'],mixed[0]['answer_attempt_id']
   mixed_raw=b'\n'.join(json.dumps(row).encode() for row in mixed)+b'\n'
   (directory/'utility.jsonl').write_bytes(mixed_raw)
   altered=dict(selection,dev_receipts_sha256=a.sha256(mixed_raw));path.write_text(json.dumps(altered))
   subprocess.run(['git','-C',str(root),'add','.'],check=True,stdout=subprocess.DEVNULL);subprocess.run(['git','-C',str(root),'commit','-qm','synthetic crossed attempt binding'],check=True,stdout=subprocess.DEVNULL)
   crossed=dict(reserved,selection=dict(reserved['selection'],commit=subprocess.check_output(['git','-C',str(root),'rev-parse','HEAD'],text=True).strip(),sha256=a.sha256(path.read_bytes())))
   with self.assertRaises(ValueError):m.authorize(crossed)
   (directory/'utility.jsonl').write_bytes(contents['utility.jsonl'])
   (directory/'attempts.jsonl').write_bytes(contents['attempts.jsonl'].replace(b'gateway_model_receipt',b'offline_fake_receipt'))
   with self.assertRaises(ValueError):m.authorize(reserved)

if __name__=='__main__':unittest.main()
