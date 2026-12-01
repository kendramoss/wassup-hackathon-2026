#!/usr/bin/env python3
"""All runner values are independent synthetic receipts, never real model results."""
import importlib.util
import json
import pathlib
import tempfile
import unittest

HERE=pathlib.Path(__file__).resolve().parent
spec=importlib.util.spec_from_file_location('privacy_driver',HERE/'study_driver.py')
driver=importlib.util.module_from_spec(spec)
spec.loader.exec_module(driver)

class DriverTests(unittest.TestCase):
    def test_offline_phase_refuses_all_live_and_reserved_execution(self):
        for provider in ('vertex','litellm','','fake'):
            with self.subTest(provider=provider),self.assertRaises(ValueError):
                driver.authorize_live({'provider':provider,'split':'dev'})
        with self.assertRaises(ValueError):
            driver.load_dev(HERE,'utility-reserved.jsonl')

    def test_frozen_dev_reader_binds_payload_and_count(self):
        rows=driver.load_dev(HERE,'transport-dev.jsonl')
        self.assertEqual(len(rows),114)
        with tempfile.TemporaryDirectory() as tmp:
            p=pathlib.Path(tmp);(p/'fixtures').mkdir()
            (p/'protocol.json').write_text(json.dumps({'fixtures':{'transport-dev.jsonl':{'rows':114,'sha256':'0'*64}}}))
            (p/'fixtures'/'transport-dev.jsonl').write_text('{}\n')
            with self.assertRaises(ValueError):driver.load_dev(p,'transport-dev.jsonl')

    def test_attempts_retained_and_missing_or_raising_runner_not_success(self):
        fs=[{'id':'one','payload':'Cotton from Vietnam','payload_sha256':driver.digest(b'Cotton from Vietnam'),'split':'dev'}]
        seen=[]
        def runner(job):
            seen.append(job)
            if job['repeat']==1:raise RuntimeError('must not copy private endpoint into error')
            return {'outcome':'answered','origin':'Vietnam','confidence':.5,'in_scope':True,'latency_ms':1,'cost_usd':0,
                    'attempts':[{'status':'answered','cost_usd':0}]}
        result=driver.run_offline(fs,runner)
        self.assertEqual(len(result),9)
        self.assertEqual(sum(x['outcome']=='error' for x in result),3)
        self.assertFalse(any('private endpoint' in json.dumps(x) for x in result))
        self.assertEqual(len(seen),9)
        self.assertTrue(all(x['evidence_kind']=='offline_fake_not_model_accuracy' for x in result))

    def test_original_and_stronger_modes_do_not_use_labels(self):
        text='Contact: Example Person <person@contact.example.com>\nCotton from Vietnam is woven in Thailand.\nAddress: 7 Example Lane\nHTSUS 2026 Revision 23'
        self.assertEqual(driver.mode_input('original',text),text)
        self.assertEqual(driver.mode_input('automatic_tokenization',text),text)
        strong=driver.mode_input('stronger_minimization',text)
        self.assertNotIn('Example Person',strong)
        self.assertIn('Vietnam',strong);self.assertIn('HTSUS 2026',strong)
        self.assertIn('Cotton',driver.mode_input('stronger_minimization','Contact: Example Person. Cotton from Vietnam is woven in Thailand.'))

    def test_stronger_removes_only_closed_nondecision_values_not_unknown_prose(self):
        lines=['Contact: Example Person; steel is forged in Mexico.',
               'Author: Ravit Solquill; copper is electroplated in Peru.',
               'Address: 5 Example Lane; annual value EUR 250 per 80 pieces.',
               'Phone: +12025550104; the missing origin is not known.',
               'Contact: Example Person. Titanium is sintered in Japan.',
               'Document author: Steel Forged In Mexico',
               'Contact: Example Person']
        for line in lines:
            with self.subTest(line=line):self.assertEqual(driver.mode_input('stronger_minimization',line),line)
        supported=['Email: user@contact.example.com','Phone: +1 (202) 555-0104',
                   'Contact: Example Person <user@contact.example.com>',
                   'Author: Example Person <user@contact.example.com>',
                   'Address: 7 Example Lane','MIME Type: application/pdf']
        for line in supported:
            with self.subTest(line=line):self.assertEqual(driver.mode_input('stronger_minimization',line),'')

    def test_selection_binding_requires_committed_receipt_and_matching_hashes(self):
        with tempfile.TemporaryDirectory() as tmp:
            p=pathlib.Path(tmp)
            record={'schema_version':2,'mode':'automatic_tokenization','split':'dev','protocol_sha256':'a'*64,
                    'config_sha256':'0'*64,'assay_validity_contract':'prepaid-v1-original-answer-and-successful-live-attempt',
                    'candidate_commit':'b'*40,'harness_commit':'c'*40,'alias_sha256':'d'*64,
                    'dev_receipts_sha256':'e'*64,'committed_selection':'f'*40}
            driver.validate_selection(record,protocol_hash='a'*64,alias_hash='d'*64)
            for field in ('committed_selection','dev_receipts_sha256','candidate_commit','config_sha256','assay_validity_contract'):
                broken=dict(record);broken[field]=''
                with self.subTest(field=field),self.assertRaises(ValueError):driver.validate_selection(broken,protocol_hash='a'*64,alias_hash='d'*64)
            with self.assertRaises(ValueError):driver.validate_selection(record,protocol_hash='0'*64,alias_hash='d'*64)

    def test_supplement_freeze_and_source_hashes_refuse_tampering(self):
        root=HERE.parents[1]
        self.assertEqual(driver.verify_supplement(root,HERE/'supplemental-v1')['selected_cases'],18)
        with tempfile.TemporaryDirectory() as tmp:
            p=pathlib.Path(tmp)
            for name in ('manifest.json','cases.jsonl','FREEZE.sha256'):
                (p/name).write_bytes((HERE/'supplemental-v1'/name).read_bytes())
            (p/'cases.jsonl').write_bytes(b'{}\n')
            with self.assertRaises(ValueError):driver.verify_supplement(root,p)

    def test_binding_rejects_dirty_or_mismatched_code(self):
        with self.assertRaises(ValueError):
            driver.validate_code_binding({'dirty': True, 'harness_commit':'a'*40, 'candidate_commit':'b'*40})
        with self.assertRaises(ValueError):
            driver.validate_code_binding({'dirty': False, 'harness_commit':'', 'candidate_commit':'b'*40})
        driver.validate_code_binding({'dirty':False,'harness_commit':'a'*40,'candidate_commit':'b'*40})

    def test_detector_coverage_is_characters_not_utf8_byte_weight(self):
        value='界'*8+'AB'
        fixture={'id':'unicode','payload':value,'planted':[{'class':'person_name','value':value,'start':0,'end':10}], 'controls':[], 'preserved':[]}
        capture={'id':'unicode','status':'blocked','surface':'text','sinks':{},'detector_spans':[{'Start':0,'End':24}],'no_original_binary':True}
        report=driver.transport_report([fixture],[capture])
        self.assertEqual(report['detector_by_class']['person_name']['detected'],0)
        self.assertEqual(report['detector_span_count'],1)
        self.assertEqual(len(report['detector_strata']),1)

    def test_final_sink_legal_missingness_is_not_hidden_by_detector_metrics(self):
        fixture={'id':'legal','payload':'Vietnam','planted':[], 'controls':[], 'preserved':[{'start':0,'end':7,'type':'country','value':'Vietnam'}]}
        capture={'id':'legal','status':'answered','sinks':{'provider_request':['{"facts":"[PERSON_opaque]"}']},'detector_spans':[],'no_original_binary':True}
        report=driver.transport_report([fixture],[capture])
        self.assertEqual(len(report['final_preserved_missing']),1)
        self.assertEqual(report['preserved_spans'],1)

    def test_budget_reserves_worst_case_attempts_and_refuses_overspend(self):
        budget=driver.OfflineBudget(cumulative_usd='394.5105',allowance_usd='10',ceiling_usd='1000')
        reservation=budget.reserve('first','3.00');budget.settle(reservation,'2.00')
        self.assertEqual(str(budget.available),'8.00')
        reservation=budget.reserve('second','8.00')
        with self.assertRaises(ValueError):budget.reserve('third','0.01')
        with self.assertRaises(ValueError):budget.settle(reservation,'8.01')
        with self.assertRaises(ValueError):driver.OfflineBudget('999','2','1000')
        with self.assertRaises(ValueError):driver.OfflineBudget('0','NaN','1000')
        self.assertEqual(len(budget.receipts),3)

if __name__=='__main__':unittest.main()
