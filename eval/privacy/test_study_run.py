#!/usr/bin/env python3
"""Synthetic runner/abort checks; no config, network or actual programme."""
import importlib.util
import json
import os
import pathlib
import tempfile
import unittest
from unittest import mock

HERE=pathlib.Path(__file__).resolve().parent
spec=importlib.util.spec_from_file_location('run',HERE/'study_run.py')
r=importlib.util.module_from_spec(spec);spec.loader.exec_module(r)

class RunnerTests(unittest.TestCase):
    def test_exact_full_main_grid_and_repeat_membership(self):
        self.assertEqual(len(r.planned_keys('dev','utility')),540)
        self.assertEqual(len(r.planned_keys('reserved','utility')),2160)
        self.assertEqual(len(set(r.planned_keys('reserved','utility'))),2160)
        with self.assertRaises(ValueError):r.planned_keys('invented','utility')
    def test_build_failure_retains_the_entire_unexecuted_grid_without_any_admission(self):
        from types import SimpleNamespace
        request={'repository_root':str(r.ROOT),'phase':'dev','run_id':'synthetic-build-failure','harness_commit':'a'*40,'source_fingerprint':'b'*64}
        real_module=r.module
        def modules(name):
            if name=='live_admission':return SimpleNamespace(_manifest=lambda _:None,_read=real_module(name)._read)
            if name=='study_admission':return SimpleNamespace(verify_checkpoint=lambda *args:None)
            return real_module(name)
        with tempfile.TemporaryDirectory() as parent:
            path=pathlib.Path(parent)/'run'
            with mock.patch.object(r,'module',side_effect=modules),mock.patch.object(r.subprocess,'run',return_value=SimpleNamespace(returncode=1)):
                result=r.run(request,path,'utility')
            self.assertFalse(result['execution_eligible']);self.assertEqual(result['planned_cells'],540)
            self.assertEqual(len((path/'utility.jsonl').read_text().splitlines()),540)
            self.assertEqual(result['financial']['cost_nanos'],0)
    def test_public_supplemental_metadata_retains_162_tail_cells_without_data_open(self):
        with tempfile.TemporaryDirectory() as parent:
            run=r.execution.PrivateRun(pathlib.Path(parent)/'run');run.write_json('build.json',{})
            with mock.patch.object(r,'_phase_fixtures',side_effect=AssertionError('no case data before admission')):
                result=r.finalize(run,{'phase':'reserved','run_id':'synthetic'},'supplemental',1,ledger_reader=lambda _:[])
            self.assertEqual(result['planned_cells'],162);self.assertFalse(result['execution_eligible']);run.close()
    def test_crash_retains_uncertain_attempt_and_all_tail_without_reserved_read(self):
        with tempfile.TemporaryDirectory() as parent:
            run=r.execution.PrivateRun(pathlib.Path(parent)/'run')
            run.write_json('build.json',{'binary_sha256':'synthetic'})
            attempt={'id':'attempt_a','programme_reservation_id':'reservation_a','cell_id':'U-R-0000/original/0','status':'error','cost_nanos':2}
            run.write_bytes('attempts.jsonl',r.execution.canonical(attempt)+b'\n{"torn":')
            run.write_bytes('cells.partial.jsonl',b'')
            ledger=[{'id':'reservation_a','cell_id':'U-R-0000/original/0','state':'sent','worst':700,'actual':None}]
            with mock.patch.object(r,'_phase_fixtures',side_effect=AssertionError('reserved read before authority')):
                result=r.finalize(run,{'phase':'reserved','run_id':'synthetic'},'utility',123,ledger_reader=lambda _:ledger)
            self.assertFalse(result['execution_eligible'])
            rows=[json.loads(line) for line in (run.path/'utility.jsonl').read_text().splitlines()]
            self.assertEqual(len(rows),2160)
            self.assertEqual(rows[0]['raw_cost_nanos'],700)
            self.assertEqual(rows[0]['attempts'][0]['attempt_id'],'attempt_a')
            self.assertEqual(rows[0]['outcome'],'error')
            self.assertTrue(all(row['outcome']=='blocked' for row in rows[1:]))
            self.assertEqual(result['financial']['uncertain_reservations'],1)
            run.close()
    def test_recovered_reservation_without_wire_capture_stays_in_cost_denominator(self):
        with tempfile.TemporaryDirectory() as parent:
            run=r.execution.PrivateRun(pathlib.Path(parent)/'run');run.write_json('build.json',{})
            ledger=[{'id':'reservation_lost','cell_id':'U-D-0001/original/0','state':'settled','worst':1000,'actual':200}]
            result=r.finalize(run,{'phase':'dev','run_id':'synthetic'},'utility',1,ledger_reader=lambda _:ledger)
            self.assertFalse(result['execution_eligible'])
            self.assertEqual(result['financial']['cost_nanos'],200)
            rows=[json.loads(line) for line in (run.path/'utility.jsonl').read_text().splitlines()]
            self.assertEqual(len(rows),540)
            self.assertEqual(sum(row['raw_cost_nanos'] for row in rows),200);run.close()
    def test_minimization_offsets_keep_legal_atoms_and_separate_removed_entities(self):
        text='Email: person@example.invalid\nAssembly takes place in Mexico.\n'
        start=text.index('person');country=text.index('Mexico')
        fixture={'id':'synthetic','payload':text,'planted':[{'class':'email','value':'person@example.invalid','start':start,'end':start+len('person@example.invalid')}],
                 'controls':[],'preserved':[{'type':'country','value':'Mexico','start':country,'end':country+6}]}
        projected,removed=r.projected_transport_fixture(fixture,'stronger_minimization')
        self.assertEqual(len(removed),1)
        label=projected['preserved'][0]
        self.assertEqual(projected['payload'][label['start']:label['end']],'Mexico')
        self.assertEqual(fixture['payload'],text)
    def test_closed_build_environment_drops_credentials_and_uncontrolled_go_flags(self):
        with mock.patch.dict(os.environ,{'LITELLM_API_KEY':'synthetic-secret','GOFLAGS':'-uncontrolled','GOOGLE_APPLICATION_CREDENTIALS':'synthetic-location'}):
            env=r.clean_environment()
        self.assertNotIn('LITELLM_API_KEY',env);self.assertEqual(env['GOFLAGS'],'');self.assertEqual(env['GOENV'],'off');self.assertNotIn('GOOGLE_APPLICATION_CREDENTIALS',env)
        self.assertEqual(env['UNDE_CONTAINER_ENGINE'],'/usr/bin/false')
    def test_selection_refuses_non_model_or_aborted_execution(self):
        with tempfile.TemporaryDirectory() as parent:
            path=pathlib.Path(parent)
            for name,value in [('run.json',{'execution_status':'COMPLETE','execution_eligible':True,'phase':'dev','evidence_kind':'offline_fake'}),('score.json',{}),('transport.json',{})]:
                (path/name).write_text(json.dumps(value));os.chmod(path/name,0o600)
            with self.assertRaises(ValueError):r.selection_record(path)
    def test_duplicate_and_unplanned_rows_refuse(self):
        keys=r.planned_keys('dev','utility');row={'case_id':'U-D-0000','mode':'original','repeat':0}
        with self.assertRaises(ValueError):r.complete_rows(keys,[row,row],[],None,'synthetic')
        with self.assertRaises(ValueError):r.complete_rows(keys,[dict(row,case_id='foreign')],[],None,'synthetic')

    def test_unavailable_ledger_reports_unknown_total_not_known_minimum_as_total(self):
        with tempfile.TemporaryDirectory() as parent:
            run=r.execution.PrivateRun(pathlib.Path(parent)/'run');run.write_json('build.json',{})
            run.write_bytes('attempts.jsonl',r.execution.canonical({'id':'a','programme_reservation_id':'r','cell_id':'U-D-0000/original/0','cost_nanos':20})+b'\n')
            def unavailable(_):raise OSError('synthetic private error')
            result=r.finalize(run,{'phase':'dev','run_id':'synthetic'},'utility',1,ledger_reader=unavailable)
            self.assertIsNone(result['financial']['cost_nanos'])
            self.assertEqual(result['financial']['known_minimum_cost_nanos'],20)
            self.assertFalse(result['execution_eligible']);run.close()
    def test_foreign_cell_charge_is_unattributed_not_eligible_or_discarded(self):
        with tempfile.TemporaryDirectory() as parent:
            run=r.execution.PrivateRun(pathlib.Path(parent)/'run');run.write_json('build.json',{})
            run.write_bytes('attempts.jsonl',r.execution.canonical({'id':'a','programme_reservation_id':'r','cell_id':'foreign/original/0','cost_nanos':20})+b'\n')
            ledger=[{'id':'r','cell_id':'foreign/original/0','state':'settled','worst':100,'actual':20}]
            result=r.finalize(run,{'phase':'dev','run_id':'synthetic'},'utility',1,ledger_reader=lambda _:ledger)
            self.assertEqual(result['unattributed_cost_nanos'],20)
            self.assertEqual(result['financial']['cost_nanos'],20)
            self.assertFalse(result['execution_eligible']);run.close()
    def test_inspection_failure_still_writes_closed_abort_metadata(self):
        with tempfile.TemporaryDirectory() as parent:
            run=r.execution.PrivateRun(pathlib.Path(parent)/'run');run.write_json('build.json',{})
            run.write_json('admission.json',{'phase':'dev','study_binding':{},'config':{},'admission_sha256':'a'*64})
            with mock.patch.object(r,'_phase_fixtures',side_effect=ValueError('uninspectable synthetic evidence')):
                result=r.finalize(run,{'phase':'dev','run_id':'synthetic'},'utility',1,ledger_reader=lambda _:[])
            self.assertFalse(result['execution_eligible']);self.assertTrue((run.path/'run.json').exists())
            self.assertNotIn('uninspectable synthetic evidence',str(result));run.close()

if __name__=='__main__':unittest.main()
