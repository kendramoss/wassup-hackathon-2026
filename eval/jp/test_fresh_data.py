"""Tests for the --data option of labels.py --fresh and fresh_twins.py. Run: python3 -I -B eval/jp/test_fresh_data.py"""
import json, os, subprocess, sys, tempfile, unittest

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.dirname(os.path.dirname(HERE))
R = {"id": "1", "agreement": "RCEP", "product_ja": "モーター", "inputs_ja": "鋼", "process_ja": "組立",
     "reasoning_ja": "「CTH」を満たす。", "answer_ja": "RCEP上の原産品と認められる。"}


def run(script, repo, *args):
    return subprocess.run([sys.executable, "-I", "-B", os.path.join(HERE, script), repo, *args], capture_output=True, text=True)


def put(repo, rel, rows):
    p = os.path.join(repo, rel)
    os.makedirs(os.path.dirname(p), exist_ok=True)
    with open(p, "w", encoding="utf-8") as f:
        for r in rows:
            f.write(json.dumps(r, ensure_ascii=False) + "\n")


class FreshData(unittest.TestCase):
    def test_labels_default_is_fresh_1126(self):
        with tempfile.TemporaryDirectory() as t:
            put(t, "data/jp/fresh-1126/rulings.jsonl", [R])
            put(t, "data/jp/fresh-1201/rulings.jsonl", [dict(R, id="2")])
            self.assertEqual(run("labels.py", t, "--fresh").stdout.strip(), "fresh labels written: 1")
            self.assertTrue(os.path.exists(os.path.join(t, "data/jp/fresh-1126/labels.jsonl")))
            self.assertFalse(os.path.exists(os.path.join(t, "data/jp/fresh-1201/labels.jsonl")))
            self.assertEqual(run("labels.py", t, "--fresh", "--check").stdout.strip(), "jp fresh labels ok")

    def test_labels_data(self):
        with tempfile.TemporaryDirectory() as t:
            put(t, "data/jp/fresh-1201/rulings.jsonl", [dict(R, id="2")])
            a = ["--fresh", "--data", "data/jp/fresh-1201"]
            self.assertEqual(run("labels.py", t, *a).stdout.strip(), "fresh labels written: 1")
            self.assertIn('"id": "2"', open(os.path.join(t, "data/jp/fresh-1201/labels.jsonl"), encoding="utf-8").read())
            self.assertEqual(run("labels.py", t, *a, "--check").stdout.strip(), "jp fresh labels ok")
            self.assertFalse(os.path.exists(os.path.join(t, "data/jp/fresh-1126")))

    def test_labels_data_needs_a_value_and_fresh(self):
        with tempfile.TemporaryDirectory() as t:
            self.assertNotEqual(run("labels.py", t, "--fresh", "--data").returncode, 0)
            self.assertNotEqual(run("labels.py", t, "--data", "data/jp/fresh-1201").returncode, 0)

    def test_twins_default_and_data(self):
        with tempfile.TemporaryDirectory() as t:
            put(t, "data/jp/rulings.jsonl", [dict(R, id="0")])
            put(t, "data/jp/fresh-1126/rulings.jsonl", [R])
            put(t, "data/jp/fresh-1201/rulings.jsonl", [dict(R, id="2", product_ja="全く違う物品の長い説明文です")])
            self.assertEqual(run("fresh_twins.py", t).stdout.strip(), "fresh 1 with a twin 1")
            self.assertEqual(run("fresh_twins.py", t, "--check").stdout.strip(), "jp fresh twins ok")
            self.assertFalse(os.path.exists(os.path.join(t, "data/jp/fresh-1201/twins.json")))
            a = ["--data", "data/jp/fresh-1201"]
            self.assertEqual(run("fresh_twins.py", t, *a).stdout.strip(), "fresh 1 with a twin 0")
            self.assertEqual(run("fresh_twins.py", t, *a, "--check").stdout.strip(), "jp fresh twins ok")
            self.assertNotEqual(run("fresh_twins.py", t, "--data").returncode, 0)

    def test_committed_defaults_unchanged(self):
        self.assertEqual(run("labels.py", REPO, "--fresh", "--check").stdout.strip(), "jp fresh labels ok")
        self.assertEqual(run("fresh_twins.py", REPO, "--check").stdout.strip(), "jp fresh twins ok")


if __name__ == "__main__":
    unittest.main()
