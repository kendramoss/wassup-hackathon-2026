#!/usr/bin/env python3
"""Source-bound quality profile and composed call-budget tests; no providers."""
import importlib.util
import json
import pathlib
import unittest

HERE=pathlib.Path(__file__).resolve().parent
spec=importlib.util.spec_from_file_location('study_profile',HERE/'study_profile.py')
profile=importlib.util.module_from_spec(spec);spec.loader.exec_module(profile)

class ProfileTests(unittest.TestCase):
    def value(self):return json.loads((HERE/'live-profile.json').read_text())
    def test_actual_quality_toggles_are_not_replaced_by_recording_defaults(self):
        result=profile.validate_profile(self.value())
        self.assertEqual(result['quality']['engine_output_tokens'],8000)
        self.assertTrue(result['quality']['verifier_panel'])
        self.assertTrue(result['quality']['near_miss_advice'])
        self.assertTrue(result['quality']['follow_advice'])
        self.assertEqual(result['models']['agent'],'gemini-3.8-flash')
        self.assertEqual(result['quality']['privacy_lease_seconds'],1800)
    def test_composed_raw_attempt_bound_covers_tools_panels_advice_and_fallback(self):
        bounds=profile.raw_call_bounds(self.value())
        self.assertEqual(bounds['general'],2)
        self.assertEqual(bounds['verifier_task'],108)
        self.assertEqual(bounds['planner_search'],1448)
        self.assertEqual(bounds['planner'],1450)
        self.assertEqual(bounds['chat'],98)
        self.assertEqual(bounds['mcp-source'],1546)
        self.assertEqual(bounds['media'],6)
        self.assertEqual(bounds['whole_plan_raw_attempts'],33624)
    def test_unknown_alias_quality_cut_or_unbounded_policy_refuses(self):
        for group,key,value in [('quality','engine_output_tokens',512),('quality','engine_attempts',0),
                                ('quality','shared_retries',1000000),('models','fallback','unapproved-model')]:
            p=self.value();p[group][key]=value
            with self.subTest(key=key),self.assertRaises(ValueError):profile.validate_profile(p)
        p=self.value();p['request_contract']='unbounded-auto-continuation'
        with self.assertRaises(ValueError):profile.validate_profile(p)

if __name__=='__main__':unittest.main()
