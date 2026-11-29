#!/usr/bin/env python3
"""Temporary-ledger programme coordination tests; no actual funds or calls."""
import hashlib
import importlib.util
import json
import pathlib
import subprocess
import sys
import tempfile
import unittest

HERE=pathlib.Path(__file__).resolve().parent
MODULE=HERE/'programme_budget.py'
spec=importlib.util.spec_from_file_location('programme_budget',MODULE)
budget=importlib.util.module_from_spec(spec)
spec.loader.exec_module(budget)


class ProgrammeTests(unittest.TestCase):
    def fixture(self,spent='900'):
        tmp=tempfile.TemporaryDirectory(prefix='programme-budget-')
        self.addCleanup(tmp.cleanup)
        root=pathlib.Path(tmp.name)
        ledger=root/'history.jsonl'
        ledger.write_text('{"ts":"synthetic","usd":'+spent+',"note":"existing history"}\n')
        ledger.chmod(0o600)
        return root,ledger,budget.ProgrammeLedger(ledger)

    def authorize(self,ledger,coordinator):
        status=coordinator.status()
        authorization={'schema_version':1,'calls_authorized':True,'programme_id':status['programme_id'],
                       'reviewed_coordinator_sha256':hashlib.sha256(MODULE.read_bytes()).hexdigest(),
                       'review_receipt_sha256':'a'*64,'ceiling_usd':'1000'}
        p=pathlib.Path(str(ledger)+'.authorization.json')
        p.write_text(json.dumps(authorization));p.chmod(0o600)

    def test_missing_review_authorization_blocks_without_changing_history(self):
        _,ledger,c=self.fixture()
        before=ledger.read_bytes()
        with self.assertRaisesRegex(budget.BudgetError,'authorization'):
            c.reserve('10','run-test','cell-test')
        self.assertEqual(ledger.read_bytes(),before)
        self.assertEqual(c.status()['spent_usd'],'900')
        self.assertFalse(c.status()['calls_authorized'])

    def test_signed_legacy_float_history_is_preserved_and_rounded_conservatively(self):
        _,ledger,c=self.fixture()
        ledger.write_text('{"usd":900.1234567890000179,"note":"old floating report"}\n{"usd":-5.123456789,"note":"old credit"}\n')
        before=ledger.read_bytes()
        self.assertEqual(c.status()['spent_usd'],'895.000000001')
        self.authorize(ledger,c)
        held=c.reserve('104.999999999','run-test','cell-test')
        with self.assertRaises(budget.BudgetError):c.reserve('.000000001','run-test','cell-other')
        c.release(held['reservation_id'])
        self.assertEqual(ledger.read_bytes(),before)
        with self.assertRaises(budget.BudgetError):c.add('-1','new credits are not permitted')
        p=subprocess.run([sys.executable,'-I','-B',str(MODULE),str(ledger),'total'],capture_output=True,text=True,check=True)
        self.assertEqual(p.stdout.strip(),'895.0000')

    def test_reserve_settle_release_and_compatibility_keep_exact_history(self):
        _,ledger,c=self.fixture();self.authorize(ledger,c)
        before=ledger.read_bytes()
        first=c.reserve('60','run-test','cell-1')
        second=c.reserve('40','run-test','cell-2')
        self.assertEqual(c.status()['available_usd'],'0')
        with self.assertRaisesRegex(budget.BudgetError,'ceiling'):
            c.reserve('.000000001','run-test','cell-3')
        c.settle(first['reservation_id'],'12.123456789')
        c.settle(first['reservation_id'],'12.123456789')
        with self.assertRaises(budget.BudgetError):
            c.settle(first['reservation_id'],'12.12')
        c.release(second['reservation_id'])
        self.assertEqual(c.status()['spent_usd'],'912.123456789')
        self.assertEqual(c.status()['reserved_usd'],'0')
        c.add('1.000000001','legacy historical reporting')
        self.assertEqual(c.status()['spent_usd'],'913.12345679')
        self.assertTrue(ledger.read_bytes().startswith(before))
        self.assertEqual(len(ledger.read_text().splitlines()),3)

    def test_only_observed_owner_process_can_settle_or_release(self):
        _,ledger,c=self.fixture();self.authorize(ledger,c)
        r=c.reserve('10','run-test','cell-test')
        code="import importlib.util,sys;s=importlib.util.spec_from_file_location('b',sys.argv[1]);m=importlib.util.module_from_spec(s);s.loader.exec_module(m);c=m.ProgrammeLedger(sys.argv[2]);\ntry:c.release(sys.argv[3])\nexcept m.BudgetError:sys.exit(0)\nsys.exit(3)"
        p=subprocess.run([sys.executable,'-I','-B','-c',code,str(MODULE),str(ledger),r['reservation_id']],capture_output=True)
        self.assertEqual(p.returncode,0)
        c.release(r['reservation_id'])
        self.assertEqual(c.status()['available_usd'],'100')

    def test_review_revocation_stops_reserved_attempt_before_sent_transition(self):
        _,ledger,c=self.fixture();self.authorize(ledger,c)
        r=c.reserve('10','run-test','cell-test')
        auth=pathlib.Path(str(ledger)+'.authorization.json')
        record=json.loads(auth.read_text());record['calls_authorized']=False;auth.write_text(json.dumps(record))
        with self.assertRaises(budget.BudgetError):c.mark_sent(r['reservation_id'])
        c.release(r['reservation_id'])
        self.assertEqual(c.status()['reserved_usd'],'0')

    def test_sent_attempt_cannot_be_released_or_settled_as_free(self):
        _,ledger,c=self.fixture();self.authorize(ledger,c)
        r=c.reserve('25','run-test','cell-test')
        c.mark_sent(r['reservation_id'])
        with self.assertRaises(budget.BudgetError):c.mark_sent(r['reservation_id'])
        self.assertEqual(c.status()['reserved_usd'],'25')
        with self.assertRaises(budget.BudgetError):c.release(r['reservation_id'])
        with self.assertRaises(budget.BudgetError):c.settle(r['reservation_id'],'0')
        c.settle(r['reservation_id'],'2.50')
        self.assertEqual(c.status()['spent_usd'],'902.5')
        self.assertEqual(c.status()['reserved_usd'],'0')

    def test_dead_owner_is_never_refunded_as_uncertain(self):
        _,ledger,c=self.fixture();self.authorize(ledger,c)
        code="import importlib.util,json,sys;s=importlib.util.spec_from_file_location('b',sys.argv[1]);m=importlib.util.module_from_spec(s);s.loader.exec_module(m);print(json.dumps(m.ProgrammeLedger(sys.argv[2]).reserve('25','run-crash','cell-crash')))"
        p=subprocess.run([sys.executable,'-I','-B','-c',code,str(MODULE),str(ledger)],capture_output=True,text=True,check=True)
        r=json.loads(p.stdout)
        self.assertEqual(c.status()['reserved_usd'],'25')
        c.reconcile_uncertain(r['reservation_id'])
        self.assertEqual(c.status()['spent_usd'],'925')
        self.assertEqual(c.status()['reserved_usd'],'0')
        with self.assertRaises(budget.BudgetError):c.release(r['reservation_id'])

    def test_multiprocess_reservations_cannot_overdraw(self):
        root,ledger,c=self.fixture();self.authorize(ledger,c)
        worker=root/'worker.py'
        worker.write_text("""import importlib.util,json,pathlib,sys,time
s=importlib.util.spec_from_file_location('b',sys.argv[1]);m=importlib.util.module_from_spec(s);s.loader.exec_module(m)
c=m.ProgrammeLedger(sys.argv[2]);out=pathlib.Path(sys.argv[3]);release=pathlib.Path(sys.argv[4])
try:r=c.reserve('20','run-concurrent','cell-'+out.name);out.write_text(json.dumps(r))
except m.BudgetError:out.write_text('{}');sys.exit(0)
end=time.monotonic()+20
while not release.exists() and time.monotonic()<end:time.sleep(.01)
c.release(r['reservation_id'])
""")
        release=root/'release'
        processes=[]
        for i in range(10):
            processes.append(subprocess.Popen([sys.executable,'-I','-B',str(worker),str(MODULE),str(ledger),str(root/f'result-{i}'),str(release)],stdout=subprocess.PIPE,stderr=subprocess.PIPE))
        import time
        end=time.monotonic()+20
        while len(list(root.glob('result-*')))<10 and time.monotonic()<end:time.sleep(.01)
        self.assertEqual(len(list(root.glob('result-*'))),10)
        status=c.status()
        self.assertEqual(status['spent_usd'],'900');self.assertEqual(status['reserved_usd'],'100')
        self.assertEqual(sum(bool(json.loads(p.read_text())) for p in root.glob('result-*')),5)
        release.touch()
        for p in processes:
            stdout,stderr=p.communicate(timeout=20)
            self.assertEqual(p.returncode,0,(stdout,stderr))
        self.assertEqual(c.status()['available_usd'],'100')

    def test_history_mutation_or_uncoordinated_append_fails_closed(self):
        _,ledger,c=self.fixture();self.authorize(ledger,c)
        r=c.reserve('10','run-test','cell-test')
        before=ledger.read_bytes()
        ledger.write_bytes(before.replace(b'900',b'800'))
        with self.assertRaises(budget.BudgetError):c.status()
        ledger.write_bytes(before)
        with ledger.open('ab') as f:f.write(b'{"usd":1,"note":"uncoordinated"}\n')
        with self.assertRaises(budget.BudgetError):c.reserve('1','run-test','cell-other')

    def test_legacy_add_shares_cap_and_does_not_authorize_calls(self):
        _,ledger,c=self.fixture();self.authorize(ledger,c)
        r=c.reserve('100','run-test','cell-test')
        with self.assertRaisesRegex(budget.BudgetError,'ceiling'):c.add('1','legacy report')
        c.release(r['reservation_id'])
        c.add('1','legacy report')
        self.assertEqual(c.status()['spent_usd'],'901')
        auth=pathlib.Path(str(ledger)+'.authorization.json');auth.unlink()
        self.assertFalse(c.status()['calls_authorized'])
        with self.assertRaises(budget.BudgetError):c.reserve('1','run-test','cell-no')

    def test_committed_settlement_recovers_its_missing_legacy_mirror_once(self):
        _,ledger,c=self.fixture();self.authorize(ledger,c)
        before=ledger.read_bytes()
        r=c.reserve('10','run-test','cell-test')
        c.settle(r['reservation_id'],'3.25')
        final=ledger.read_bytes()
        ledger.write_bytes(before)
        self.assertEqual(c.status()['spent_usd'],'903.25')
        self.assertEqual(ledger.read_bytes(),final)
        self.assertEqual(c.status()['spent_usd'],'903.25')
        self.assertEqual(ledger.read_bytes(),final)

    def test_unsafe_files_and_changed_reviewed_code_do_not_authorize(self):
        root,ledger,c=self.fixture();self.authorize(ledger,c)
        auth=pathlib.Path(str(ledger)+'.authorization.json')
        record=json.loads(auth.read_text());record['reviewed_coordinator_sha256']='f'*64
        auth.write_text(json.dumps(record))
        with self.assertRaises(budget.BudgetError):c.reserve('1','run-test','cell-test')
        self.authorize(ledger,c)
        target=root/'unrelated';target.write_text('do not touch')
        c.dbpath.symlink_to(target)
        with self.assertRaises(budget.BudgetError):c.reserve('1','run-test','cell-test')
        self.assertEqual(target.read_text(),'do not touch')

    def test_known_overrun_is_durable_accounting_and_programme_halt(self):
        _,ledger,c=self.fixture('999.9');self.authorize(ledger,c)
        before=ledger.read_bytes()
        r=c.reserve('.003532','run-test','cell-test')
        c.mark_sent(r['reservation_id'])
        c.incident(r['reservation_id'],'.9','cost_bound_exceeded')
        c.incident(r['reservation_id'],'.9','cost_bound_exceeded')
        with self.assertRaises(budget.BudgetError):c.incident(r['reservation_id'],'.8','cost_bound_exceeded')
        status=budget.ProgrammeLedger(ledger).status()
        self.assertEqual(status['spent_usd'],'1000.8')
        self.assertEqual(status['reserved_usd'],'0')
        self.assertEqual(status['ceiling_usd'],'1000')
        self.assertTrue(status['halted'])
        self.assertFalse(status['calls_authorized'])
        code="import importlib.util,sys;s=importlib.util.spec_from_file_location('b',sys.argv[1]);m=importlib.util.module_from_spec(s);s.loader.exec_module(m);c=m.ProgrammeLedger(sys.argv[2]);\ntry:c.reserve('.000000001','new-process','new-cell')\nexcept m.BudgetError:sys.exit(0)\nsys.exit(3)"
        p=subprocess.run([sys.executable,'-I','-B','-c',code,str(MODULE),str(ledger)],capture_output=True)
        self.assertEqual(p.returncode,0)
        final=ledger.read_bytes();ledger.write_bytes(before)
        self.assertEqual(budget.ProgrammeLedger(ledger).status()['spent_usd'],'1000.8')
        self.assertEqual(ledger.read_bytes(),final)
        self.assertEqual(len(final.splitlines()),2)
        with self.assertRaises(budget.BudgetError):c.settle(r['reservation_id'],'.003532')
        with self.assertRaises(budget.BudgetError):c.release(r['reservation_id'])

    def test_incident_halts_existing_unsent_and_survives_authorization_rewrite(self):
        _,ledger,c=self.fixture();self.authorize(ledger,c)
        first=c.reserve('1','run-test','cell-first')
        pending=c.reserve('1','run-test','cell-pending')
        with self.assertRaises(budget.BudgetError):c.incident(first['reservation_id'],'1','token_bound_exceeded')
        c.mark_sent(first['reservation_id'])
        with self.assertRaises(budget.BudgetError):c.incident(first['reservation_id'],'.5','token_bound_exceeded')
        c.incident(first['reservation_id'],'1','token_bound_exceeded')
        self.authorize(ledger,c)
        self.assertFalse(c.status()['calls_authorized'])
        with self.assertRaises(budget.BudgetError):c.mark_sent(pending['reservation_id'])
        c.release(pending['reservation_id'])
        self.assertEqual(c.status()['spent_usd'],'901')
        self.assertEqual(c.status()['reserved_usd'],'0')

    def test_cli_uses_parent_identity_not_caller_owner_fields(self):
        _,ledger,c=self.fixture();self.authorize(ledger,c)
        request={'worst_usd':'1','run_id':'run-cli','cell_id':'cell-cli','owner':'forged'}
        p=subprocess.run([sys.executable,'-I','-B',str(MODULE),str(ledger),'reserve'],input=json.dumps(request),text=True,capture_output=True)
        self.assertNotEqual(p.returncode,0)
        self.assertEqual(c.status()['reserved_usd'],'0')


if __name__=='__main__':unittest.main()
