"""Tests for summarize.py. Run: python3 -I -B eval/rescore/test_summarize.py"""
import json, os, sys, tempfile, unittest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import summarize as s  # noqa: E402


class Summarize(unittest.TestCase):
    def test_wilson(self):
        self.assertEqual(s.wilson(77, 83), [0.8511, 0.9665])  # D154's interval
        self.assertIsNone(s.wilson(0, 0))

    def _repo(self, monthly, runlog):
        repo = tempfile.mkdtemp()
        os.makedirs(os.path.join(repo, "eval/rescore/2026-12"))
        os.makedirs(os.path.join(repo, "eval/results"))
        json.dump({"monthly": monthly, "date_min": None, "date_max": None},
                  open(os.path.join(repo, "eval/rescore/2026-12/splits.json"), "w"))
        with open(os.path.join(repo, "eval/results/RUNLOG.jsonl"), "w") as f:
            f.writelines(json.dumps(r) + "\n" for r in runlog)
        return repo

    def test_empty_month(self):
        out = s.build(self._repo([], []), "2026-12")
        self.assertEqual(out["cbp"]["cases"], 0)
        self.assertIsNone(out["cbp"]["accuracy"])
        self.assertEqual(out["japan"]["cases"], 0)

    def _jp_report(self, repo, new, date="2026-12-01"):
        d = os.path.join(repo, "eval/refresh", date)
        os.makedirs(d)
        json.dump({"date": date, "new": new}, open(os.path.join(d, "jp_report.json"), "w"))

    def test_japan_new_rulings_not_scored(self):
        repo = self._repo([], [])
        self._jp_report(repo, 25)
        jp = s.build(repo, "2026-12")["japan"]
        self.assertEqual(jp["cases"], 0)
        self.assertIsNone(jp["accuracy"])
        self.assertEqual(jp["new_rulings"], 25)
        self.assertEqual(jp["note"], "25 new Japan Customs rulings found by the refresh; not translated, labelled or scored")

    def test_japan_no_new_rulings_keeps_note(self):
        repo = self._repo([], [])
        self._jp_report(repo, 0)
        jp = s.build(repo, "2026-12")["japan"]
        self.assertEqual(jp["note"], "no new Japan Customs rulings; nothing scored")
        self.assertNotIn("new_rulings", jp)

    def _metrics(self, repo, name, k=7, n=25):
        with open(os.path.join(repo, "eval/jp", name), "w") as f:
            json.dump({"criterion_match": {"k": k, "n": n}}, f)

    def test_japan_scored_with_jp_tag(self):
        repo = self._repo([], [])
        os.makedirs(os.path.join(repo, "eval/jp"))
        self._metrics(repo, "jp-fresh_1201-m-p-litellm-rescore-2026-12-jp-metrics.json")
        jp = s.build(repo, "2026-12")["japan"]
        self.assertEqual((jp["correct"], jp["cases"]), (7, 25))
        self.assertTrue(jp["metrics"].endswith("rescore-2026-12-jp-metrics.json"))

    def test_japan_scored_with_legacy_tag(self):
        repo = self._repo([], [])
        os.makedirs(os.path.join(repo, "eval/jp"))
        self._metrics(repo, "jp-fresh_1201-m-p-litellm-rescore-2026-12-metrics.json", 3, 4)
        self.assertEqual(s.build(repo, "2026-12")["japan"]["cases"], 4)

    def test_japan_ambiguous_metrics_rejected(self):
        repo = self._repo([], [])
        os.makedirs(os.path.join(repo, "eval/jp"))
        self._metrics(repo, "jp-fresh_1201-m-p-litellm-rescore-2026-12-jp-metrics.json")
        self._metrics(repo, "jp-fresh_1201_notwin-m-p-litellm-rescore-2026-12-jp-metrics.json")
        with self.assertRaises(SystemExit):
            s.build(repo, "2026-12")
        self._metrics(repo, "jp-fresh_1201-m-p-litellm-rescore-2026-12-metrics.json")
        os.remove(os.path.join(repo, "eval/jp/jp-fresh_1201_notwin-m-p-litellm-rescore-2026-12-jp-metrics.json"))
        with self.assertRaises(SystemExit):
            s.build(repo, "2026-12")

    def test_japan_other_month_tag_ignored(self):
        repo = self._repo([], [])
        os.makedirs(os.path.join(repo, "eval/jp"))
        self._metrics(repo, "jp-fresh_1201-m-p-litellm-rescore-2027-01-jp-metrics.json")
        self.assertEqual(s.build(repo, "2026-12")["japan"]["cases"], 0)

    def test_scored_month(self):
        run = {"split": "monthly", "run": "monthly-gemini-4-argon-prec-engine-v1-litellm-router-rescore-2026-12", "correct": 9, "cases": 10}
        other = {"split": "monthly", "run": "x-rescore-2026-11", "correct": 1, "cases": 1}
        out = s.build(self._repo(["N1"] * 10, [run, other]), "2026-12")
        self.assertEqual((out["cbp"]["correct"], out["cbp"]["cases"], out["cbp"]["accuracy"]), (9, 10, 0.9))

    def test_needs_one_run(self):
        with self.assertRaises(SystemExit):
            s.build(self._repo(["N1"], []), "2026-12")


if __name__ == "__main__":
    unittest.main()
