#!/usr/bin/env python3
"""Synthetic admission/Git tests, never live-study authority."""
import importlib.util
import json
import pathlib
import subprocess
import tempfile
import unittest

HERE = pathlib.Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location('study_admission', HERE/'study_admission.py')
admission = importlib.util.module_from_spec(spec)
spec.loader.exec_module(admission)


class AdmissionTests(unittest.TestCase):
    def repo(self):
        tmp = tempfile.TemporaryDirectory(prefix='privacy-admission-')
        self.addCleanup(tmp.cleanup)
        root = pathlib.Path(tmp.name)
        self.git(root, 'init', '-q')
        self.git(root, 'config', 'user.name', 'Synthetic Fixture')
        self.git(root, 'config', 'user.email', 'fixture@example.invalid')
        (root/'backend/internal').mkdir(parents=True)
        (root/'backend/internal/code.go').write_text('package fixture\n')
        (root/'eval/privacy').mkdir(parents=True)
        (root/'eval/privacy/study_driver.py').write_text('# synthetic code\n')
        self.git(root, 'add', '.')
        self.git(root, 'commit', '-qm', 'synthetic source checkpoint')
        return root, self.git(root, 'rev-parse', 'HEAD')

    def git(self, root, *args):
        return subprocess.check_output(['git', '-C', str(root), *args], stderr=subprocess.DEVNULL, text=True).strip()

    def test_actual_git_checkpoint_and_data_only_descendant(self):
        root, checkpoint = self.repo()
        code_hash = admission.source_fingerprint(root, checkpoint)
        self.assertEqual(admission.verify_checkpoint(root, checkpoint, code_hash), checkpoint)
        (root/'eval/privacy/evidence').mkdir()
        (root/'eval/privacy/evidence/result.json').write_text('{"fake":true}')
        self.git(root, 'add', '.')
        self.git(root, 'commit', '-qm', 'synthetic data-only receipt')
        self.assertEqual(admission.verify_checkpoint(root, checkpoint, code_hash), checkpoint)
        (root/'backend/internal/code.go').write_text('package changed\n')
        self.git(root, 'add', '.')
        self.git(root, 'commit', '-qm', 'synthetic code change')
        with self.assertRaisesRegex(ValueError, 'source'):
            admission.verify_checkpoint(root, checkpoint, code_hash)

    def test_embedded_backend_assets_cannot_change_under_a_bound_checkpoint(self):
        root, checkpoint = self.repo()
        code_hash = admission.source_fingerprint(root, checkpoint)
        (root/'backend/internal/prompt.template').write_text('new embedded legal prompt')
        self.git(root, 'add', '.')
        self.git(root, 'commit', '-qm', 'synthetic embedded asset change')
        with self.assertRaisesRegex(ValueError, 'source'):
            admission.verify_checkpoint(root, checkpoint, code_hash)

    def test_supplement_execution_contract_changes_bound_source_fingerprint(self):
        root, _ = self.repo()
        path=root/'eval/privacy/supplement-execution.json'
        path.write_text('{"adapter_id":"synthetic-v1","latency":"separate"}')
        self.git(root,'add','.');self.git(root,'commit','-qm','synthetic execution contract')
        checkpoint=self.git(root,'rev-parse','HEAD')
        before=admission.source_fingerprint(root,checkpoint)
        path.write_text('{"adapter_id":"synthetic-v2","latency":"pooled"}')
        self.git(root,'add','.');self.git(root,'commit','-qm','synthetic contract mutation')
        self.assertNotEqual(before,admission.source_fingerprint(root,self.git(root,'rev-parse','HEAD')))
        with self.assertRaisesRegex(ValueError,'source'):
            admission.verify_checkpoint(root,checkpoint,before)

    def test_preservation_role_annex_is_in_source_freeze_and_old_checkpoint_is_invalidated(self):
        root, _ = self.repo()
        path=root/'eval/privacy/preservation-role-annex-v2.json'
        path.write_text('{"annex":"synthetic-v1"}')
        self.git(root,'add','.');self.git(root,'commit','-qm','synthetic annex')
        checkpoint=self.git(root,'rev-parse','HEAD')
        before=admission.source_fingerprint(root,checkpoint)
        path.write_text('{"annex":"synthetic-v2"}')
        self.git(root,'add','.');self.git(root,'commit','-qm','synthetic annex-only change')
        self.assertNotEqual(before,admission.source_fingerprint(root,self.git(root,'rev-parse','HEAD')))
        with self.assertRaisesRegex(ValueError,'source'):
            admission.verify_checkpoint(root,checkpoint,before)

    def test_dirty_unknown_or_tree_objects_are_not_committed_code(self):
        root, checkpoint = self.repo()
        code_hash = admission.source_fingerprint(root, checkpoint)
        for invalid in ['a'*40, self.git(root, 'rev-parse', 'HEAD^{tree}'), 'HEAD', 'bad:path']:
            with self.subTest(invalid=invalid), self.assertRaises(ValueError):
                admission.verify_checkpoint(root, invalid, code_hash)
        (root/'backend/internal/code.go').write_text('package dirty\n')
        with self.assertRaisesRegex(ValueError, 'clean'):
            admission.verify_checkpoint(root, checkpoint, code_hash)

    def test_selection_is_read_from_actual_committed_git_blob(self):
        root, checkpoint = self.repo()
        data = {'schema_version':2, 'split':'dev', 'mode':'automatic_tokenization',
                'candidate_commit':checkpoint,'harness_commit':checkpoint,
                'protocol_sha256':'a'*64,'config_sha256':'b'*64,'alias_sha256':'c'*64,
                'dev_receipts_sha256':'d'*64,'assay_validity_contract':'prepaid-v1-original-answer-and-successful-live-attempt'}
        path='eval/privacy/selection.json'
        (root/path).write_text(json.dumps(data))
        self.git(root,'add','.')
        self.git(root,'commit','-qm','synthetic committed selection')
        selection_commit=self.git(root,'rev-parse','HEAD')
        expected_hash=admission.sha256((root/path).read_bytes())
        got=admission.read_committed_selection(root,selection_commit,path,expected_hash)
        self.assertEqual(got['mode'],'automatic_tokenization')
        self.assertEqual(got['committed_selection'],selection_commit)
        for ref, filename, digest in [('f'*40,path,expected_hash),(selection_commit,'../selection.json',expected_hash),
                                      (selection_commit,path,'e'*64),(checkpoint,path,expected_hash)]:
            with self.subTest(filename=filename,ref=ref),self.assertRaises(ValueError):
                admission.read_committed_selection(root,ref,filename,digest)
        (root/path).write_text(json.dumps(dict(data,mode='stronger_minimization')))
        with self.assertRaisesRegex(ValueError,'clean'):
            admission.read_committed_selection(root,selection_commit,path,expected_hash)

    def test_pricing_and_full_plan_bound_use_exact_decimal(self):
        proof={'schema_version':1,'model':'fixture-model','resolved_models':['fixture-model'],
               'input_usd_per_million':'1.25','output_usd_per_million':'4.50',
               'max_output_enforced':True,'output_includes_reasoning':True,
               'verified_at':'2026-01-01T00:00:00Z','valid_until':'2026-01-03T00:00:00Z',
               'price_basis':'worst_applicable_tier', 'public_source_sha256':'a'*64, 'gateway_metadata_sha256':'b'*64}
        result=admission.plan_cost_bound(proof,now='2026-01-02T00:00:00Z',ends_by='2026-01-02T12:00:00Z',
                                         max_raw_attempts=2,input_upper=40000,max_output=8000)
        self.assertEqual(result['logical_cells'],2862)
        self.assertEqual(result['max_raw_attempts'],5724)
        self.assertEqual(result['worst_case_usd'],'497.988')
        self.assertEqual(result['budget_status'],'UNRESERVED_NOT_AUTHORIZED')
        for patch in [{'input_usd_per_million':'NaN'}, {'max_output_enforced':False},
                      {'output_includes_reasoning':False}, {'valid_until':'2026-01-02T01:00:00Z'},
                      {'source':'https://example.invalid/?api_key=secret'}, {'resolved_models':[]}]:
            with self.subTest(patch=patch),self.assertRaises(ValueError):
                admission.plan_cost_bound(dict(proof,**patch),now='2026-01-02T00:00:00Z',
                    ends_by='2026-01-02T12:00:00Z',max_raw_attempts=2,input_upper=40000,max_output=8000)

    def test_no_budget_boolean_or_copied_balance_authorizes_inference(self):
        for manifest in [{},{'allow_model_calls':True},{'allow_model_calls':True,'programme_total':'394.5105'},
                         {'allow_model_calls':True,'calls_authorized':True,'reserved_usd':'605.4895'}]:
            with self.subTest(manifest=manifest),self.assertRaisesRegex(ValueError,'coordinator'):
                admission.authorize_live(manifest)


if __name__ == '__main__':
    unittest.main()
