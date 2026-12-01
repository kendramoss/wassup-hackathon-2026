#!/usr/bin/env python3
"""Synthetic-only execution recovery, no operational authority."""
import importlib.util
import pathlib
import tempfile
import unittest

HERE=pathlib.Path(__file__).resolve().parent
spec=importlib.util.spec_from_file_location('execution',HERE/'study_execution.py')
e=importlib.util.module_from_spec(spec);spec.loader.exec_module(e)

class DurabilityTests(unittest.TestCase):
    def jobs(self):return [{'case_id':f'synthetic-{i}','mode':'original','repeat':0,'input':{'notes':['unchanged']}} for i in range(3)]
    def test_dispatch_cannot_mutate_future_jobs_or_original_nested_values(self):
        jobs=self.jobs();seen=[]
        def dispatch(job):
            seen.append(job['input']['notes'][:]);job['input']['notes'].append('changed')
            if len(seen)==1:jobs[1]['input']['notes'].append('external')
            return {'outcome':'error'}
        e.execute(jobs,dispatch,lambda _:None)
        self.assertEqual(seen,[['unchanged']]*3)
        self.assertEqual(jobs[0]['input']['notes'],['unchanged'])
    def test_exception_after_attempt_does_not_erase_cost_or_id(self):
        attempts=[];rows=[]
        def dispatch(job):
            attempts.append({'id':'attempt_a','cell_id':'synthetic-0/original/0','status':'error','cost_nanos':1234567,'latency_ms':4})
            raise RuntimeError('private detail must not escape')
        result=e.execute(self.jobs(),dispatch,rows.append,attempts=lambda:attempts)
        self.assertFalse(result['execution_eligible'])
        self.assertEqual(rows[0]['attempts'][0]['attempt_id'],'attempt_a')
        self.assertAlmostEqual(rows[0]['cost_usd'],.001234567)
        self.assertEqual(rows[1]['attempts'],[])
        self.assertNotIn('private detail',str(rows))
    def test_reconcile_counts_uncertain_ledger_without_capture_once(self):
        raw=[{'id':'a','programme_reservation_id':'reservation_a','cell_id':'synthetic-0/original/0','status':'answered','cost_nanos':10}]
        ledger=[{'id':'reservation_a','cell_id':'synthetic-0/original/0','state':'settled','worst':100,'actual':10},
                {'id':'reservation_b','cell_id':'synthetic-0/original/0','state':'sent','worst':500,'actual':None}]
        rows,summary=e.reconcile_attempts(raw,ledger)
        self.assertEqual(sum(r['cost_nanos'] for r in rows),510)
        self.assertEqual(len(rows),2)
        self.assertFalse(summary['complete'])
        self.assertEqual(summary['uncertain_reservations'],1)
    def test_private_artifact_creation_refuses_reuse_and_symlink(self):
        with tempfile.TemporaryDirectory() as parent:
            path=pathlib.Path(parent)/'run'
            run=e.PrivateRun(path)
            run.write_json('plan.json',{'status':'unexecuted'})
            self.assertEqual(path.stat().st_mode&0o777,0o700)
            self.assertEqual((path/'plan.json').stat().st_mode&0o777,0o600)
            with self.assertRaises((ValueError,FileExistsError)):e.PrivateRun(path)
            (path/'link.json').symlink_to(path/'plan.json')
            with self.assertRaises((ValueError,FileExistsError)):run.write_json('link.json',{})
    def test_invalid_or_foreign_attempt_is_not_silently_ignored(self):
        with self.assertRaises(ValueError):e.reconcile_attempts([{'id':'a','programme_reservation_id':'x','cell_id':'a/original/0','cost_nanos':-1}],[])

if __name__=='__main__':unittest.main()
