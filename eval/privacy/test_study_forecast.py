#!/usr/bin/env python3
"""Synthetic rate/forecast/parser-hostility tests; never inference authority."""
import copy
import importlib.util
import json
import pathlib
import tempfile
import unittest
import subprocess

HERE=pathlib.Path(__file__).resolve().parent
spec=importlib.util.spec_from_file_location('forecast_admission',HERE/'study_admission.py')
admission=importlib.util.module_from_spec(spec);spec.loader.exec_module(admission)

NOW='2026-01-02T00:00:00Z'
END='2026-01-02T12:00:00Z'


def proof(alias,out_bound,**patch):
    value={'schema_version':2,'model':alias,'resolved_models':[alias],
           'input_usd_per_million':'7.20','output_usd_per_million':'36.00','outbound_output_cap':8192,
           'billing_bound':{'basis':'documented_absolute_including_thinking','input_tokens':1048576,
               'output_and_thinking_tokens':65536,'model_capability_output_tokens':out_bound,
               'billable_output_scope':'documented_normal_single_foreground_segment','max_upstream_calls':1,
               'source_url':'https://aistudio.google.com/docs/models/'+alias,'source_sha256':'c'*64,
               'reasoning_included':True,'multiplication_policy':'single_outbound_model_request_no_adapter_continuation'},
           'verified_at':'2026-01-01T00:00:00Z','valid_until':'2026-01-03T00:00:00Z',
           'price_basis':'worst_applicable_tier','public_source_sha256':'a'*64,'gateway_metadata_sha256':'b'*64}
    value.update(patch)
    return value


class RateForecastTests(unittest.TestCase):
    def profile(self):return json.loads((HERE/'live-profile.json').read_text())
    def proofs(self):return {'gemini-4-argon':proof('gemini-4-argon',1048576),'gemini-3.8-flash':proof('gemini-3.8-flash',65536)}
    def floors(self):
        floor={'input_usd_per_million':'7.20','output_usd_per_million':'36.00'}
        return {'gemini-4-argon':dict(floor),'gemini-3.8-flash':dict(floor)}
    def charges(self):
        return {'gemini-4-argon':{'input_usd_per_million':'7.20','output_usd_per_million':'36.00'},
                'gemini-3.8-flash':{'input_usd_per_million':'0.75','output_usd_per_million':'3.75'}}
    def forecast(self,profile=None,proofs=None,floors=None,charges=None,**kw):
        return admission.profile_plan_forecast(profile or self.profile(),proofs or self.proofs(),floors or self.floors(),
                                               charges or self.charges(),now=kw.get('now',NOW),ends_by=kw.get('ends_by',END))

    def test_full_forecast_uses_profile_composed_attempts_not_caller_scalar(self):
        result=self.forecast()
        self.assertEqual(result['whole_plan_raw_attempts'],33624)
        self.assertEqual(result['raw_call_bounds']['mcp-source'],1546)
        self.assertEqual(result['dominating_alias'],'gemini-4-argon')
        self.assertEqual(result['dominating_per_raw_attempt_usd'],'9.9100432')
        self.assertEqual(result['full_worst_case_sum_usd'],'333215.2925568')
        self.assertEqual(result['simultaneous_holds']['max_in_flight_hold_usd'],'39.6401728')
        self.assertEqual(result['aliases']['gemini-4-argon']['per_raw_attempt_usd'],'9.9100432')
        self.assertEqual(result['aliases']['gemini-4-argon']['model_capability_output_tokens'],1048576)
        self.assertEqual(result['full_worst_case_basis'],'whole_plan_raw_attempts_x_dominating_alias_reserve_bound')
        self.assertEqual(result['aliases']['gemini-3.8-flash']['per_raw_attempt_usd'],'9.9100432')
        self.assertNotEqual(result['whole_plan_raw_attempts'],5724)

    def test_forecast_binds_profile_hash_prices_charge_rates_and_billing_limits(self):
        result=self.forecast()
        self.assertEqual(result['profile_sha256'],admission.profile_sha256(self.profile()))
        flash=result['aliases']['gemini-3.8-flash']
        self.assertEqual(flash['pricing_sha256'],admission.plan_cost_bound(self.proofs()['gemini-3.8-flash'],now=NOW,ends_by=END,max_raw_attempts=1,input_upper=1,max_output=1)['pricing_sha256'])
        self.assertEqual((flash['charge_input_usd_per_million'],flash['charge_output_usd_per_million']),('0.75','3.75'))
        self.assertEqual((flash['reservation_input_usd_per_million'],flash['reservation_output_usd_per_million']),('7.20','36.00'))
        self.assertEqual((flash['billed_input_upper'],flash['billed_output_and_thinking_upper']),(1048576,65536))
        other=self.profile();other['quality']['planner_max_moves']=11
        with self.assertRaises(ValueError):self.forecast(profile=other)

    def test_forecast_keeps_sum_expected_spend_and_simultaneous_holds_distinct(self):
        result=self.forecast()
        self.assertEqual(result['budget_status'],'UNRESERVED_NOT_AUTHORIZED')
        self.assertFalse(result['completion_affordability_guaranteed'])
        self.assertIsNone(result['expected_spend_usd'])
        self.assertEqual(result['expected_spend_status'],'NOT_ESTIMATED')
        self.assertFalse(result['simultaneous_holds']['whole_plan_hold_required'])
        self.assertEqual(result['simultaneous_holds']['max_in_flight'],4)
        self.assertEqual(result['simultaneous_holds']['max_in_flight_hold_usd'],'39.6401728')
        self.assertEqual(result['price_provenance'],'numeric_floor_check_only_not_authenticated_provenance')
        self.assertTrue(result['b2_must_verify_fresh_metadata_and_tiers'])

    def test_reservation_below_policy_floor_alias_set_or_cap_refuses(self):
        for alias,key,value in [('gemini-4-argon','input_usd_per_million','7.19'),('gemini-3.8-flash','output_usd_per_million','35.99')]:
            proofs=self.proofs();proofs[alias][key]=value
            with self.subTest(alias=alias),self.assertRaises(ValueError):self.forecast(proofs=proofs)
        proofs=self.proofs();proofs['unapproved-model']=proof('unapproved-model',65536)
        with self.assertRaises(ValueError):self.forecast(proofs=proofs)
        proofs=self.proofs();del proofs['gemini-3.8-flash']
        with self.assertRaises(ValueError):self.forecast(proofs=proofs)
        proofs=self.proofs();proofs['gemini-4-argon']['outbound_output_cap']=4096
        with self.assertRaises(ValueError):self.forecast(proofs=proofs)
        proofs=self.proofs();proofs['gemini-4-argon']['model']='gemini-3.8-flash'
        with self.assertRaises(ValueError):self.forecast(proofs=proofs)

    def test_charge_rates_cannot_exceed_reservation_or_be_malformed(self):
        for alias,key,value in [('gemini-3.8-flash','input_usd_per_million','7.21'),('gemini-3.8-flash','output_usd_per_million','0'),
                                ('gemini-3.8-flash','output_usd_per_million','NaN'),('gemini-3.8-flash','input_usd_per_million','1_0')]:
            charges=self.charges();charges[alias][key]=value
            with self.subTest(key=key,value=value),self.assertRaises(ValueError):self.forecast(charges=charges)
        charges=self.charges();del charges['gemini-4-argon']
        with self.assertRaises(ValueError):self.forecast(charges=charges)
        floors=self.floors();floors['gemini-4-argon']['input_usd_per_million']='-1'
        with self.assertRaises(ValueError):self.forecast(floors=floors)

    def test_expired_or_future_proof_windows_refuse_forecast(self):
        for kw in [{'now':'2026-01-04T00:00:00Z','ends_by':'2026-01-04T12:00:00Z'},{'ends_by':'2026-01-03T00:00:01Z'},{'ends_by':NOW},{'now':'2025-12-31T00:00:00Z'}]:
            with self.subTest(kw=kw),self.assertRaises(ValueError):self.forecast(**kw)

    def test_synthetic_scalar_helper_is_labelled_not_final_authority(self):
        result=admission.plan_cost_bound(proof('gemini-3.8-flash',65536),now=NOW,ends_by=END,max_raw_attempts=2,input_upper=40000,max_output=512)
        self.assertEqual(result['forecast_scope'],'synthetic_scalar_compat_not_final_admission_authority')
        self.assertEqual(result['max_raw_attempts'],5724)
        v1={'schema_version':1,'model':'m','resolved_models':['m'],'input_usd_per_million':'1','output_usd_per_million':'2','max_output_enforced':True,
            'output_includes_reasoning':True,'verified_at':'2026-01-01T00:00:00Z','valid_until':'2026-01-03T00:00:00Z','price_basis':'worst_applicable_tier',
            'public_source_sha256':'a'*64,'gateway_metadata_sha256':'b'*64}
        self.assertEqual(admission.plan_cost_bound(v1,now=NOW,ends_by=END,max_raw_attempts=2,input_upper=40000,max_output=512)['forecast_scope'],
                         'synthetic_scalar_compat_not_final_admission_authority')


class StrictParserTests(unittest.TestCase):
    def v2(self,**patch):return proof('fixture-model',65536,**patch)
    def bound(self,p,**kw):
        args=dict(now=NOW,ends_by=END,max_raw_attempts=2,input_upper=40000,max_output=512);args.update(kw)
        return admission.plan_cost_bound(p,**args)
    def test_schema_version_must_be_exact_integer(self):
        for value in (2.0,True,'2',None,3):
            with self.subTest(value=value),self.assertRaises(ValueError):self.bound(self.v2(schema_version=value))
        v1={'schema_version':True,'model':'m','resolved_models':['m'],'input_usd_per_million':'1','output_usd_per_million':'2','max_output_enforced':True,
            'output_includes_reasoning':True,'verified_at':'2026-01-01T00:00:00Z','valid_until':'2026-01-03T00:00:00Z','price_basis':'worst_applicable_tier',
            'public_source_sha256':'a'*64,'gateway_metadata_sha256':'b'*64}
        for value in (True,1.0):
            with self.subTest(v1=value),self.assertRaises(ValueError):self.bound(dict(v1,schema_version=value))
        self.bound(dict(v1,schema_version=1))
    def test_hostile_rate_text_exponents_and_types_refuse(self):
        for value in (' 1','1 ','1_0','１','1e0','1E+3','0','-1','1000.000000001','1.0000000001','NaN','Infinity',1,1.5,True,None,'0x10','',"1'"):
            for key in ('input_usd_per_million','output_usd_per_million'):
                with self.subTest(key=key,value=value),self.assertRaises(ValueError):self.bound(self.v2(**{key:value}))
        self.bound(self.v2(input_usd_per_million='1000',output_usd_per_million='0.000000001'))
    def test_hostile_attempt_token_bounds_refuse(self):
        for kw in ({'max_raw_attempts':True},{'max_raw_attempts':0},{'max_raw_attempts':8193},{'max_raw_attempts':2.0},
                   {'input_upper':True},{'input_upper':1048577},{'max_output':8193},{'max_output':0},{'max_output':512.0}):
            with self.subTest(kw=kw),self.assertRaises(ValueError):self.bound(self.v2(),**kw)
    def test_hostile_time_windows_refuse(self):
        for kw in ({'now':'2026-01-02T00:00:00'},{'ends_by':'2026-01-02T12:00:00+08:00'},{'now':'2026-01-02T12:00:00Z'},
                   {'ends_by':'2026-01-03T00:00:01Z'},{'now':'2026-01-05T00:00:00Z','ends_by':'2026-01-05T01:00:00Z'},
                   {'now':'2025-12-31T23:59:59Z'},{'now':None},{'ends_by':20260102}):
            with self.subTest(kw=kw),self.assertRaises(ValueError):self.bound(self.v2(),**kw)
        for key,value in (('verified_at','2026-01-02T00:00:01Z'),('verified_at','2025-12-29T00:00:00Z'),('valid_until','2026-01-03T00:00:00')):
            with self.subTest(key=key),self.assertRaises(ValueError):self.bound(self.v2(**{key:value}))
    def test_selection_schema_version_must_be_integer_two(self):
        with tempfile.TemporaryDirectory(prefix='forecast-selection-') as tmp:
            root=pathlib.Path(tmp)
            def git(*a):return subprocess.check_output(['git','-C',str(root),*a],stderr=subprocess.DEVNULL,text=True).strip()
            git('init','-q');git('config','user.name','Synthetic');git('config','user.email','f@example.invalid')
            (root/'backend').mkdir();(root/'backend/code.go').write_text('package f\n')
            git('add','.');git('commit','-qm','code');code=git('rev-parse','HEAD')
            data={'schema_version':2.0,'split':'dev','mode':'automatic_tokenization','candidate_commit':code,'harness_commit':code,
                  'protocol_sha256':'a'*64,'config_sha256':'b'*64,'alias_sha256':'c'*64,'dev_receipts_sha256':'d'*64}
            (root/'selection.json').write_text(json.dumps(data))
            git('add','.');git('commit','-qm','selection');commit=git('rev-parse','HEAD')
            digest=admission.sha256((root/'selection.json').read_bytes())
            with self.assertRaises(ValueError):admission.read_committed_selection(root,commit,'selection.json',digest)


if __name__=='__main__':unittest.main()
