#!/usr/bin/env python3
"""Synthetic run-state/denominator tests, no providers or real budget."""
import importlib.util
import pathlib
import unittest

HERE=pathlib.Path(__file__).resolve().parent
spec=importlib.util.spec_from_file_location('study_execution',HERE/'study_execution.py')
execution=importlib.util.module_from_spec(spec);spec.loader.exec_module(execution)

class ExecutionTests(unittest.TestCase):
    def jobs(self):
        return [{'case_id':'synthetic-'+str(i),'mode':'original','repeat':0} for i in range(4)]
    def test_budget_halt_retains_all_planned_cells_and_prevents_later_dispatch(self):
        calls=[];rows=[]
        def dispatch(job):
            calls.append(job['case_id'])
            if len(calls)==2:raise execution.RunHalt('programme_admission_refused')
            return {'outcome':'answered','origin':'Mexico','confidence':.7}
        report=execution.execute(self.jobs(),dispatch,rows.append)
        self.assertEqual(len(calls),2)
        self.assertEqual(len(rows),4)
        self.assertEqual(report['status'],'ABORTED_PROGRAMME_ADMISSION')
        self.assertFalse(report['execution_eligible'])
        self.assertEqual(report['unexecuted_cells'],2)
        self.assertEqual([r['outcome'] for r in rows],['answered','error','blocked','blocked'])
        self.assertEqual([r['error_class'] for r in rows[2:]],['unexecuted_after_halt']*2)
    def test_cell_failure_remains_zero_without_fabricating_infrastructure_halt(self):
        rows=[]
        def dispatch(job):
            if job['case_id']=='synthetic-1':return {'outcome':'error','error_class':'provider_http_error'}
            return {'outcome':'answered','origin':'Mexico','confidence':.7}
        report=execution.execute(self.jobs(),dispatch,rows.append)
        self.assertEqual(report['status'],'COMPLETE')
        self.assertTrue(report['execution_eligible'])
        self.assertEqual(len(rows),4)
        self.assertEqual(rows[1]['outcome'],'error')
    def test_unhandled_adapter_failure_is_closed_abort_not_dropped_tail(self):
        rows=[]
        def dispatch(_):raise RuntimeError('synthetic operational detail must not appear')
        report=execution.execute(self.jobs(),dispatch,rows.append)
        self.assertEqual(report['status'],'ABORTED_ADAPTER')
        self.assertEqual(len(rows),4)
        self.assertNotIn('operational detail',str(report)+str(rows))
    def test_duplicate_or_mismatched_jobs_refuse(self):
        jobs=self.jobs()
        with self.assertRaises(ValueError):execution.execute(jobs+[jobs[0]],lambda _: {},lambda _:None)
        rows=[]
        report=execution.execute(jobs,lambda _: {'case_id':'foreign'},rows.append)
        self.assertEqual(report['status'],'ABORTED_ADAPTER')
        self.assertEqual(len(rows),4)

if __name__=='__main__':unittest.main()
