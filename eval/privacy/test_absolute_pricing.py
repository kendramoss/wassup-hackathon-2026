#!/usr/bin/env python3
"""Synthetic absolute-billing arithmetic, never inference authority."""
import copy
import importlib.util
import pathlib
import unittest

HERE=pathlib.Path(__file__).resolve().parent
spec=importlib.util.spec_from_file_location('absolute_admission',HERE/'study_admission.py')
admission=importlib.util.module_from_spec(spec);spec.loader.exec_module(admission)

class AbsolutePricingTests(unittest.TestCase):
    def proof(self):
        return {'schema_version':2,'model':'fixture-model','resolved_models':['fixture-model'],
                'input_usd_per_million':'1','output_usd_per_million':'2',
                'outbound_output_cap':8192,
                'billing_bound':{'basis':'documented_absolute_including_thinking',
                    'input_tokens':1048576,'output_and_thinking_tokens':65536,'max_upstream_calls':1,
                    'source_url':'https://aistudio.google.com/docs/models/gemini-3.8-flash',
                    'source_sha256':'c'*64,'reasoning_included':True,
                    'multiplication_policy':'single_outbound_model_request_no_adapter_continuation'},
                'verified_at':'2026-01-01T00:00:00Z','valid_until':'2026-01-03T00:00:00Z',
                'price_basis':'worst_applicable_tier','public_source_sha256':'a'*64,
                'gateway_metadata_sha256':'b'*64}
    def bound(self,proof):
        return admission.plan_cost_bound(proof,now='2026-01-02T00:00:00Z',ends_by='2026-01-02T12:00:00Z',
                                         max_raw_attempts=2,input_upper=40000,max_output=512)
    def test_documented_billable_limit_is_separate_from_quality_request(self):
        result=self.bound(self.proof())
        self.assertEqual(result['per_raw_attempt_usd'],'1.180648')
        self.assertEqual(result['worst_case_usd'],'6758.029152')
        self.assertEqual(result['outbound_output_cap'],8192)
        self.assertEqual(result['billed_output_and_thinking_upper'],65536)
        self.assertEqual(result['billed_input_upper'],1048576)
        self.assertEqual(result['budget_status'],'UNRESERVED_NOT_AUTHORIZED')
        self.assertFalse(result['completion_affordability_guaranteed'])
    def test_partial_unbounded_or_operational_pricing_claims_refuse(self):
        changes=[('reasoning_included',False),('max_upstream_calls',0),
                 ('output_and_thinking_tokens',1),('source_sha256','bad'),
                 ('source_url','https://example.invalid/private?key=synthetic'),
                 ('multiplication_policy','unknown')]
        for key,value in changes:
            p=copy.deepcopy(self.proof());p['billing_bound'][key]=value
            with self.subTest(key=key),self.assertRaises(ValueError):self.bound(p)
        p=self.proof();p['max_output_enforced']=True
        with self.assertRaises(ValueError):self.bound(p)

if __name__=='__main__':unittest.main()
