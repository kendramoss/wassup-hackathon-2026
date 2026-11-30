#!/usr/bin/env python3
"""Prospective v2 annex wiring: raw v1 stays visible; selection and bindings need the annex."""
import copy
import hashlib
import importlib.util
import json
import pathlib
import unittest

HERE=pathlib.Path(__file__).resolve().parent

def load(name,path=None):
    spec=importlib.util.spec_from_file_location('wire_'+name,path or HERE/(name+'.py'))
    module=importlib.util.module_from_spec(spec);spec.loader.exec_module(module);return module

role=load('preservation_role');driver=load('study_driver');run=load('study_run');scoring=load('study_scoring')
PAYLOAD='On behalf of your client, Japan Tobacco International USA Inc., leaf is shipped to Germany for blending.'

def fixture(ident='wire'):
    labels=[]
    for value in ('Japan','Germany'):
        start=PAYLOAD.index(value);labels.append({'type':'country','value':value,'start':start,'end':start+len(value)})
    return {'id':ident,'payload':PAYLOAD,'payload_sha256':hashlib.sha256(PAYLOAD.encode()).hexdigest(),'planted':[],'controls':[],'preserved':labels,'expected_origin':{'country':'Germany'}}

class WiringTests(unittest.TestCase):
    def test_transport_report_keeps_raw_v1_flags_and_names_v2_gate(self):
        capture={'id':'wire','status':'answered','sinks':{'provider_request':['{"facts":"[COMPANY_x] leaf is shipped to a plant"}']},'detector_spans':[],'no_original_binary':True}
        report=driver.transport_report([fixture()],[capture])
        self.assertEqual([x['type'] for x in report['final_preserved_missing']],['country','country'])
        self.assertEqual(report['development_gate'],'NOT_MET')
        self.assertEqual(len(report['decision_fact_missing_v2']),1)
        self.assertEqual(report['decision_fact_missing_v2'][0]['label_start'],PAYLOAD.index('Germany'))
        self.assertEqual(len(report['role_annex_exclusions']),1)
        self.assertEqual(report['preservation_role_annex'],role.annex_identity())
        self.assertEqual(report['development_gate_v2'],'NOT_MET')
        legal=fixture();legal['preserved']=legal['preserved'][:1]
        clear=driver.transport_report([legal],[capture])
        self.assertEqual(len(clear['final_preserved_missing']),1)
        self.assertEqual(clear['decision_fact_missing_v2'],[])
        self.assertEqual(clear['development_gate_v2'],'transport_only_zero_known_escapes_not_utility_pass')
        self.assertEqual(clear['development_gate'],'NOT_MET')
    def test_utility_privacy_reports_v1_and_v2_decision_facts(self):
        f=fixture();f['preserved']=f['preserved'][:1]
        rows=[{'case_id':'wire','mode':m,'repeat':r,'sinks':{}} for m in scoring.MODES for r in range(3)]
        wire=[{'cell_id':'wire/%s/%d'%(m,r),'request_body':'[COMPANY_x] sells parts','response_body':'{}'} for m in scoring.MODES[1:] for r in range(3)]
        result=run.utility_privacy([f],rows,wire)
        self.assertEqual(len(result['final_preserved_missing']),6)
        self.assertEqual(result['decision_fact_missing_v2'],[])
        self.assertEqual(len(result['role_annex_exclusions']),6)
        self.assertEqual(result['preservation_role_annex'],role.annex_identity())
        f=fixture();wire=[dict(w) for w in wire]
        result=run.utility_privacy([f],rows,wire)
        self.assertEqual(len(result['decision_fact_missing_v2']),6)
    def select_inputs(self):
        case={'id':'case-a','expected_origin':{'country':'Vietnam'},'payload':'Public facts','payload_sha256':scoring.sha256(b'Public facts'),'split':'dev','kind':'utility'}
        binding={'candidate_commit':'a'*40,'harness_commit':'b'*40,'protocol_sha256':'c'*64,'config_sha256':'d'*64,'alias_sha256':scoring.alias_hash()}
        cells=[dict(case_id='case-a',mode=m,repeat=r,outcome='answered',origin='Vietnam',confidence=.8,in_scope=True,evidence_kind='gateway_model_receipt',study_binding=binding,
                    triage_route='needs_review',triage_contract=scoring.TRIAGE_CONTRACT,answer_attempt_id='a:%s:%d'%(m,r),latency_ms=2,cost_usd=.01,
                    attempts=[{'attempt_id':'a:%s:%d'%(m,r),'status':'answered','cost_usd':.01}]) for m in scoring.MODES for r in range(3)]
        report=scoring.score([case],cells,resamples=10000)
        transport={'schema_version':1,'split':'dev','mode':'automatic_tokenization','evidence_kind':'offline_actual_boundaries_fake_model','complete':True,'cases':114,'escapes':0,
                   'final_preserved_missing':[],'detector_control_or_preserved_alterations':[],'no_original_binary':True,'study_binding':binding}
        return report,transport
    def test_selection_uses_v2_only_with_exact_annex_and_every_v1_flag_accounted(self):
        report,transport=self.select_inputs()
        flag={'id':'x','type':'country'}
        v2=dict(transport,final_preserved_missing=[flag],preservation_role_annex=role.annex_identity(),decision_fact_missing_v2=[],role_annex_exclusions=[dict(flag,label_start=1,label_end=2)])
        self.assertEqual(scoring.select(report,{'automatic_tokenization':v2})['mode'],'automatic_tokenization')
        legacy=dict(transport,final_preserved_missing=[flag])
        self.assertIsNone(scoring.select(report,{'automatic_tokenization':legacy})['mode'])
        for name,patch in (('wrong_sha',{'preservation_role_annex':dict(role.annex_identity(),sha256='0'*64)}),
                           ('wrong_version',{'preservation_role_annex':dict(role.annex_identity(),version='preservation-role-annex-v3')}),
                           ('open_v2',{'decision_fact_missing_v2':[dict(flag,label_start=1,label_end=2)]}),
                           ('unaccounted',{'role_annex_exclusions':[]}),
                           ('v1_dropped',{'final_preserved_missing':[]}),
                           ('no_v1',{'final_preserved_missing':None}),
                           ('no_gate',{'decision_fact_missing_v2':None})):
            candidate=copy.deepcopy(v2);candidate.update(patch)
            if candidate['final_preserved_missing'] is None:del candidate['final_preserved_missing']
            if candidate['decision_fact_missing_v2'] is None:del candidate['decision_fact_missing_v2']
            with self.subTest(name=name):self.assertIsNone(scoring.select(report,{'automatic_tokenization':candidate})['mode'])
    def test_code_binding_and_config_bind_annex_with_v1_protocol(self):
        import subprocess
        head=subprocess.check_output(['git','-C',str(HERE.parents[1]),'rev-parse','HEAD'],text=True).strip()
        driver.validate_code_binding=lambda value:None
        binding=driver.code_binding(HERE.parents[1],head)
        effective=role.effective_protocol(binding['protocol_sha256'])
        self.assertEqual(binding['study_config']['effective_protocol'],effective)
        self.assertEqual(binding['protocol_sha256'],'5af2b6e546d31b54d0ff06e31b34addc6516263257ef166aadffe59780ce754e')
        for path in ('eval/privacy/preservation-role-annex-v2.json','eval/privacy/preservation_role.py'):self.assertIn(path,binding['files'])

if __name__=='__main__':unittest.main()
