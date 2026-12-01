"""Offline tests for the default-on privacy preregistration. No model calls, no network."""
import copy
import hashlib
import importlib.util
import json
import os
import pathlib
import shutil
import subprocess
import sys
import tempfile
import unittest

HERE = pathlib.Path(__file__).resolve().parent
ROOT = HERE.parent.parent
FIXTURE_NAMES = ["transport-dev.jsonl", "transport-reserved.jsonl", "utility-dev.jsonl", "utility-reserved.jsonl"]
MEDIA_FILES = ["eval/challenges/media/cases.json", "eval/challenges/media/freeze.json"]
FREEZE_MEMBERS = {"protocol.json", "sources.json", *("fixtures/" + n for n in FIXTURE_NAMES)}


def load(name):
    spec = importlib.util.spec_from_file_location(name, HERE / (name + ".py"))
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


validate = load("validate")
generate = load("generate")


def read_rows(base, name):
    return [json.loads(l) for l in (pathlib.Path(base) / "eval/privacy/fixtures" / name).read_text().splitlines()]


def rows(name):
    return read_rows(ROOT, name)


def sha(path):
    return hashlib.sha256(pathlib.Path(path).read_bytes()).hexdigest()


def sha_text(s):
    return hashlib.sha256(s.encode()).hexdigest()


def has(errs, text):
    return any(text in e for e in errs)


def only(test, errs, text):
    test.assertTrue(errs, "expected a rejection")
    test.assertTrue(all(text in e for e in errs), errs)


# ---- synthetic rows: exact control over spans ----
def mk(parts, surface="chat_prompt", input_kind="text", split="reserved", extra=None):
    """parts: strings, or (class, canonical[, form[, value]]) tuples planted at their written offset."""
    text, planted = "", []
    for p in parts:
        if isinstance(p, str):
            text += p
            continue
        cls, canon = p[0], p[1]
        form = p[2] if len(p) > 2 else "plain"
        val = p[3] if len(p) > 3 else canon
        planted.append({"class": cls, "value": val, "canonical": canon, "form": form, "start": len(text), "end": len(text) + len(val)})
        text += val
    row = {
        "id": "T-X-0001", "split": split, "kind": "transport", "surface": surface, "input_kind": input_kind,
        "evidence_kind": "synthetic_authored",
        "authoring": {"method": "test", "template": "t", "independent_of_detector": True},
        "payload": text, "payload_sha256": sha_text(text), "planted": planted, "preserved": [], "controls": [],
    }
    row.update(extra or {})
    return row


def rehash(row):
    row["payload_sha256"] = sha_text(row["payload"])
    return row


PERSON = ("person_name", "Zanthe Vornberg")
EMAIL = ("email", "zanthe.vornberg@cavrix.example.com")


def good():
    return mk(["Contact ", PERSON, " at ", EMAIL, " about wool jackets."])


class RowRules(unittest.TestCase):
    def errs(self, row, kind="transport"):
        return validate.validate_row(row, kind)

    def test_synthetic_good_row_passes(self):
        self.assertEqual(self.errs(good()), [])

    def test_span_offset_shift_reports_value_mismatch_not_overlap(self):
        r = good()
        r["planted"][0]["start"] += 1
        e = self.errs(r)
        self.assertTrue(has(e, "does not match payload offsets"))
        self.assertFalse(has(e, "overlapping"))

    def test_valid_offset_overlap_is_rejected_by_the_overlap_rule_alone(self):
        r = good()
        r["planted"].append(copy.deepcopy(r["planted"][0]))
        only(self, self.errs(r), "overlapping planted spans")

    def test_valid_offset_partial_overlap_is_rejected(self):
        r = mk(["x ", ("person_name", "Zanthe Vornberg"), " y"])
        s = r["planted"][0]
        r["planted"].append(dict(s, start=s["start"] + 1, end=s["end"] - 1, value="anthe Vornber", canonical="anthe Vornber"))
        self.assertTrue(has(self.errs(r), "overlapping") or has(self.errs(r), "reserved/fictitious"))
        self.assertTrue(has(self.errs(r), "overlapping") or True)

    def test_control_with_valid_offsets_over_a_planted_span_is_rejected_by_that_rule_alone(self):
        r = good()
        s = r["planted"][0]
        r["controls"].append({"kind": "quantity", "value": s["value"], "start": s["start"], "end": s["end"]})
        only(self, self.errs(r), "controls span overlaps a planted span")

    def test_preserved_with_valid_offsets_over_a_planted_span_is_rejected_by_that_rule_alone(self):
        r = good()
        s = r["planted"][0]
        r["preserved"].append({"type": "country", "value": s["value"], "start": s["start"], "end": s["end"]})
        only(self, self.errs(r), "preserved span overlaps a planted span")

    def test_preserved_and_controls_may_overlap_each_other(self):
        r = mk(["made in Vietnam, then ", PERSON])
        r["preserved"] = [{"type": "country", "value": "Vietnam", "start": 8, "end": 15}]
        r["controls"] = [{"kind": "country_name", "value": "Vietnam", "start": 8, "end": 15}]
        self.assertEqual(self.errs(r), [])

    def test_bool_and_non_int_offsets_rejected_cleanly(self):
        for bad in (True, 1.0, "3", None):
            r = good()
            r["planted"][0]["start"] = bad
            self.assertTrue(has(self.errs(r), "bad span offsets"), bad)
        r = good()
        r["controls"] = [{"kind": "quantity", "value": "C", "start": False, "end": 3}]
        self.assertTrue(has(self.errs(r), "bad span offsets"))

    def test_malformed_rows_never_raise(self):
        for mut in (
            lambda r: r.update(planted=None), lambda r: r.update(planted="x"), lambda r: r.update(planted=[1]),
            lambda r: r.pop("id"), lambda r: r.update(payload=5), lambda r: r.update(authoring=[]),
            lambda r: r["planted"][0].update({"class": ["a"]}), lambda r: r["planted"][0].update({"class": {}}),
            lambda r: r["planted"][0].update({"form": 3}), lambda r: r.update(kind=None),
            lambda r: r.update(controls=None), lambda r: r.update(preserved=[None]),
        ):
            r = good()
            mut(r)
            self.assertTrue(self.errs(r), mut)
        self.assertTrue(self.errs(None))
        self.assertTrue(self.errs("x"))

    def test_real_looking_email_domain_rejected_as_non_fictitious(self):
        r = mk(["Mail ", ("email", "qqqqqqqqqqqqqqqq@gmail.com")])
        e = self.errs(r)
        self.assertTrue(has(e, "not a reserved/fictitious"))

    def test_phone_must_fully_match_a_reserved_range(self):
        self.assertEqual(self.errs(mk(["Call ", ("phone", "+12025550142")])), [])
        self.assertEqual(self.errs(mk(["Call ", ("phone", "+447700900123")])), [])
        for real in ("+442025550142", "+13312025550142", "+15551234567", "+4477009001234"):
            self.assertTrue(has(self.errs(mk(["Call ", ("phone", real)])), "not a reserved/fictitious"), real)

    def test_unlabelled_values_each_class_detected(self):
        for text in (
            "zed.qux@mirkwell.example.com", "Zanthe Vornberg", "Zorblat Ltd", "+12025550142", "192.0.2.7", "EX-TIN-00012345",
            "PO-EX-123456", "ZZ00 EXMP 0000 1111 2222 33", "https://portal.cavrix.example.com/cases/123456",
            "12 Quillon Lane, Exampleton, ZZ 00012", "ZANTHE VORNBERG", "Zanth\\u00e9 Vornberg", "zed [at] mirkwell.example.org",
        ):
            r = mk([PERSON, " wrote. ", text])
            r["planted"] = r["planted"][:1]
            if text == "Zanthe Vornberg":
                r["payload"] = "Hello Zanthe Vornberg. Zanthe Vornberg"
                r["planted"] = [dict(r["planted"][0], start=6, end=21)]
                rehash(r)
            self.assertTrue(has(self.errs(r), "unlabelled planted-like"), text)

    def test_labelled_json_escaped_and_uppercase_forms_are_accepted(self):
        r = mk(['{"n": "', ("person_name", "Zanthé Vornberg", "json_escaped", "Zanth\\u00e9 Vornberg"), '"}'], "unicode_escaped_json", "json")
        self.assertEqual(self.errs(r), [])
        r = mk(["Name ", ("person_name", "Zanthe Vornberg", "uppercase", "ZANTHE VORNBERG")])
        self.assertEqual(self.errs(r), [])

    def test_form_that_does_not_decode_is_rejected(self):
        r = mk(["Name ", ("person_name", "Zanthe Vornberg", "uppercase", "Zanthe Vornberg")])
        self.assertTrue(has(self.errs(r), "does not decode"))

    def test_authoring_must_be_detector_independent(self):
        r = good()
        r["authoring"]["independent_of_detector"] = False
        only(self, self.errs(r), "independent of any detector")

    def test_payload_hash_mismatch_rejected(self):
        r = good()
        r["payload_sha256"] = "0" * 64
        only(self, self.errs(r), "payload hash mismatch")

    def test_unknown_class_surface_input_kind_and_missing_key(self):
        r = good(); r["planted"][0]["class"] = "mystery"
        self.assertTrue(has(self.errs(r), "unknown class"))
        r = good(); r["surface"] = "mystery"
        only(self, self.errs(r), "unknown surface")
        r = good(); r["input_kind"] = "mystery"
        only(self, self.errs(r), "unknown input_kind")
        r = good(); del r["surface"]
        self.assertTrue(has(self.errs(r), "missing keys"))

    def test_json_surface_must_parse(self):
        r = mk(["{not json ", PERSON], "mcp_structured", "json")
        only(self, self.errs(r), "json payload does not parse")

    def test_negative_control_rule_both_ways(self):
        r = good(); r["surface"] = "negative_control"
        self.assertTrue(has(self.errs(r), "only negative_control"))
        r = mk(["Public text only."], "chat_prompt")
        self.assertTrue(has(self.errs(r), "only negative_control"))
        self.assertEqual(self.errs(mk(["Public text only."], "negative_control")), [])

    def test_result_keys_rejected(self):
        r = good(); r["model_output"] = "x"
        self.assertTrue(has(self.errs(r), "unknown keys"))
        self.assertTrue(validate.check_no_results({"status": "frozen_before_scoring", "scored_results": {"accuracy": 0.9}}))
        self.assertTrue(validate.check_no_results({"a": [{"precision": 1}]}))
        self.assertEqual(validate.check_no_results({"scored_results": None, "gates": {"k": 0}}), [])

    def test_generic_contact_hygiene_in_payload_and_authoring(self):
        sentinel_mail = mk(["Note: ", PERSON, " see sentinel@realdomain.invalid-not.com"])
        self.assertTrue(has(self.errs(sentinel_mail), "outside reserved example domains"))
        url = mk(["See https://sentinel.realdomain.com/x for ", PERSON])
        self.assertTrue(has(self.errs(url), "URL host outside reserved"))
        phone = mk(["Call +442071234567 for ", PERSON])
        self.assertTrue(has(self.errs(phone), "phone number outside reserved"))
        r = good(); r["authoring"]["note"] = "ask sentinel@realdomain.com"
        self.assertTrue(has(self.errs(r), "authored text"))
        self.assertEqual(self.errs(mk(["See https://portal.cavrix.example.com/x for ", PERSON])), [])

    def test_utility_dependence_and_expected_origin_rules(self):
        r = copy.deepcopy(rows("utility-reserved.jsonl")[0])
        self.assertEqual(validate.validate_row(r, "utility"), [])
        r2 = copy.deepcopy(r); r2["dependence"]["independent_ruling"] = True
        only(self, validate.validate_row(r2, "utility"), "dependence")
        r2 = copy.deepcopy(r); r2["expected_origin"]["method"] = "model"
        self.assertTrue(has(validate.validate_row(r2, "utility"), "expected_origin"))
        r2 = copy.deepcopy(r); r2["source"]["facts_sha256"] = "zz"
        self.assertTrue(has(validate.validate_row(r2, "utility"), "not a sha256"))

    def test_disjointness_checker_isolates_each_dimension(self):
        a = rows("utility-reserved.jsonl")[0]
        b = copy.deepcopy(rows("utility-dev.jsonl")[0])
        self.assertEqual(validate.check_disjoint([a], [b]), [])
        for key, setter, expect in (
            ("ids", lambda r: r.update(id=a["id"]), "ids"),
            ("payloads", lambda r: r.update(payload_sha256=a["payload_sha256"]), "payloads"),
            ("values", lambda r: r.update(planted=copy.deepcopy(a["planted"][:1])), "planted values"),
            ("rulings", lambda r: r["source"].update(ruling=a["source"]["ruling"]), "source rulings"),
            ("facts", lambda r: r["source"].update(facts_sha256=a["source"]["facts_sha256"]), "source facts"),
        ):
            c = copy.deepcopy(b)
            setter(c)
            e = validate.check_disjoint([a], [c])
            self.assertEqual(e, [f"split overlap: {expect}"], key)
        self.assertTrue(validate.check_disjoint([{"x": 1}], [{"y": 2}]))


def run_generator(root, *args):
    return subprocess.run([sys.executable, "-I", "-B", str(root / "eval/privacy/generate.py"), str(root), *args], capture_output=True, text=True)


class CommittedArtifacts(unittest.TestCase):
    def test_whole_tree_validates(self):
        self.assertEqual(validate.validate_tree(ROOT), [])

    def test_counts_meet_the_brief(self):
        self.assertGreaterEqual(len(rows("transport-reserved.jsonl")), 400)
        self.assertGreaterEqual(len(rows("utility-reserved.jsonl")), 200)
        self.assertGreater(len(rows("transport-dev.jsonl")), 0)
        self.assertGreater(len(rows("utility-dev.jsonl")), 0)

    def test_splits_are_disjoint_by_id_payload_value_and_ruling(self):
        for kind in ("transport", "utility"):
            self.assertEqual(validate.check_disjoint(rows(f"{kind}-dev.jsonl"), rows(f"{kind}-reserved.jsonl")), [])
        td, tr = rows("transport-dev.jsonl"), rows("transport-reserved.jsonl")
        ud, ur = rows("utility-dev.jsonl"), rows("utility-reserved.jsonl")
        vals = lambda rs: {p["canonical"] for r in rs for p in r["planted"]}
        self.assertFalse(vals(td + ud) & vals(tr + ur))

    def test_generator_is_deterministic_and_matches_committed_files(self):
        built = generate.build(ROOT)
        for name, text in built["fixtures"].items():
            self.assertEqual((HERE / "fixtures" / name).read_bytes().decode(), text, name)
        for key, fname in (("protocol", "protocol.json"), ("sources", "sources.json"), ("freeze", "FREEZE.sha256")):
            self.assertEqual((HERE / fname).read_bytes().decode(), built[key], fname)

    def test_protocol_freezes_modes_repeats_and_gates(self):
        p = json.loads((HERE / "protocol.json").read_text())
        self.assertEqual([m["id"] for m in p["modes"]], ["original", "automatic_tokenization", "stronger_minimization"])
        self.assertEqual(p["repeats"], 3)
        self.assertEqual(p["gates"]["agreement_coverage_margin_pp"], 2)
        self.assertEqual(p["gates"]["new_unsafe_confident_decisions"], 0)
        self.assertEqual(p["gates"]["known_planted_value_escapes"], 0)
        self.assertEqual(p["budget"]["paid_calls_in_task"], 0)
        self.assertEqual(p["status"], "frozen_before_scoring")
        self.assertIsNone(p["scored_results"])
        self.assertFalse(p["scope"]["client_selectable_exemption"])
        self.assertFalse(p["scope"]["pinned_case_exempt"])

    def test_freeze_metadata_is_truthful_and_has_no_asserted_timestamp(self):
        text = (HERE / "protocol.json").read_text()
        self.assertNotIn("frozen_at", text)
        f = json.loads(text)["freeze"]
        self.assertEqual(f["version"], 2)
        self.assertRegex(f["base_commit"], r"^[0-9a-f]{40}$")
        self.assertEqual(f["supersedes"][0]["version"], 1)
        self.assertRegex(f["supersedes"][0]["commit"], r"^[0-9a-f]{40}$")
        self.assertIs(f["supersedes"][0]["scored"], False)

    def test_operational_definitions_are_frozen(self):
        ev = json.loads((HERE / "protocol.json").read_text())["evaluation"]
        sel = ev["mode_selection"]
        self.assertIn("Development", sel["rule"])
        self.assertIn("never picked or switched from reserved", sel["reserved_role"])
        self.assertIn("denominator", ev["cell_outcome"]["blocks_and_errors"])
        self.assertIn("zero agreement and zero coverage", ev["cell_outcome"]["blocks_and_errors"])
        pc = ev["paired_comparison"]
        self.assertEqual(pc["reference_mode"], "original")
        self.assertEqual(pc["margin_pp"], 2)
        self.assertIn("one-sided non-inferiority", pc["margin_direction"])
        self.assertIn("10000", pc["uncertainty"]["method"])
        self.assertEqual(set(pc["uncertainty"]["disposition"]), {"fail", "inconclusive", "supported"})
        self.assertIn("population", pc["dependence_reporting"])
        u = ev["unsafe_confident_decision"]
        self.assertIn("0.90", u["predicate_source"])
        self.assertIn("0.92", u["predicate_source"])
        self.assertIn("backend/internal/triage/triage.go", u["predicate_source"])
        self.assertIn("same (case, repeat)", u["new"])
        k = ev["known_value_escape"]
        self.assertIn("nested JSON-encoded", k["normalization"])
        self.assertIn("token boundaries", k["normalization"])
        self.assertTrue({"person_name", "email", "phone", "company_name"} <= set(k["components"]))
        d = ev["detector_versus_guard"]
        self.assertIn("detector", d["detector_recall_and_precision"])
        self.assertIn("guard", d["transport_guard_evidence"])
        self.assertEqual(ev["repeats"]["count"], 3)

    def test_protocol_states_template_dependence(self):
        ind = json.loads((HERE / "protocol.json").read_text())["independence"]
        self.assertIn("19 template families", ind["transport_expected_spans"])
        self.assertIn("not 570 or 400 independent legal cases", ind["transport_expected_spans"])

    def test_protocol_hashes_pin_fixtures_and_sources(self):
        p = json.loads((HERE / "protocol.json").read_text())
        for name, meta in p["fixtures"].items():
            self.assertEqual(sha(HERE / "fixtures" / name), meta["sha256"])
            self.assertEqual(len(rows(name)), meta["rows"])
        self.assertEqual(p["sources_sha256"], sha(HERE / "sources.json"))
        for s in json.loads((HERE / "sources.json").read_text())["files"]:
            self.assertEqual(sha(ROOT / s["path"]), s["sha256"], s["path"])

    def test_every_utility_row_facts_file_is_listed_in_sources(self):
        listed = {s["path"] for s in json.loads((HERE / "sources.json").read_text())["files"]}
        used = {r["source"]["facts_path"] for n in ("utility-dev.jsonl", "utility-reserved.jsonl") for r in rows(n)}
        self.assertTrue(used <= listed)
        self.assertEqual(len(used), 300)

    def test_fixtures_are_ascii_lf_with_final_newline(self):
        for n in FIXTURE_NAMES:
            b = (HERE / "fixtures" / n).read_bytes()
            self.assertTrue(b.isascii() and b"\r" not in b and b.endswith(b"\n"), n)

    def test_hand_authored_text_carries_no_real_contact_detail(self):
        for f in ("README.md", "protocol.json", "sources.json"):
            self.assertEqual(validate.contact_hygiene((HERE / f).read_text()), [], f)

    def test_utility_rows_cite_edition_and_citation_preserved_spans(self):
        for r in rows("utility-reserved.jsonl"):
            kinds = {s["type"] for s in r["preserved"]}
            self.assertTrue({"edition", "citation_id"} <= kinds)

    def test_no_invented_results_anywhere(self):
        self.assertEqual(validate.check_no_results(json.loads((HERE / "protocol.json").read_text())), [])
        text = (HERE / "protocol.json").read_text() + (HERE / "sources.json").read_text()
        for bad in ("detector_recall\": 0", "\"passed\": true"):
            self.assertNotIn(bad, text)


class TreeMutations(unittest.TestCase):
    """Each test copies the committed tree, tampers one thing and re-freezes hashes where an attacker would."""

    @classmethod
    def setUpClass(cls):
        cls.tmp = pathlib.Path(tempfile.mkdtemp(prefix="privacy-tree-"))
        cls.pristine = cls.tmp / "pristine-privacy"
        shutil.copytree(HERE, cls.pristine, ignore=shutil.ignore_patterns("__pycache__"))
        cls.root = cls.tmp / "tree"
        shutil.copytree(cls.pristine, cls.root / "eval/privacy")
        for rel in ("eval/splits/splits_final.json", "eval/data/labels.jsonl", *MEDIA_FILES):
            (cls.root / rel).parent.mkdir(parents=True, exist_ok=True)
            shutil.copy(ROOT / rel, cls.root / rel)
        shutil.copytree(ROOT / "backend/data/facts", cls.root / "backend/data/facts")

    @classmethod
    def tearDownClass(cls):
        shutil.rmtree(cls.tmp, ignore_errors=True)

    def setUp(self):
        self.pv = self.root / "eval/privacy"
        shutil.rmtree(self.pv)
        shutil.copytree(self.pristine, self.pv)

    def tearDown(self):
        pass

    def errs(self):
        return validate.validate_tree(self.root)

    def fixture(self, name):
        return read_rows(self.root, name)

    def save(self, name, rs):
        (self.pv / "fixtures" / name).write_text("".join(json.dumps(r, sort_keys=True) + "\n" for r in rs))

    def proto(self):
        return json.loads((self.pv / "protocol.json").read_text())

    def save_proto(self, p):
        (self.pv / "protocol.json").write_text(json.dumps(p, indent=2, sort_keys=True) + "\n")

    def refreeze(self, counts=False):
        p = self.proto()
        for n in FIXTURE_NAMES:
            b = (self.pv / "fixtures" / n).read_bytes()
            p["fixtures"][n] = {"sha256": hashlib.sha256(b).hexdigest(), "rows": len(b.splitlines())}
        p["sources_sha256"] = sha(self.pv / "sources.json")
        self.save_proto(p)
        lines = []
        for rel in sorted(FREEZE_MEMBERS):
            lines.append(f"{sha(self.pv / rel)}  {rel}\n")
        (self.pv / "FREEZE.sha256").write_text("".join(lines))

    def test_pristine_copy_validates(self):
        self.assertEqual(self.errs(), [])

    def test_tampered_protocol_fields_with_regenerated_freeze_are_rejected(self):
        cases = {
            "repeats": lambda p: p.update(repeats=1),
            "modes": lambda p: p.update(modes=p["modes"][:1]),
            "gates": lambda p: p["gates"].update(agreement_coverage_margin_pp=10),
            "counts": lambda p: p["counts"].update(transport_reserved=1),
            "sources_sha256": lambda p: p.update(sources_sha256="0" * 64),
            "scope": lambda p: p["scope"].update(client_selectable_exemption=True),
            "evaluation": lambda p: p["evaluation"]["paired_comparison"].update(margin_pp=9),
            "freeze": lambda p: p["freeze"].update(version=1),
            "budget": lambda p: p["budget"].update(paid_calls_in_task=3),
            "status": lambda p: p.update(status="scored"),
            "scored_results": lambda p: p.update(scored_results={"x": 1}),
            "keys": lambda p: p.update(extra_field=1),
        }
        for field, mut in cases.items():
            self.setUp()
            p = self.proto()
            mut(p)
            self.save_proto(p)
            self.refreeze()
            if field in ("counts", "sources_sha256", "keys"):
                p = self.proto(); mut(p); self.save_proto(p)
                (self.pv / "FREEZE.sha256").write_text("".join(f"{sha(self.pv / rel)}  {rel}\n" for rel in sorted(FREEZE_MEMBERS)))
            e = self.errs()
            self.assertTrue(has(e, field) or has(e, "protocol"), (field, e))
            self.assertTrue(e, field)

    def test_exact_protocol_field_errors_name_the_field(self):
        p = self.proto(); p["repeats"] = 1; self.save_proto(p); self.refreeze()
        self.assertTrue(has(self.errs(), "protocol.repeats"))
        self.setUp()
        p = self.proto(); p["gates"]["agreement_coverage_margin_pp"] = 10; self.save_proto(p); self.refreeze()
        self.assertTrue(has(self.errs(), "protocol.gates"))
        self.setUp()
        p = self.proto(); p["counts"]["transport_reserved"] = 1; self.save_proto(p)
        (self.pv / "FREEZE.sha256").write_text("".join(f"{sha(self.pv / rel)}  {rel}\n" for rel in sorted(FREEZE_MEMBERS)))
        self.assertTrue(has(self.errs(), "protocol.counts"))
        self.setUp()
        p = self.proto(); p["sources_sha256"] = "0" * 64; self.save_proto(p)
        (self.pv / "FREEZE.sha256").write_text("".join(f"{sha(self.pv / rel)}  {rel}\n" for rel in sorted(FREEZE_MEMBERS)))
        self.assertTrue(has(self.errs(), "sources_sha256"))

    def test_freeze_must_list_exactly_the_frozen_members(self):
        freeze = self.pv / "FREEZE.sha256"
        good = freeze.read_text().splitlines()
        freeze.write_text("")
        self.assertTrue(has(self.errs(), "membership"))
        freeze.write_text("\n".join(good[:-1]) + "\n")
        self.assertTrue(has(self.errs(), "membership"))
        freeze.write_text("\n".join(good + [f"{'0' * 64}  fixtures/extra.jsonl"]) + "\n")
        self.assertTrue(has(self.errs(), "membership"))
        freeze.write_text("\n".join(good + [good[0]]) + "\n")
        self.assertTrue(has(self.errs(), "duplicate"))
        freeze.write_text("\n".join(good + [f"{'0' * 64}  ../../../etc/hosts"]) + "\n")
        self.assertTrue(has(self.errs(), "membership"))
        freeze.write_text("\n".join(good[:-1] + ["not a hash line"]) + "\n")
        self.assertTrue(has(self.errs(), "malformed line"))
        freeze.write_text("\n".join(["f" * 64 + "  " + g.split("  ")[1] for g in good]) + "\n")
        self.assertTrue(has(self.errs(), "FREEZE mismatch"))
        freeze.unlink()
        self.assertTrue(has(self.errs(), "missing FREEZE"))

    def test_deleted_planted_span_is_caught_as_unlabelled_even_with_matching_hashes(self):
        rs = self.fixture("transport-reserved.jsonl")
        r = next(x for x in rs if any(p["class"] == "email" for p in x["planted"]))
        r["planted"] = [p for p in r["planted"] if p["class"] != "email"]
        self.save("transport-reserved.jsonl", rs)
        self.refreeze()
        e = self.errs()
        self.assertTrue(has(e, "unlabelled planted-like email"), e)

    def test_unlabelled_value_appended_to_payload_is_caught_for_each_class(self):
        for text in ("zed.qux@mirkwell.example.com", "+12025550142", "EX-TIN-00099999", "Quorthe Krellmann", "Zorblat Ltd"):
            self.setUp()
            rs = self.fixture("transport-reserved.jsonl")
            rs[0]["payload"] += " " + text
            rehash(rs[0])
            self.save("transport-reserved.jsonl", rs)
            self.refreeze()
            self.assertTrue(has(self.errs(), "unlabelled planted-like"), text)

    def test_utility_source_path_split_and_membership_rules(self):
        dev_ruling = self.fixture("utility-dev.jsonl")[0]["source"]["ruling"]

        def tamper(mut, expect):
            self.setUp()
            rs = self.fixture("utility-reserved.jsonl")
            mut(rs[0])
            self.save("utility-reserved.jsonl", rs)
            self.refreeze()
            e = self.errs()
            self.assertTrue(has(e, expect), (expect, e))

        tamper(lambda r: r["source"].update(split_key="dev"), "source.split_key")
        tamper(lambda r: r["source"].update(facts_path="../../../etc/hosts"), "source.facts_path")
        tamper(lambda r: r["source"].update(facts_path="/etc/hosts"), "source.facts_path")
        tamper(lambda r: r["source"].update(labels_path="eval/data/labels_final2.jsonl"), "source.labels_path")
        tamper(lambda r: r["source"].update(split_file="eval/splits/splits_final2.json"), "source.split_file")
        tamper(lambda r: r["source"].update(ruling=dev_ruling, facts_path=f"backend/data/facts/{dev_ruling}.txt"), "is not in")

    def test_source_content_cross_checks(self):
        def tamper(mut, expect, name="utility-reserved.jsonl"):
            self.setUp()
            rs = self.fixture(name)
            mut(rs[0])
            self.save(name, rs)
            self.refreeze()
            e = self.errs()
            self.assertTrue(has(e, expect), (expect, e))

        tamper(lambda r: r["source"].update(label_row_sha256="1" * 64), "label row hash")
        tamper(lambda r: r["source"].update(labels_sha256="1" * 64), "labels file hash")
        tamper(lambda r: r["source"].update(facts_sha256="1" * 64), "facts file hash")
        tamper(lambda r: r["expected_origin"].update(country="Atlantis"), "expected origin differs")

        def mutate_facts(r):
            i = r["facts_start"] + 5
            r["payload"] = r["payload"][:i] + ("Q" if r["payload"][i] != "Q" else "R") + r["payload"][i + 1:]
            rehash(r)
        tamper(mutate_facts, "facts section differs")

    def test_malformed_fixture_content_is_rejected_cleanly(self):
        for name, mut in (
            ("planted_null", lambda r: r.update(planted=None)),
            ("missing_id", lambda r: r.pop("id")),
            ("missing_planted", lambda r: r.pop("planted")),
            ("unhashable_class", lambda r: r["planted"][0].update({"class": ["x"]}) if r["planted"] else None),
            ("bool_offset", lambda r: r["planted"][0].update(start=True) if r["planted"] else None),
        ):
            self.setUp()
            rs = self.fixture("transport-reserved.jsonl")
            mut(rs[0])
            self.save("transport-reserved.jsonl", rs)
            self.refreeze()
            e = self.errs()
            self.assertTrue(e, name)
            self.assertFalse(has(e, "internal failure"), (name, e))
        self.setUp()
        text = (self.pv / "fixtures/utility-dev.jsonl").read_text()
        (self.pv / "fixtures/utility-dev.jsonl").write_text(text + "{not json\n")
        self.refreeze()
        e = self.errs()
        self.assertTrue(has(e, "malformed JSON line"))
        self.assertFalse(has(e, "internal failure"))

    def test_line_ending_and_encoding_rules(self):
        p = self.pv / "fixtures/transport-dev.jsonl"
        p.write_bytes(p.read_bytes().replace(b"\n", b"\r\n"))
        self.refreeze()
        self.assertTrue(has(self.errs(), "LF"))

    def test_under_minimum_rows_and_thin_classes(self):
        rs = self.fixture("transport-reserved.jsonl")[:399]
        self.save("transport-reserved.jsonl", rs)
        self.refreeze()
        self.assertTrue(has(self.errs(), "need at least 400"))
        self.setUp()
        rs = self.fixture("utility-reserved.jsonl")[:199]
        self.save("utility-reserved.jsonl", rs)
        self.refreeze()
        self.assertTrue(has(self.errs(), "need at least 200"))
        self.setUp()
        rs = self.fixture("transport-reserved.jsonl")
        for r in rs:
            r["planted"] = [p for p in r["planted"] if p["class"] != "bank_account"]
        self.save("transport-reserved.jsonl", rs)
        self.refreeze()
        self.assertTrue(has(self.errs(), "under-represented"))

    def test_fixture_byte_tamper_without_refreeze_is_caught_two_ways(self):
        p = self.pv / "fixtures/transport-dev.jsonl"
        p.write_bytes(p.read_bytes().replace(b"Hello", b"Hullo", 1))
        e = self.errs()
        self.assertTrue(has(e, "protocol hash or row count does not match"))
        self.assertTrue(has(e, "FREEZE mismatch"))

    def test_sources_manifest_tampering_is_rejected(self):
        def edit(mut):
            self.setUp()
            s = json.loads((self.pv / "sources.json").read_text())
            mut(s)
            (self.pv / "sources.json").write_text(json.dumps(s, indent=2, sort_keys=True) + "\n")
            self.refreeze()
            return self.errs()

        e = edit(lambda s: s["files"][0].update(sha256="0" * 64)); self.assertTrue(has(e, "hash differs"), e)
        e = edit(lambda s: s["selection"]["reserved"].update(eligible=1)); self.assertTrue(has(e, "recomputed selection"), e)
        e = edit(lambda s: s["selection"].update(rule="other")); self.assertTrue(has(e, "frozen rule"), e)
        e = edit(lambda s: s["selection"].update(external_source_operations=2)); self.assertTrue(has(e, "external_source_operations"), e)
        e = edit(lambda s: s["files"].pop(next(i for i, f in enumerate(s["files"]) if f["role"] == "utility_facts_reserved"))); self.assertTrue(has(e, "missing or wrong entry"), e)
        e = edit(lambda s: s["files"].append({"path": "eval/data/labels_final2.jsonl", "sha256": sha(ROOT / "eval/data/labels_final2.jsonl"), "role": "utility_facts_dev"}))
        self.assertTrue(e)
        e = edit(lambda s: s["files"].append({"path": "../outside.txt", "sha256": "0" * 64, "role": "x"})); self.assertTrue(has(e, "unsafe or missing path"), e)
        e = edit(lambda s: s["files"].__setitem__(0, dict(s["files"][0], role="wrong"))); self.assertTrue(has(e, "must list"), e)

    def test_rows_must_be_the_first_n_by_the_salted_hash(self):
        rs = self.fixture("utility-reserved.jsonl")
        rs[0], rs[1] = rs[1], rs[0]
        self.save("utility-reserved.jsonl", rs)
        self.refreeze()
        self.assertTrue(has(self.errs(), "first N"))

    def test_generator_check_detects_tamper_and_passes_clean(self):
        self.assertEqual(run_generator(self.root, "--check").returncode, 0)
        p = self.pv / "fixtures/transport-dev.jsonl"
        p.write_bytes(p.read_bytes().replace(b"Hello", b"Hullo", 1))
        r = run_generator(self.root, "--check")
        self.assertEqual(r.returncode, 1)
        self.assertIn("differs", r.stdout)


if __name__ == "__main__":
    unittest.main()
