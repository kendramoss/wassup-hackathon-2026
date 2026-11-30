#!/usr/bin/env python3
"""Monetary floors survive duplicate answer rejection; synthetic ledgers only."""
import copy
import importlib.util
import json
import pathlib
import tempfile
import unittest
from unittest import mock

HERE=pathlib.Path(__file__).resolve().parent
spec=importlib.util.spec_from_file_location('execution_fix2_run',HERE/'study_run.py')
r=importlib.util.module_from_spec(spec);spec.loader.exec_module(r)

class MonetaryFloorTests(unittest.TestCase):
    def capture(self,cost=1500,reservation='reservation_a',cell='U-D-0000/original/0',ident='attempt_a'):
        return {'id':ident,'programme_reservation_id':reservation,'cell_id':cell,'status':'error','sent':True,'cost_nanos':cost,'reported_cost_nanos':cost,'charge_basis':'reserve_bound_uncertain','error_class':'settlement_failed'}
    def ledger(self,reservation='reservation_a',cell='U-D-0000/original/0'):
        return {'id':reservation,'cell_id':cell,'state':'sent','worst':1000,'actual':None}
    def finalize(self,captures,ledger,expected,*,unknown=False):
        with tempfile.TemporaryDirectory() as parent:
            run=r.execution.PrivateRun(pathlib.Path(parent)/'run');run.write_json('build.json',{})
            original=b''.join(r.execution.canonical(row)+b'\n' for row in captures)
            run.write_bytes('attempts.jsonl',original);run.write_bytes('cells.partial.jsonl',b'')
            def unavailable(_):raise OSError('synthetic unavailable ledger')
            with mock.patch.object(r,'_phase_fixtures',side_effect=AssertionError('no inputs for error tails')) as fixtures:
                report=r.finalize(run,{'phase':'dev','run_id':'synthetic'},'utility',1,ledger_reader=unavailable if ledger is None else lambda _:ledger)
                fixtures.assert_not_called()
            rows=[json.loads(line) for line in (run.path/'utility.jsonl').read_text().splitlines()]
            recovered=[json.loads(line) for line in (run.path/'attempts.reconciled.jsonl').read_text().splitlines()]
            self.assertFalse(report['execution_eligible']);self.assertEqual(len(rows),540)
            self.assertTrue(all(row['outcome'] in ('error','blocked') for row in rows))
            self.assertEqual((run.path/'attempts.jsonl').read_bytes(),original)
            self.assertEqual((run.path/'cells.partial.jsonl').read_bytes(),b'')
            if unknown:self.assertIsNone(report['financial']['cost_nanos'])
            else:self.assertEqual(report['financial']['cost_nanos'],expected)
            self.assertEqual(sum(row['raw_cost_nanos'] for row in rows)+report['unattributed_cost_nanos'],expected)
            self.assertEqual(len({row['programme_reservation_id'] for row in recovered}),len(recovered))
            self.assertTrue((run.path/'run.json').exists());run.close()
            return report,recovered
    def test_identical_duplicate_retains_higher_bill_once(self):
        row=self.capture();report,recovered=self.finalize([row,copy.deepcopy(row)],[self.ledger()],1500)
        self.assertEqual(len(recovered),1);self.assertEqual(recovered[0]['cost_nanos'],1500)
    def test_differing_duplicates_use_max_in_both_orders_not_first_last_or_sum(self):
        for costs in ((1500,1700),(1700,1500)):
            with self.subTest(costs=costs):self.finalize([self.capture(costs[0]),self.capture(costs[1])],[self.ledger()],1700)
    def test_reported_valid_charge_is_not_lost_when_booked_cost_is_lower(self):
        row=self.capture(1100);row['reported_cost_nanos']=1800
        self.finalize([row,copy.deepcopy(row)],[self.ledger()],1800)
    def test_duplicate_raw_id_keeps_distinct_reservations_once_each(self):
        a=self.capture();b=self.capture(1700,'reservation_b','U-D-0001/original/0')
        report,recovered=self.finalize([a,b],[self.ledger(),self.ledger('reservation_b','U-D-0001/original/0')],3200)
        self.assertEqual(len(recovered),2)
    def test_crossed_and_malformed_cell_content_cannot_erase_matching_money(self):
        for cell in ('foreign/original/0',[]):
            with self.subTest(cell=cell):
                a=self.capture();b=self.capture(1700,cell=cell)
                _,recovered=self.finalize([a,b],[self.ledger()],1700)
                self.assertEqual(recovered[0]['cell_id'],'U-D-0000/original/0')
    def test_unavailable_ledger_keeps_unknown_total_and_deduplicated_charge_evidence(self):
        row=self.capture();report,_=self.finalize([row,copy.deepcopy(row)],None,1500,unknown=True)
        self.assertEqual(report['financial']['accounting_status'],'UNAVAILABLE_NOT_ZERO')
        self.assertGreaterEqual(report['financial'].get('known_minimum_cost_nanos',0)+report['financial'].get('unconfirmed_capture_cost_nanos',0),1500)
    def test_unmatched_reservation_stays_unknown_without_summing_duplicates(self):
        row=self.capture();report,_=self.finalize([row,copy.deepcopy(row)],[],1500,unknown=True)
        self.assertEqual(report['financial']['unconfirmed_capture_cost_nanos'],1500)

if __name__=='__main__':unittest.main(verbosity=2)
