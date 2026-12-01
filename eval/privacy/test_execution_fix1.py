#!/usr/bin/env python3
"""Focused synthetic regressions for C review I-1/I-2; no live authority."""
import importlib.util
import json
import os
import pathlib
import subprocess
import tempfile
import unittest
from unittest import mock

HERE=pathlib.Path(__file__).resolve().parent
spec=importlib.util.spec_from_file_location('execution_fix1_run',HERE/'study_run.py')
r=importlib.util.module_from_spec(spec);spec.loader.exec_module(r)

class ExecutionFixTests(unittest.TestCase):
    def test_persistent_go_environment_cannot_supply_tags_or_overlay(self):
        with tempfile.TemporaryDirectory() as home:
            probe={'PATH':os.environ['PATH'],'HOME':home,'UNDE_SKIP_CONTAINER_TEST':'1','UNDE_CONTAINER_ENGINE':'/usr/bin/false','GOPROXY':'off','GOSUMDB':'off','GOTOOLCHAIN':'local','GOWORK':'off'}
            config=subprocess.check_output(['go','env','GOENV'],env=probe,text=True).strip()
            config=pathlib.Path(config);config.parent.mkdir(parents=True,exist_ok=True)
            overlay=pathlib.Path(home)/'owned-overlay.json';overlay.write_text('{"Replace":{}}')
            config.write_text('GOFLAGS=-tags=owned_fixture -overlay='+str(overlay)+'\n')
            with mock.patch.dict(os.environ,{'HOME':home,'GOFLAGS':'-tags=inherited_unbound'}):
                environment=r.clean_environment()
            observed=subprocess.check_output(['go','env','GOFLAGS'],env=environment,text=True).strip()
            self.assertEqual(observed,'','persistent settings changed the source-bound build')
            self.assertEqual(environment.get('GOENV'),'off')
            self.assertEqual(environment.get('GOFLAGS'),'')
            self.assertIn('owned_fixture',config.read_text())
    def fixture(self,parent,phase='dev',population='utility',raw=None,partial=None,metadata=None,ledger_unavailable=False):
        run=r.execution.PrivateRun(pathlib.Path(parent)/'run')
        key=r.planned_keys(phase,population)[0];cell='/'.join(map(str,key))
        captured={'id':'attempt_a','programme_reservation_id':'reservation_a','cell_id':cell,'status':'answered','cost_nanos':200}
        logical={'case_id':key[0],'mode':key[1],'repeat':key[2],'outcome':'answered','origin':'Mexico','confidence':.7,'in_scope':True,'answer_attempt_id':'attempt_a'}
        raw=r.execution.canonical(captured)+b'\n' if raw is None else raw(captured)
        partial=r.execution.canonical(logical)+b'\n' if partial is None else partial(logical)
        run.write_bytes('attempts.jsonl',raw);run.write_bytes('cells.partial.jsonl',partial)
        run.write_json('build.json',{'binary_sha256':'synthetic'})
        if metadata:
            name,value=metadata
            if name=='build.json':
                # Replace only our just-created synthetic input, before finalization.
                (run.path/name).unlink()
            run.write_bytes(name,value)
        ledger=[{'id':'reservation_a','cell_id':cell,'state':'settled','worst':1000,'actual':200}]
        def unavailable(_):raise OSError('synthetic detail must stay private')
        reader=unavailable if ledger_unavailable else lambda _:ledger
        with mock.patch.object(r,'_phase_fixtures',side_effect=AssertionError('case data opened for an error tail')) as inputs:
            result=r.finalize(run,{'phase':phase,'run_id':'synthetic'},population,1,ledger_reader=reader)
            inputs.assert_not_called()
        self.assertFalse(result['execution_eligible'])
        self.assertTrue(result['execution_status'].startswith('ABORTED'))
        self.assertTrue((run.path/'run.json').exists())
        output='utility.jsonl' if population=='utility' else 'supplemental.jsonl'
        rows=[json.loads(line) for line in (run.path/output).read_text().splitlines()]
        self.assertEqual(len(rows),len(r.planned_keys(phase,population)))
        self.assertTrue(all(row['outcome'] in ('blocked','error') for row in rows))
        self.assertEqual((run.path/'attempts.jsonl').read_bytes(),raw)
        self.assertEqual((run.path/'cells.partial.jsonl').read_bytes(),partial)
        if metadata:self.assertEqual((run.path/metadata[0]).read_bytes(),metadata[1])
        self.assertNotIn('synthetic detail must stay private',str(result))
        if not ledger_unavailable:
            self.assertEqual(result['financial']['cost_nanos'],200)
            self.assertEqual(sum(row['raw_cost_nanos'] for row in rows),200)
        run.close()
        return result
    def test_duplicate_logical_after_settled_attempt_keeps_full_grid_and_charge(self):
        with tempfile.TemporaryDirectory() as parent:self.fixture(parent,partial=lambda row:(r.execution.canonical(row)+b'\n')*2)
    def test_unplanned_or_malformed_logical_records_are_rejected_as_a_whole(self):
        variants=[lambda row:r.execution.canonical(dict(row,case_id='foreign'))+b'\n',
                  lambda row:b'[]\n',lambda row:b'null\n',
                  lambda row:r.execution.canonical(dict(row,repeat=[]))+b'\n',
                  lambda row:r.execution.canonical(dict(row,outcome={}))+b'\n',
                  lambda row:b'{"torn":']
        for variant in variants:
            with self.subTest(variant=variants.index(variant)),tempfile.TemporaryDirectory() as parent:self.fixture(parent,partial=variant)
    def test_malformed_or_duplicated_captured_records_recover_independent_ledger(self):
        variants=[lambda row:b'[]\n',lambda row:b'null\n',
                  lambda row:r.execution.canonical(dict(row,cost_nanos='invalid'))+b'\n',
                  lambda row:r.execution.canonical(dict(row,cell_id=[]))+b'\n',
                  lambda row:r.execution.canonical(dict(row,cell_id='foreign/original/0'))+b'\n',
                  lambda row:(r.execution.canonical(row)+b'\n')*2,
                  lambda row:b'{"torn":']
        for variant in variants:
            with self.subTest(variant=variants.index(variant)),tempfile.TemporaryDirectory() as parent:self.fixture(parent,raw=variant)
    def test_metadata_shapes_and_parse_errors_cannot_escape_total_finalization(self):
        for name in ('admission.json','plan.json','execution.json','build.json'):
            for raw in (b'[]',b'null',b'"wrong shape"',b'{"torn":'):
                with self.subTest(name=name,raw=raw),tempfile.TemporaryDirectory() as parent:self.fixture(parent,metadata=(name,raw))
    def test_invalid_plan_job_does_not_drop_reserved_or_supplemental_tails(self):
        for phase,population in (('reserved','utility'),('reserved','supplemental')):
            with self.subTest(population=population),tempfile.TemporaryDirectory() as parent:
                self.fixture(parent,phase,population,metadata=('plan.json',b'{"jobs":[null]}'))
    def test_unavailable_ledger_and_invalid_cost_remain_unknown_not_zero(self):
        with tempfile.TemporaryDirectory() as parent:
            result=self.fixture(parent,raw=lambda row:r.execution.canonical(dict(row,cost_nanos='not money'))+b'\n',ledger_unavailable=True)
            self.assertIsNone(result['financial']['cost_nanos'])
            self.assertEqual(result['financial']['known_minimum_cost_nanos'],0)
            self.assertEqual(result['financial']['accounting_status'],'UNAVAILABLE_NOT_ZERO')

if __name__=='__main__':unittest.main(verbosity=2)
