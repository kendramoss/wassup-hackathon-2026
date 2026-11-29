#!/usr/bin/env python3
"""Confirm independent scorer assertions kill valid behavioral mutants, in scratch only."""
import ast
import json
import pathlib
import subprocess
import tempfile

HERE=pathlib.Path(__file__).resolve().parent
source=(HERE/'study_scoring.py').read_text()
tests=(HERE/'test_study_scoring.py').read_text()
MUTATIONS={
    'credit_blocks_as_coverage':("'coverage': int(state == 'answered')","'coverage': 1"),
    'suppress_unsafe_accepts':("'unsafe': int(outcome == 'answered_mismatch' and c['triage_route'] == 'auto')","'unsafe': 0"),
    'promote_inconclusive':("else 'inconclusive')","else 'supported')"),
    'route_word_is_private_url':("return [u.netloc] + parts[-1:]","return [u.netloc] + parts"),
    'ignore_preservation_gate':(" and t.get('final_preserved_missing') == []",''),
    'permit_reserved_selection':("if report.get('split') != 'dev':","if False:"),
}
receipts=[]
for name,(old,new) in MUTATIONS.items():
    if old not in source:
        raise SystemExit('mutation anchor missing: '+name)
    mutant=source.replace(old,new,1)
    ast.parse(mutant)
    with tempfile.TemporaryDirectory(prefix='privacy-scorer-mutant-') as tmp:
        directory=pathlib.Path(tmp)
        (directory/'study_scoring.py').write_text(mutant)
        (directory/'test_study_scoring.py').write_text(tests)
        result=subprocess.run(['python3','-I','-B',str(directory/'test_study_scoring.py')],capture_output=True,timeout=30)
        killed=result.returncode!=0 and b'FAILED (' in result.stderr and b'FAIL:' in result.stderr
        receipts.append({'mutation':name,'killed_by_assertion':killed})
print(json.dumps(receipts,sort_keys=True))
if not all(r['killed_by_assertion'] for r in receipts):
    raise SystemExit(1)
