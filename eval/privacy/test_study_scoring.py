#!/usr/bin/env python3
"""Offline independent scorer tests; synthetic cells are not model evidence."""
import importlib.util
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

    def cells(self, fixtures, mode_outcomes=None):
        outcomes = mode_outcomes or {}
        return [dict(case_id=f['id'], mode=m, repeat=r, outcome=outcomes.get(m, 'answered'),
                     origin=f['expected_origin']['country'], confidence=0.8, in_scope=True,
                     evidence_kind='gateway_model_receipt',
                     triage_route='needs_review', triage_contract=scoring.TRIAGE_CONTRACT,
                     latency_ms=2, cost_usd=0.01, attempts=[{'status': 'answered', 'cost_usd': 0.01}])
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
        report = scoring.score(fs, self.cells(fs), resamples=50)
        selection = scoring.select(report, {'automatic_tokenization': {'escapes': 0, 'complete': True, 'final_preserved_missing': []},
                                            'stronger_minimization': {'escapes': 0, 'complete': True, 'final_preserved_missing': []}})
        self.assertEqual(selection['mode'], 'automatic_tokenization')
        report['complete'] = False
        self.assertIsNone(scoring.select(report, {})['mode'])

    def test_selection_cannot_ignore_known_legal_loss_or_missing_receipts(self):
        fs=[self.fixture()];report=scoring.score(fs,self.cells(fs),resamples=30)
        for transport in [{'automatic_tokenization':{'complete':True,'escapes':0}},
                          {'automatic_tokenization':{'complete':True,'escapes':0,'final_preserved_missing':[{'type':'country'}]}}]:
            self.assertIsNone(scoring.select(report,transport)['mode'])

    def test_fake_or_unverified_receipts_cannot_select_a_shipped_policy(self):
        fs=[self.fixture()];cells=self.cells(fs)
        for cell in cells:cell['evidence_kind']='offline_fake_not_model_accuracy'
        report=scoring.score(fs,cells,resamples=30)
        transport={'automatic_tokenization':{'complete':True,'escapes':0,'final_preserved_missing':[]}}
        self.assertIsNone(scoring.select(report,transport)['mode'])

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

    def test_attempt_costs_are_never_silently_dropped(self):
        fs = [self.fixture()]
        cells = self.cells(fs)
        cells[0]['attempts'] = [{'status': 'error', 'cost_usd': 0.01}, {'status': 'answered', 'cost_usd': 0.02}]
        cells[0]['cost_usd'] = 0.03
        report = scoring.score(fs, cells, resamples=50)
        self.assertEqual(report['modes']['original']['raw_attempts'], 4)
        self.assertAlmostEqual(report['modes']['original']['cost_usd'], 0.05)
        cells[0]['cost_usd'] = 0.01
        with self.assertRaises(ValueError):
            scoring.score(fs, cells, resamples=50)


if __name__ == '__main__':
    unittest.main()
