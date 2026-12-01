"""Tests for promote_pool.py. Run: python3 -I -B eval/rescore/test_promote_pool.py"""
import hashlib, json, os, sys, tempfile, unittest

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import promote_pool as p  # noqa: E402

ROOT = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..")


def row(i, date, regime="substantial_transformation"):
    return json.dumps({"ruling": i, "date": date, "collection": "NY", "subject": "s", "regime": regime,
                       "multi_country": True, "method": "regex", "primary_origin": "China", "evidence": []})


def write(repo, rel, text):
    path = os.path.join(repo, rel)
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "w", encoding="utf-8") as f:
        f.write(text)


def read(repo, rel):
    with open(os.path.join(repo, rel), encoding="utf-8") as f:
        return f.read()


class Promote(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        r = self.repo = self.tmp.name
        write(r, p.LABELS, row("N1", "2026-09-01") + "\n")
        write(r, p.USMCA, row("N0", "2026-08-01", "part102_tariff_shift") + "\n")
        write(r, "eval/data/labels.jsonl", row("N1", "2026-09-01") + "\n")
        write(r, p.FACTS + "/N1.txt", "old\n")
        write(r, p.FACTS + "/N0.txt", "old0\n")
        write(r, p.SUMS, "x  data/labels.jsonl\ny  splits/splits_final.json\n")
        m = "eval/rescore/2026-12"
        write(r, m + "/labels.jsonl", "\n".join([row("N2", "2026-11-02"), row("N3", "2026-11-03"), row("N4", "2026-11-04"),
                                                 row("N1", "2026-09-01")]) + "\n")
        write(r, m + "/labels_usmca.jsonl", row("N3", "2026-11-03", "part102_tariff_shift") + "\n")
        write(r, m + "/splits.json", "{}\n")
        write(r, m + "/facts/N2.txt", "two\n")
        write(r, m + "/facts/N3.txt", "three\n")
        write(r, m + "/facts/N1.txt", "changed\n")

    def tearDown(self):
        self.tmp.cleanup()

    def run_month(self):
        return p.promote_month(self.repo, "2026-12", "2026-12-01", "abc123")

    def test_adds_routes_and_records(self):
        e = self.run_month()
        self.assertEqual(e["rulings"], ["N2", "N3"])
        self.assertEqual(e["usmca"], ["N3"])
        self.assertEqual(e["without_facts"], ["N4"])
        self.assertEqual((e["promoted_on"], e["source_commit"]), ("2026-12-01", "abc123"))
        self.assertEqual(p.ids_of(p.lines(os.path.join(self.repo, p.LABELS))), ["N1", "N2", "N3"])
        self.assertEqual(p.ids_of(p.lines(os.path.join(self.repo, p.USMCA))), ["N0", "N3"])
        self.assertEqual(read(self.repo, "eval/data/labels.jsonl"), row("N1", "2026-09-01") + "\n")
        self.assertEqual(read(self.repo, p.FACTS + "/N3.txt"), "three\n")
        self.assertEqual(json.loads(read(self.repo, p.MANIFEST))["promotions"][0]["name"], "2026-12")

    def test_keeps_existing_entries_and_facts(self):
        self.run_month()
        self.assertEqual(read(self.repo, p.FACTS + "/N1.txt"), "old\n")
        self.assertTrue(read(self.repo, p.LABELS).startswith(row("N1", "2026-09-01") + "\n"))

    def test_second_run_changes_nothing(self):
        self.run_month()
        snap = {rel: read(self.repo, rel) for rel in (p.LABELS, p.USMCA, p.MANIFEST, p.SUMS)}
        self.assertIsNone(self.run_month())
        self.assertEqual(snap, {rel: read(self.repo, rel) for rel in snap})

    def test_no_duplicate_ids_when_manifest_lost(self):
        self.run_month()
        os.remove(os.path.join(self.repo, p.MANIFEST))
        e = self.run_month()
        self.assertEqual(e["rulings"], [])
        ids = p.ids_of(p.lines(os.path.join(self.repo, p.LABELS)))
        self.assertEqual(len(ids), len(set(ids)))

    def test_month_without_usmca_file_adds_none(self):
        os.remove(os.path.join(self.repo, "eval/rescore/2026-12/labels_usmca.jsonl"))
        e = self.run_month()
        self.assertEqual(e["usmca"], [])
        self.assertEqual(len(p.lines(os.path.join(self.repo, p.USMCA))), 1)

    def test_sums_updated(self):
        self.run_month()
        sums = dict(l.split("  ", 1)[::-1] for l in read(self.repo, p.SUMS).splitlines())
        for k, rel in p.PINNED.items():
            self.assertEqual(sums[k], p.digest(os.path.join(self.repo, rel)))
        self.assertEqual(sums["splits/splits_final.json"], "y")
        self.assertEqual(sums["data/labels.jsonl"], "x")

    def test_before_promotes_only_earlier_frozen_months(self):
        write(self.repo, "eval/rescore/2027-01/labels.jsonl", row("N9", "2026-12-05") + "\n")
        write(self.repo, "eval/rescore/2027-01/splits.json", "{}\n")
        write(self.repo, "eval/rescore/2027-01/facts/N9.txt", "nine\n")
        self.assertEqual(p.frozen_months(self.repo), ["2026-12", "2027-01"])
        import io, contextlib
        sys.argv = ["x", self.repo, "--before", "2027-01", "--date", "2027-01-01", "--commit", "c"]
        with contextlib.redirect_stdout(io.StringIO()):
            p.main()
        names = [e["name"] for e in json.loads(read(self.repo, p.MANIFEST))["promotions"]]
        self.assertEqual(names, ["2026-12"])


class Committed(unittest.TestCase):
    def test_every_manifest_ruling_is_in_the_pool_with_facts(self):
        man = json.loads(read(ROOT, p.MANIFEST))
        pool = set(p.ids_of(p.lines(os.path.join(ROOT, p.LABELS))))
        upool = set(p.ids_of(p.lines(os.path.join(ROOT, p.USMCA))))
        seen = []
        for e in man["promotions"]:
            seen += e["rulings"]
            self.assertTrue(set(e["rulings"]) <= pool and set(e["usmca"]) <= upool)
            for i in e["rulings"] + e["usmca"]:
                self.assertTrue(os.path.exists(os.path.join(ROOT, p.FACTS, i + ".txt")), i)
        self.assertEqual(len(seen), len(set(seen)))
        # The frozen eval labels are the start of the shipped pool, byte for byte.
        for frozen, shipped in (("eval/data/labels.jsonl", p.LABELS), ("eval/data/labels_usmca.jsonl", p.USMCA)):
            self.assertTrue(read(ROOT, shipped).startswith(read(ROOT, frozen)), shipped)


if __name__ == "__main__":
    unittest.main()
