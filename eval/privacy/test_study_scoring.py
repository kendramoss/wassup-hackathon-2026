#!/usr/bin/env python3
"""Offline independent scorer tests; synthetic cells are not model evidence."""
import importlib.util
import json
import pathlib
import tempfile
import unittest

ROOT = pathlib.Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location('privacy_scoring', ROOT / 'study_scoring.py')
if spec is None or spec.loader is None:
    raise RuntimeError('scorer loader unavailable')
scoring = importlib.util.module_from_spec(spec)
spec.loader.exec_module(scoring)


class ScoringTests(unittest.TestCase):
    def fixture(self, ident='case-a', country='Vietnam'):
        return {'id': ident, 'expected_origin': {'country': country}, 'payload': 'Public facts',
                'payload_sha256': scoring.sha256(b'Public facts'), 'split': 'dev', 'kind': 'utility'}

    def binding(self):
        return {'candidate_commit':'a'*40,'harness_commit':'b'*40,'protocol_sha256':'c'*64,
                'config_sha256':'d'*64,'alias_sha256':scoring.alias_hash()}

    def transport(self,mode='automatic_tokenization'):
        return {'schema_version':1,'split':'dev','mode':mode,'evidence_kind':'offline_actual_boundaries_fake_model',
                'complete':True,'cases':114,'escapes':0,'final_preserved_missing':[],
                'detector_control_or_preserved_alterations':[],'no_original_binary':True,
                'study_binding':self.binding()}

    def cells(self, fixtures, mode_outcomes=None):
        outcomes = mode_outcomes or {}
        return [dict(case_id=f['id'], mode=m, repeat=r, outcome=outcomes.get(m, 'answered'),
                     origin=f['expected_origin']['country'], confidence=0.8, in_scope=True,
                     evidence_kind='gateway_model_receipt',study_binding=self.binding(),
                     triage_route='needs_review', triage_contract=scoring.TRIAGE_CONTRACT,
                     answer_attempt_id=f['id']+':'+m+':'+str(r)+':one',
                     latency_ms=2, cost_usd=0.01, attempts=[{'attempt_id':f['id']+':'+m+':'+str(r)+':one','status': 'answered', 'cost_usd': 0.01}])
                for f in fixtures for m in scoring.MODES for r in range(3)]

    def test_missing_cells_are_errors_not_removed(self):
        fs = [self.fixture()]
        report = scoring.score(fs, self.cells(fs)[:-1], resamples=50)
        self.assertEqual(report['modes']['stronger_minimization']['cells'], 3)
        self.assertEqual(report['modes']['stronger_minimization']['outcomes']['error'], 1)
        self.assertAlmostEqual(report['modes']['stronger_minimization']['coverage'], 2/3)
        self.assertFalse(report['complete'])
        self.assertEqual(report['modes']['stronger_minimization']['latency_ms']['measured_cells'],2)
        self.assertEqual(report['modes']['stronger_minimization']['latency_ms']['mean'],2)

    def test_blocks_errors_and_abstentions_remain_zero_denominators(self):
        fs = [self.fixture()]
        cells = self.cells(fs)
        for i, outcome in enumerate(['blocked', 'error', 'abstained']):
            cells[3+i]['outcome'] = outcome
            cells[3+i]['origin'] = ''
        report = scoring.score(fs, cells, resamples=50)
        self.assertEqual(report['modes']['automatic_tokenization']['agreement'], 0)
        self.assertEqual(report['modes']['automatic_tokenization']['coverage'], 0)

    def test_duplicates_unknown_cases_modes_and_repeats_refuse(self):
        fs = [self.fixture()]
        cases = [self.cells(fs)+[self.cells(fs)[0]], self.cells(fs)+[dict(self.cells(fs)[0], case_id='other')],
                 [dict(self.cells(fs)[0], mode='best')], [dict(self.cells(fs)[0], repeat=3)]]
        for cells in cases:
            with self.subTest(cells=cells[-1]):
                with self.assertRaises(ValueError):
                    scoring.score(fs, cells, resamples=50)

    def test_inconsistent_outcomes_and_nonfinite_metrics_refuse(self):
        fs = [self.fixture()]
        for patch in [{'outcome': 'answered_match'}, {'confidence': float('nan')},
                      {'cost_usd': -1}, {'latency_ms': float('inf')}, {'origin': 9}]:
            cells = self.cells(fs)
            cells[0].update(patch)
            with self.subTest(patch=patch), self.assertRaises(ValueError):
                scoring.score(fs, cells, resamples=50)

    def test_country_aliases_casefold_and_unicode_are_frozen(self):
        fs = [self.fixture(country='United States')]
        cells = self.cells(fs)
        for c in cells:
            c['origin'] = ' ＵＳＡ '
        report = scoring.score(fs, cells, resamples=50)
        self.assertEqual(report['modes']['original']['agreement'], 1)
        self.assertEqual(scoring.country('People’s Republic of China'), 'china')
        self.assertEqual(len(scoring.alias_hash()), 64)

    def test_case_weighting_repeats_and_paired_new_unsafe(self):
        fs = [self.fixture('a'), self.fixture('b', 'China')]
        cells = self.cells(fs)
        for c in cells:
            if c['case_id'] == 'a' and c['mode'] == 'automatic_tokenization' and c['repeat'] == 0:
                c.update(origin='Mexico', confidence=0.99, in_scope=True, triage_route='auto')
        report = scoring.score(fs, cells, resamples=100)
        mode = report['modes']['automatic_tokenization']
        self.assertAlmostEqual(mode['agreement'], 5/6)
        self.assertEqual(mode['new_unsafe_confident'], 1)
        self.assertEqual(mode['per_repeat'][0]['agreement'], 0.5)
        self.assertEqual(mode['comparison']['agreement']['disposition'], 'fail')

    def test_calibrated_scope_and_regime_triage_receipts_are_authoritative(self):
        fs = [self.fixture()]
        cells = self.cells(fs)
        for c in cells:
            c.update(origin='Mexico', confidence=0.99, calibrated_confidence=0.1,
                     triage_route='needs_review', triage_contract=scoring.TRIAGE_CONTRACT)
        report = scoring.score(fs, cells, resamples=50)
        self.assertEqual(report['modes']['original']['unsafe_confident'], 0)
        cells[0]['triage_route'] = 'auto'
        with self.assertRaises(ValueError):
            scoring.score(fs, cells, resamples=50)

    def test_uncertainty_deterministic_and_inconclusive_not_pass(self):
        fs = [self.fixture(str(i)) for i in range(20)]
        cells = self.cells(fs)
        for c in cells:
            if c['mode'] == 'original' and c['case_id'] == '0':
                c['origin'] = 'Mexico'
            if c['mode'] == 'automatic_tokenization' and c['case_id'] == '1':
                c['origin'] = 'Mexico'
        a = scoring.score(fs, cells, resamples=500)
        b = scoring.score(fs, list(reversed(cells)), resamples=500)
        self.assertEqual(a, b)
        self.assertEqual(a['modes']['automatic_tokenization']['comparison']['agreement']['disposition'], 'inconclusive')
        self.assertEqual(a['modes']['original']['cost_usd'], 0.6)

    def test_escape_normalization_components_and_boundaries(self):
        planted = [{'class': 'person_name', 'value': 'Vexlin Quorcrest'},
                   {'class': 'email', 'value': 'vexlin@quor.example.com'},
                   {'class': 'tax_id', 'value': 'EX-TIN-123456'}]
        self.assertTrue(scoring.escapes('Contact Q%75orcrest', planted))
        self.assertTrue(scoring.escapes('{"outer":"{\\"x\\":\\"vexlin [at] quor.example.com\\"}"}', planted))
        self.assertTrue(scoring.escapes('EX TIN 123456', planted))
        self.assertFalse(scoring.escapes('quorcrestless [PERSON_abcdefgh]', planted))
        self.assertFalse(scoring.escapes('No original values', planted))

    def test_json_supplementary_unicode_and_nested_encodings_are_real_decoded(self):
        name='Kelvor Nivcrest'
        bold=''.join(chr(0x1D400+ord(c)-ord('A')) if c.isupper() else chr(0x1D41A+ord(c)-ord('a')) if c.islower() else c for c in name)
        plants=[{'class':'person_name','value':name}]
        encoded=json.dumps({'contact':bold},ensure_ascii=True)
        nested=json.dumps({'outer':json.dumps({'inner':encoded})})
        encoded_layers=__import__('urllib.parse',fromlist=['quote']).quote(__import__('html').escape(nested))
        for artifact in [bold,encoded,nested,encoded_layers,{bold:'ordinary value'},json.dumps({'event':'ordinary'})+'\n'+encoded+'\n']:
            with self.subTest(kind=type(artifact).__name__):self.assertTrue(scoring.escapes(artifact,plants))

    def test_json_envelope_traversal_does_not_double_count_encoded_layers(self):
        plants=[{'class':'person_name','value':'Kelvor Nivcrest'}]
        payload=json.dumps({'facts':'Kelvor Nivcrest'})
        artifact=json.dumps({'Messages':[{'ToolCalls':[{'Args':payload}]}]})
        self.assertTrue(scoring.escapes(artifact,plants))
        excerpt=json.dumps({'display_name':'{"requester": "Kelvor Nivcrest", "facts":…'})
        self.assertTrue(scoring.escapes(excerpt,plants))
        encoded='Kelvor Nivcrest'
        for _ in range(8):encoded=json.dumps(encoded)
        self.assertTrue(scoring.escapes(encoded,plants))
        with self.assertRaises(ValueError):scoring.escapes(json.dumps(encoded),plants)
        structural='ordinary'
        for _ in range(64):structural={'x':structural}
        self.assertFalse(scoring.escapes(structural,plants))
        with self.assertRaises(ValueError):scoring.escapes({'x':structural},plants)
        with self.assertRaises(ValueError):scoring.escapes('x'*(4*1024*1024+1),plants)

    def test_json_numeric_lexemes_are_exact_not_binary_float_approximations(self):
        literals=['12345678901234567890','12345678901234567890.10','0.00000000000000000000100',
                  '-0.00','1.2300e+019','9.990E-007']
        for literal in literals:
            artifact='{"bank_account":'+literal+'}'
            with self.subTest(literal=literal):
                self.assertEqual(scoring.normalize(artifact),'bank_account '+literal.casefold())
                self.assertEqual(scoring.normalize(literal),literal.casefold())
        planted=[{'class':'bank_account','value':'12345678901234567890.10'}]
        encoded='{"bank_account":12345678901234567890.10}'
        for artifact in ['account 12345678901234567890.10',encoded,json.dumps({'outer':encoded}),
                         '{"event":"first"}\n'+encoded+'\n']:
            with self.subTest(artifact=artifact):self.assertTrue(scoring.escapes(artifact,planted))
        self.assertFalse(scoring.escapes('{"bank_account":1.2345678901234567e19}',planted))
        encoded_number='12345678901234567890.10'
        for _ in range(8):encoded_number=json.dumps(encoded_number)
        self.assertEqual(scoring.normalize(encoded_number),'12345678901234567890.10')

    def test_literal_positive_exponents_match_in_every_json_and_prose_frame(self):
        number='1.2300e+019';plants=[{'class':'bank_account','value':number}]
        for artifact in [number,'Account: '+number+'.','account='+number,json.dumps({'facts':'account='+number}),json.dumps({'facts':'Account: '+number+'.'}),
                         json.dumps({'outer':json.dumps({'facts':'Account: '+number+'.'})}),
                         '{"account":'+number+'}']:
            with self.subTest(artifact=artifact):
                self.assertTrue(scoring.escapes(artifact,plants))
                self.assertIn(number,scoring.normalize(artifact))
        for literal in ['-0.00','-1.2300e-019','0.00']:
            self.assertIn(literal,scoring.normalize(json.dumps({'facts':'value '+literal})))

    def test_query_framing_distinguishes_form_spaces_and_encoded_literal_plus(self):
        person=[{'class':'person_name','value':'Kelvor Nivcrest'}]
        plus=[{'class':'bank_account','value':'ACC+123456'}]
        number=[{'class':'bank_account','value':'1.2300e+019'}]
        for artifact in ['https://lookup.example.test/search?q=Kelvor+Nivcrest',
                         {'query':'q=Kelvor+Nivcrest'},json.dumps({'query':'Kelvor+Nivcrest'}),
                         'See https://lookup.example.test/search?q=Kelvor+Nivcrest for details.']:
            with self.subTest(artifact=artifact):self.assertTrue(scoring.escapes(artifact,person))
        for artifact in ['https://lookup.example.test/search?q=Kelvor%2BNivcrest',
                         {'query':'q=Kelvor%2BNivcrest'},json.dumps({'query':'Kelvor%2BNivcrest'})]:
            with self.subTest(literal_plus=artifact):
                self.assertIn('kelvor+nivcrest',scoring.normalize(artifact))
                self.assertNotIn('kelvor nivcrest',scoring.normalize(artifact))
        for artifact in ['Account: ACC+123456',json.dumps({'facts':'Account: ACC+123456'}),
                         'https://lookup.example.test/search?account=ACC%2B123456',
                         {'query':'account=ACC%2B123456'},json.dumps({'query':'account=ACC%2B123456'})]:
            with self.subTest(identifier=artifact):self.assertTrue(scoring.escapes(artifact,plus))
        self.assertTrue(scoring.escapes('https://lookup.example.test/search?account=1.2300e%2B019',number))
        self.assertFalse(scoring.escapes('https://lookup.example.test/search?account=1.2300e+019',number))
        self.assertTrue(scoring.escapes('q=Kelvor+Nivcrest',person,query=True))
        self.assertTrue(scoring.escapes({'ｑ':'ACC+123456'},[{'class':'bank_account','value':'ACC123456'}]))
        self.assertIn('acc+123456',scoring.normalize('account=ACC%2B123456',query=True))
        self.assertIn('acc+123456',scoring.normalize('account=ACC%252B123456',query=True))
        self.assertIn('/a+b',scoring.normalize('https://lookup.example.test/a+b?q=Kelvor+Nivcrest'))
        self.assertTrue(scoring.escapes('Account: ACC+123456',plus))
        nested=__import__('urllib.parse',fromlist=['quote']).quote(__import__('html').escape('https://lookup.example.test/search?q=Kelvor+Nivcrest&x=1'))
        self.assertTrue(scoring.escapes(nested,person))
        url_plant=[{'class':'url','value':'https://portal.example.test/cases/874620?q=ACC%2B123456'}]
        self.assertTrue(scoring.escapes('case id 874620',url_plant))

    def test_json_nonfinite_numbers_do_not_become_text_or_zero_escape_passes(self):
        for literal in ['NaN','Infinity','-Infinity']:
            raw='{"amount":'+literal+'}'
            for artifact in [raw,json.dumps({'outer':raw})]:
                with self.subTest(literal=literal),self.assertRaises(ValueError):scoring.normalize(artifact)

    def test_malformed_or_uninspectable_json_is_not_a_zero_escape_result(self):
        plants=[{'class':'person_name','value':'Kelvor Nivcrest'}]
        for artifact in ['{"contact":"\\ud835"}', '\ud835', '{"contact":', '{"x":"\\uD83"}']:
            with self.subTest(artifact=repr(artifact)),self.assertRaises(ValueError):scoring.escapes(artifact,plants)
        deep='Kelvor Nivcrest'
        for _ in range(10):deep=json.dumps({'x':deep})
        with self.assertRaises(ValueError):scoring.escapes(deep,plants)
        self.assertFalse(scoring.escapes('[PERSON_opaque] [unclear] ordinary prose',plants))

    def test_url_case_id_does_not_treat_route_label_as_secret(self):
        plants=[{'class':'url','value':'https://portal.example.com/cases/674028'}]
        self.assertFalse(scoring.escapes('POST /v1/cases/predict',plants))
        self.assertTrue(scoring.escapes('case id 674028',plants))
        self.assertTrue(scoring.escapes('portal.example.com',plants))

    def test_numeric_escape_components_keep_outer_word_boundaries(self):
        plants = [{'class': 'phone', 'value': '+1 (202) 555-0104'},
                  {'class': 'tax_id', 'value': 'EX-TIN-123456'},
                  {'class': 'ip_address', 'value': '192.0.2.44'}]
        for text in ['phone 12025550104 here', 'phone +1 202 555 0104 here',
                     'tax id EX TIN 123456 here', 'address 192 0 2 44 here']:
            with self.subTest(text=text):
                self.assertTrue(scoring.escapes(text, plants))
        self.assertFalse(scoring.escapes('prefixEX-TIN-123456suffix', plants))

    def test_selection_requires_complete_dev_gates_and_precedes_reserved(self):
        fs = [self.fixture()]
        report = scoring.score(fs, self.cells(fs), resamples=10000)
        selection = scoring.select(report, {'automatic_tokenization':self.transport(),
                                            'stronger_minimization':self.transport('stronger_minimization')})
        self.assertEqual(selection['mode'], 'automatic_tokenization')
        report['complete'] = False
        self.assertIsNone(scoring.select(report, {})['mode'])

    def test_selection_cannot_ignore_known_legal_loss_or_missing_receipts(self):
        fs=[self.fixture()];report=scoring.score(fs,self.cells(fs),resamples=10000)
        for missing in [None,[{'type':'country'}]]:
            receipt=self.transport()
            if missing is None:del receipt['final_preserved_missing']
            else:receipt['final_preserved_missing']=missing
            self.assertIsNone(scoring.select(report,{'automatic_tokenization':receipt})['mode'])

    def test_fake_or_unverified_receipts_cannot_select_a_shipped_policy(self):
        fs=[self.fixture()];cells=self.cells(fs)
        for cell in cells:cell['evidence_kind']='offline_fake_not_model_accuracy'
        report=scoring.score(fs,cells,resamples=10000)
        transport={'automatic_tokenization':self.transport()}
        self.assertIsNone(scoring.select(report,transport)['mode'])

    def test_selection_requires_matching_development_transport_and_binary_proof(self):
        fs=[self.fixture()];report=scoring.score(fs,self.cells(fs),resamples=10000)
        self.assertEqual(scoring.select(report,{'automatic_tokenization':self.transport()})['mode'],'automatic_tokenization')
        patches=[{'split':'reserved'},{'mode':'stronger_minimization'},{'no_original_binary':False},
                 {'evidence_kind':'declared_without_capture'},{'cases':0},
                 {'detector_control_or_preserved_alterations':[{'kind':'country'}]},
                 {'study_binding':dict(self.binding(),candidate_commit='e'*40)}]
        for patch in patches:
            receipt=dict(self.transport(),**patch)
            with self.subTest(patch=patch):self.assertIsNone(scoring.select(report,{'automatic_tokenization':receipt})['mode'])
        for field in ('split','mode','no_original_binary','evidence_kind','study_binding'):
            receipt=self.transport();del receipt[field]
            with self.subTest(missing=field):self.assertIsNone(scoring.select(report,{'automatic_tokenization':receipt})['mode'])
        fast=scoring.score(fs,self.cells(fs),resamples=30)
        self.assertIsNone(scoring.select(fast,{'automatic_tokenization':self.transport()})['mode'])

    def test_gateway_cells_cannot_mix_or_omit_study_binding(self):
        fs=[self.fixture()]
        for binding in (None,dict(self.binding(),config_sha256='e'*64),dict(self.binding(),alias_sha256='f'*64)):
            rows=self.cells(fs);rows[0]['study_binding']=binding
            with self.subTest(binding=binding),self.assertRaises(ValueError):scoring.score(fs,rows,resamples=30)

    def test_no_original_answers_is_invalid_reference_not_preserved_utility(self):
        fs=[self.fixture()]
        for state in ('error','blocked','parse_failure_after_response'):
            rows=self.cells(fs)
            for row in rows:
                row.update(outcome='blocked' if state=='blocked' else 'error',origin='',attempts=[] if state=='blocked' else [{'attempt_id':row['answer_attempt_id'],'status':'answered' if state=='parse_failure_after_response' else 'error','cost_usd':.01}],cost_usd=0 if state=='blocked' else .01)
            report=scoring.score(fs,rows,resamples=10000)
            self.assertEqual(report['modes']['original']['cells'],3)
            self.assertEqual(report['assay_validity']['status'],'INVALID_INSUFFICIENT_REFERENCE_EVIDENCE')
            self.assertIsNone(scoring.select(report,{'automatic_tokenization':self.transport()})['mode'])

    def test_reserved_receipts_cannot_select_a_winner(self):
        fs = [dict(self.fixture(), split='reserved')]
        report = scoring.score(fs, self.cells(fs), resamples=30)
        with self.assertRaises(ValueError):
            scoring.select(report, {'automatic_tokenization': {'complete': True, 'escapes': 0}})

    def test_error_classes_remain_separate_and_never_echo_arbitrary_errors(self):
        fs=[self.fixture()];cells=self.cells(fs)
        cells[0].update(outcome='error',origin='',error_class='timeout')
        report=scoring.score(fs,cells,resamples=30)
        self.assertEqual(report['modes']['original']['error_classes'],{'timeout':1})
        cells[0]['error_class']='uncontrolled service message'
        with self.assertRaises(ValueError):scoring.score(fs,cells,resamples=30)

    def test_answered_live_cells_require_corresponding_successful_raw_attempt(self):
        fs=[self.fixture()]
        for patch in [{'attempts':[],'cost_usd':0},
                      {'attempts':[{'attempt_id':'known-failed','status':'error','cost_usd':.01}],'answer_attempt_id':'known-failed'},
                      {'cache_hit':True}, {'answer_attempt_id':'missing'}]:
            rows=self.cells(fs);rows[0].update(patch)
            with self.subTest(patch=patch),self.assertRaises(ValueError):scoring.score(fs,rows,resamples=30)
        rows=self.cells(fs);rows[1]['attempts']=rows[0]['attempts'];rows[1]['answer_attempt_id']=rows[0]['answer_attempt_id']
        with self.assertRaises(ValueError):scoring.score(fs,rows,resamples=30)
        rows=self.cells(fs);rows[0].update(outcome='blocked',origin='',attempts=[],cost_usd=0)
        self.assertEqual(scoring.score(fs,rows,resamples=30)['modes']['original']['outcomes']['blocked'],1)

    def test_attempt_costs_are_never_silently_dropped(self):
        fs = [self.fixture()]
        cells = self.cells(fs)
        answer=cells[0]['answer_attempt_id']
        cells[0]['attempts'] = [{'attempt_id':answer+':failed','status': 'error', 'cost_usd': 0.01}, {'attempt_id':answer,'status': 'answered', 'cost_usd': 0.02}]
        cells[0]['cost_usd'] = 0.03
        report = scoring.score(fs, cells, resamples=50)
        self.assertEqual(report['modes']['original']['raw_attempts'], 4)
        self.assertAlmostEqual(report['modes']['original']['cost_usd'], 0.05)
        cells[0]['cost_usd'] = 0.01
        with self.assertRaises(ValueError):
            scoring.score(fs, cells, resamples=50)


if __name__ == '__main__':
    unittest.main()
