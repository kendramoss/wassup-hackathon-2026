#!/usr/bin/env python3
"""Focused synthetic boundary regressions; no real credentials, requests or funds."""
import copy
import importlib.util
import json
import pathlib
import re
import tempfile
import unittest
from unittest import mock

HERE=pathlib.Path(__file__).resolve().parent

def module():
 spec=importlib.util.spec_from_file_location('fix1_live',HERE/'live_admission.py')
 m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
 return m

DIRECTIVE='Approved study gateway configuration: `<approved-reference>`'

def pin(m):return mock.patch.object(m,'APPROVED_REFERENCE_CONTEXT_SHA256',m._hash(DIRECTIVE.encode()),create=True)
def rule(path):return 'Approved study gateway configuration: `'+str(path)+'`\n'
def credential(path,base='https://approved-fixture.example.invalid'):
 path.write_text('LITELLM_BASE_URL='+base+'\nLITELLM_API_KEY=synthetic-fix1-key\n');path.chmod(0o600)

class ApprovedReferenceTests(unittest.TestCase):
 def test_missing_or_unreadable_approved_never_selects_unrelated_survivor(self):
  for unreadable in (False,True):
   with self.subTest(unreadable=unreadable),tempfile.TemporaryDirectory() as d:
    m=module();root=pathlib.Path(d);approved=root/'approved.env';other=root/'unrelated.env';credential(other,'https://unrelated-fixture.example.invalid')
    if unreadable:credential(approved)
    rules=root/'rules.md';rules.write_text(rule(approved)+'Unrelated archived configuration: `'+str(other)+'`\n')
    original=m._read;opened=[]
    def read(path,*args):
     path=pathlib.Path(path);opened.append(path)
     if unreadable and path==approved:raise PermissionError('synthetic refusal')
     return original(path,*args)
    with pin(m),mock.patch.object(m,'_read',side_effect=read):
     with self.assertRaises(ValueError):m._configuration(rules)
    self.assertNotIn(other,opened,'unrelated reference was opened before approved identity was established')
 def test_existing_approved_opens_only_approved_file(self):
  with tempfile.TemporaryDirectory() as d:
   m=module();root=pathlib.Path(d);approved=root/'approved.env';other=root/'unrelated.txt';credential(approved);other.write_text('not a gateway configuration')
   rules=root/'rules.md';rules.write_text(rule(approved)+'Unrelated archive: `'+str(other)+'`\n')
   original=m._read;opened=[]
   def read(path,*args):opened.append(pathlib.Path(path));return original(path,*args)
   with pin(m),mock.patch.object(m,'_read',side_effect=read):self.assertEqual(m._configuration(rules).base,'https://approved-fixture.example.invalid')
   self.assertEqual(opened,[rules,approved])
 def test_ambiguous_approved_directives_refuse_before_configuration_reads(self):
  with tempfile.TemporaryDirectory() as d:
   m=module();root=pathlib.Path(d);first=root/'first.env';second=root/'second.txt';credential(first);second.write_text('not configuration')
   rules=root/'rules.md';rules.write_text(rule(first)+rule(second))
   original=m._read;opened=[]
   def read(path,*args):opened.append(pathlib.Path(path));return original(path,*args)
   with pin(m),mock.patch.object(m,'_read',side_effect=read):
    with self.assertRaises(ValueError):m._configuration(rules)
   self.assertEqual(opened,[rules])
 def test_unapproved_context_with_matching_variables_is_not_authority(self):
  with tempfile.TemporaryDirectory() as d:
   m=module();root=pathlib.Path(d);other=root/'other.env';credential(other)
   rules=root/'rules.md';rules.write_text('Unrelated archived configuration: `'+str(other)+'`\n')
   original=m._read;opened=[]
   def read(path,*args):opened.append(pathlib.Path(path));return original(path,*args)
   with pin(m),mock.patch.object(m,'_read',side_effect=read):
    with self.assertRaises(ValueError):m._configuration(rules)
   self.assertEqual(opened,[rules])

class TierEstimateTests(unittest.TestCase):
 def rows(self):
  return [{'model_name':name,'litellm_params':{'model':'vertex_ai/'+name},'model_info':{'input_cost_per_token':ip,'output_cost_per_token':op,'input_cost_per_token_priority':pi,'output_cost_per_token_priority':po,'max_input_tokens':1048576,'max_output_tokens':out}} for name,ip,op,pi,po,out in [('gemini-4-argon','0.000002','0.000010','0.0000036','0.000018',1048576),('gemini-3.8-flash','0.00000075','0.00000375','0.00000135','0.00000675',65536)]]
 def priced(self,rows,end):
  m=module();return m._pricing(json.loads((HERE/'live-profile.json').read_bytes()),m._metadata(rows),dict(m.REVIEWED_SOURCES),now='2026-11-30T00:00:00Z',ends_by=end)
 def test_every_unexcluded_observed_and_published_tier_is_covered(self):
  result=self.priced(self.rows(),'2026-11-30T12:00:00Z')
  self.assertEqual(result['charge_rates']['gemini-4-argon'],{'input_usd_per_million':'3.6','output_usd_per_million':'18'})
  self.assertEqual(result['charge_rates']['gemini-3.8-flash'],{'input_usd_per_million':'1.35','output_usd_per_million':'6.75'})
  rows=self.rows();rows[0]['model_info'].update(input_cost_per_token_above_200k_tokens='0.0000045',output_cost_per_token_above_200k_tokens='0.0000225')
  self.assertEqual(self.priced(rows,'2026-11-30T12:00:00Z')['charge_rates']['gemini-4-argon'],{'input_usd_per_million':'4.5','output_usd_per_million':'22.5'})
 def test_published_priority_window_transition_even_if_not_in_metadata(self):
  rows=self.rows()
  for row in rows:row['model_info'].pop('input_cost_per_token_priority');row['model_info'].pop('output_cost_per_token_priority')
  result=self.priced(rows,'2026-12-01T12:00:00Z')
  self.assertEqual(result['charge_rates']['gemini-4-argon'],{'input_usd_per_million':'7.2','output_usd_per_million':'36'})
  self.assertEqual(result['charge_rates']['gemini-3.8-flash'],{'input_usd_per_million':'1.35','output_usd_per_million':'6.75'})
  self.assertEqual(result['forecast']['budget_status'],'UNRESERVED_NOT_AUTHORIZED')

if __name__=='__main__':unittest.main()
