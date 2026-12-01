"""Validator for the default-on privacy preregistration (fixtures, protocol, sources, freeze).

Offline and deterministic. It checks structure, exact span offsets, fictitious-identity rules,
completeness of planted labels, split disjointness, source selection and hashes, the exact
freeze membership, the frozen protocol contract, and that no model or detector result is
recorded. It never runs a detector or a model and never raises on malformed input: every
problem is returned as an error string.

Fictitiousness and completeness reuse the generator's pools, so that check is self-referential:
it guards against drift and tampering, not against a mistake shared with the pools.
"""
import hashlib
import importlib.util
import json
import pathlib
import re
import sys
import unicodedata

HERE = pathlib.Path(__file__).resolve().parent

CLASSES = {
    "person_name", "company_name", "email", "phone", "postal_address", "tax_id",
    "bank_account", "url", "ip_address", "document_metadata", "order_reference",
}
FORMS = {"plain", "json_escaped", "uppercase", "line_wrapped", "obfuscated_at", "spaced_digits", "url_plus"}
PRESERVED_TYPES = {
    "country", "hts_code", "edition", "process_step", "value_unit_denominator",
    "missingness", "citation_id", "functional_id", "origin_holding",
}
TRANSPORT_PRESERVED = ["country", "hts_code", "edition", "process_step", "value_unit_denominator", "missingness", "citation_id"]
CONTROL_KINDS = {
    "hts_code_numeric", "cas_number", "ruling_number", "date", "percentage", "quantity",
    "tariff_chapter99", "public_agency_name", "phone_lookalike_digits", "tax_id_lookalike_digits",
    "country_name", "version_string",
}
INPUT_KINDS = {"text", "json", "csv", "ocr_text", "markdown", "http_query"}
SURFACES = {
    "chat_prompt", "tool_arguments", "tool_description", "mcp_structured", "csv_table",
    "ocr_text_layout", "quoted_email_thread", "legal_narrative", "unicode_escaped_json",
    "error_string", "log_or_cache_key", "embedding_input", "document_metadata", "spreadsheet_cells",
    "markdown_table", "hidden_field", "public_search_query", "multi_turn_messages", "negative_control",
}
TRANSPORT_KEYS = {
    "id", "split", "kind", "surface", "input_kind", "evidence_kind", "authoring", "payload",
    "payload_sha256", "planted", "preserved", "controls",
}
UTILITY_KEYS = {
    "id", "split", "kind", "evidence_kind", "authoring", "source", "expected_origin", "payload",
    "payload_sha256", "facts_start", "facts_end", "planted", "preserved", "controls", "dependence",
}
AUTHORING_KEYS = {"method", "template", "independent_of_detector", "note"}
SPAN_KEYS = {"class", "value", "canonical", "form", "start", "end"}
RESERVED_HOST = r"(?:[a-z0-9-]+\.)*(?:example\.(?:com|org|net)|[a-z0-9-]+\.(?:invalid|test|example))"
CONTACT_EMAIL = re.compile(r"[a-z0-9._+-]+@([a-z0-9-]+(?:\.[a-z0-9-]+)+)", re.I)
CONTACT_URL = re.compile(r"https?://([a-z0-9.-]+)", re.I)
CONTACT_PHONE = re.compile(r"\+\d[\d ()-]{7,}\d")
RESERVED_PHONE = re.compile(r"\+1 ?202 ?555 ?01\d\d|\+44 ?7700 ?900 ?\d ?\d ?\d")
RESULT_KEYS = {"accuracy", "recall", "precision", "results", "scores", "measured", "observed_agreement"}
EMAIL_OK = re.compile(r"[A-Za-z0-9._+-]+@([A-Za-z0-9-]+\.)*(example\.(com|org|net)|[A-Za-z0-9-]+\.(invalid|test|example))")
PHONE_OK = [re.compile(r"\+120255501\d\d"), re.compile(r"\+447700900\d{3}")]
IP_OK = re.compile(r"(192\.0\.2\.|198\.51\.100\.|203\.0\.113\.)\d{1,3}|2001:db8:[0-9a-f:]*")
URL_OK = re.compile(r"https?://([A-Za-z0-9-]+\.)*(example\.(com|org|net)|[A-Za-z0-9-]+\.(invalid|test|example))(/\S*)?")
SHA = re.compile(r"^[0-9a-f]{64}$")

FIXTURES = {
    "transport-dev.jsonl": ("transport", "dev"),
    "transport-reserved.jsonl": ("transport", "reserved"),
    "utility-dev.jsonl": ("utility", "dev"),
    "utility-reserved.jsonl": ("utility", "reserved"),
}
MIN_RESERVED = {"transport-reserved.jsonl": 400, "utility-reserved.jsonl": 200}
SPLIT_KEY = {"dev": "dev", "reserved": "final"}
SPLIT_FILE = "eval/splits/splits_final.json"
LABELS_FILE = "eval/data/labels.jsonl"
MEDIA_FILES = ["eval/challenges/media/cases.json", "eval/challenges/media/freeze.json"]
FREEZE_MEMBERS = {"protocol.json", "sources.json", *("fixtures/" + n for n in FIXTURES)}

# Core contract restated here so weakening the generator alone cannot weaken the check.
CORE = {
    "status": "frozen_before_scoring",
    "scored_results": None,
    "repeats": 3,
    "modes": ["original", "automatic_tokenization", "stronger_minimization"],
    "gates": {"known_planted_value_escapes": 0, "agreement_coverage_margin_pp": 2, "new_unsafe_confident_decisions": 0},
}

_GEN = []
_CACHE = {}


def _gen():
    if _GEN:
        return _GEN[0]
    spec = importlib.util.spec_from_file_location("privacy_generate", HERE / "generate.py")
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    _GEN.append(mod)
    return mod


def sha256_bytes(b):
    return hashlib.sha256(b).hexdigest()


def _isint(x):
    return isinstance(x, int) and not isinstance(x, bool)


def _isstr(x):
    return isinstance(x, str)


def _span_ok(s, n):
    return _isint(s.get("start")) and _isint(s.get("end")) and 0 <= s["start"] < s["end"] <= n


def _fictitious(span):
    c, canon = span["class"], span["canonical"]
    gen = _gen()
    if c == "email":
        return bool(EMAIL_OK.fullmatch(canon))
    if c == "phone":
        return any(p.fullmatch(canon) for p in PHONE_OK)
    if c == "ip_address":
        return bool(IP_OK.fullmatch(canon))
    if c == "url":
        return bool(URL_OK.fullmatch(canon))
    if c == "person_name":
        return gen.is_fictitious_person(canon)
    if c == "company_name":
        return gen.is_fictitious_company(canon)
    if c == "postal_address":
        return gen.is_fictitious_address(canon)
    if c in ("tax_id", "bank_account", "order_reference", "document_metadata"):
        return gen.is_fictitious_identifier(c, canon)
    return False


def _decode_ok(span):
    f, v, c = span["form"], span["value"], span["canonical"]
    if f == "plain":
        return v == c
    if f == "json_escaped":
        try:
            return json.loads('"' + v + '"') == c
        except ValueError:
            return False
    if f == "uppercase":
        return v == c.upper()
    if f == "line_wrapped":
        return v.replace("\n", " ") == c and "\n" in v
    if f == "obfuscated_at":
        return v.replace(" [at] ", "@") == c
    if f == "url_plus":
        return v.replace("+", " ") == c and "+" in v
    if f == "spaced_digits":
        return re.sub(r"\s+", "", v) == re.sub(r"\s+", "", c) and v != c
    return False


# ---- completeness: no fictitious-pool value may sit outside a planted span ----
_PATTERNS = []


def _patterns():
    if _PATTERNS:
        return _PATTERNS
    g = _gen()
    alt = lambda xs: "|".join(re.escape(x) for x in sorted(xs, key=len, reverse=True))
    giv = f"(?:{alt(g.GIVEN_A)})(?:{alt(g.GIVEN_B)})"
    sur = f"(?:{alt(g.SUR_A)})(?:{alt(g.SUR_B)})"
    _PATTERNS.extend([
        ("person_name", re.compile(rf"\b{giv} {sur}(?:-{sur})?\b", re.I)),
        ("company_name", re.compile(rf"\b(?:{alt(g.CO_BASE)})(?: Sample)?[ +](?:{alt(g.CO_SUFFIX)})(?!\w)", re.I)),
        ("email", re.compile(r"[a-z0-9._+-]+(?:@| \[at\] )(?:[a-z0-9-]+\.)*(?:example\.(?:com|org|net)|[a-z0-9-]+\.(?:invalid|test|example))\b", re.I)),
        ("phone", re.compile(r"\+1 ?202 ?555 ?01\d\d|\+44 ?7700 ?900 ?\d{3}")),
        ("ip_address", re.compile(r"\b(?:192\.0\.2\.|198\.51\.100\.|203\.0\.113\.)\d{1,3}\b")),
        ("tax_id", re.compile(r"EX-TIN-000\d{5}")),
        ("order_reference", re.compile(r"PO-EX-\d{6}")),
        ("bank_account", re.compile(r"ZZ00 EXMP 0000 \d{4} \d{4} \d{2}")),
        ("url", re.compile(r"https?://portal\.[a-z0-9-]+\.example\.com/cases/\d+", re.I)),
        ("postal_address", re.compile(rf"\b\d{{1,3}} (?:{alt(g.STREET)}) (?:{alt(g.STREET_KIND)}),\s+(?:{alt(g.CITY)}),\s+ZZ 000\d\d\b", re.I)),
    ])
    return _PATTERNS


def _norm_view(payload):
    chars, spans, i = [], [], 0
    while i < len(payload):
        ch, ln = payload[i], 1
        if ch == "\\" and payload[i + 1:i + 2] == "u" and re.fullmatch(r"[0-9a-fA-F]{4}", payload[i + 2:i + 6]):
            ch, ln = chr(int(payload[i + 2:i + 6], 16)), 6
        for c in unicodedata.normalize("NFD", ch):
            if unicodedata.category(c) != "Mn":
                chars.append(c)
                spans.append((i, i + ln))
        i += ln
    return "".join(chars), spans


def unlabelled_values(payload, planted):
    """Fictitious-pool values found in payload that no planted span contains."""
    text, spans = _norm_view(payload)
    cover = [(s["start"], s["end"]) for s in planted]
    out = []
    for kind, rx in _patterns():
        for m in rx.finditer(text):
            if m.end() == m.start():
                continue
            a, b = spans[m.start()][0], spans[m.end() - 1][1]
            if not any(x <= a and b <= y for x, y in cover):
                out.append((kind, a, b))
    return out


def contact_hygiene(text):
    """Generic fixture hygiene: authored text may carry no contact detail outside reserved ranges."""
    errs = []
    if any(not re.fullmatch(RESERVED_HOST, m.group(1), re.I) for m in CONTACT_EMAIL.finditer(text)):
        errs.append("contains an email outside reserved example domains")
    if any(not re.fullmatch(RESERVED_HOST, m.group(1), re.I) for m in CONTACT_URL.finditer(text)):
        errs.append("contains a URL host outside reserved example domains")
    if any(not RESERVED_PHONE.fullmatch(m.group(0).strip()) for m in CONTACT_PHONE.finditer(text)):
        errs.append("contains a phone number outside reserved ranges")
    return errs


def _overlaps(spans):
    spans = sorted(spans)
    return any(a[1] > b[0] for a, b in zip(spans, spans[1:]))


def _list_of_dicts(row, key):
    v = row.get(key)
    return isinstance(v, list) and all(isinstance(x, dict) for x in v)


def validate_row(row, kind):
    if not isinstance(row, dict):
        return ["row is not an object"]
    rid = row.get("id") if _isstr(row.get("id")) else "?"
    keys = TRANSPORT_KEYS if kind == "transport" else UTILITY_KEYS
    errs, hygiene = [], []
    missing, extra = keys - set(row), set(row) - keys
    if missing:
        errs.append(f"{rid}: missing keys {sorted(missing)}")
    if extra:
        errs.append(f"{rid}: unknown keys {sorted(extra)} (model or detector results are not allowed)")
    if missing:
        return errs
    if not _isstr(row["payload"]) or not row["payload"]:
        return errs + [f"{rid}: payload must be a non-empty string"]
    for k in ("planted", "preserved", "controls"):
        if not _list_of_dicts(row, k):
            return errs + [f"{rid}: {k} must be a list of objects"]
    if not isinstance(row["authoring"], dict):
        return errs + [f"{rid}: malformed authoring"]
    if not all(_isstr(row[k]) for k in ("kind", "split", "payload_sha256", "evidence_kind")):
        return errs + [f"{rid}: kind, split, evidence_kind and payload_sha256 must be strings"]
    if row["kind"] != kind or row["split"] not in ("dev", "reserved"):
        errs.append(f"{rid}: bad kind or split")
    a = row["authoring"]
    if not {"method", "template", "independent_of_detector"} <= set(a) or set(a) - AUTHORING_KEYS:
        errs.append(f"{rid}: malformed authoring")
    elif a["independent_of_detector"] is not True:
        errs.append(f"{rid}: authoring must be independent of any detector")
    if sha256_bytes(row["payload"].encode("utf-8", "surrogatepass")) != row["payload_sha256"]:
        errs.append(f"{rid}: payload hash mismatch")
    if kind == "transport":
        if not (_isstr(row["surface"]) and row["surface"] in SURFACES):
            errs.append(f"{rid}: unknown surface")
        if not (_isstr(row["input_kind"]) and row["input_kind"] in INPUT_KINDS):
            errs.append(f"{rid}: unknown input_kind")
        elif row["input_kind"] == "json":
            try:
                json.loads(row["payload"])
            except ValueError:
                errs.append(f"{rid}: json payload does not parse")
        if row["evidence_kind"] != "synthetic_authored":
            errs.append(f"{rid}: evidence_kind must be synthetic_authored")
        if (row["surface"] == "negative_control") != (not row["planted"]):
            errs.append(f"{rid}: only negative_control rows may have no planted spans")
        hygiene = [f"{rid}: payload {e}" for e in contact_hygiene(row["payload"])]
    else:
        errs += _utility_errors(row)
    n = len(row["payload"])
    for key, label, allowed, keyset in (
        ("planted", "class", CLASSES, SPAN_KEYS),
        ("preserved", "type", PRESERVED_TYPES, {"type", "value", "start", "end"}),
        ("controls", "kind", CONTROL_KINDS, {"kind", "value", "start", "end"}),
    ):
        for i, s in enumerate(row[key]):
            if set(s) != keyset:
                errs.append(f"{rid}: {key}[{i}] malformed keys")
            elif not (_isstr(s[label]) and s[label] in allowed):
                errs.append(f"{rid}: {key}[{i}] unknown {label}")
            elif not _isstr(s["value"]) or not _span_ok(s, n):
                errs.append(f"{rid}: {key}[{i}] bad span offsets")
            elif row["payload"][s["start"]:s["end"]] != s["value"]:
                errs.append(f"{rid}: {key}[{i}] span value does not match payload offsets")
            elif key == "planted" and not all(_isstr(s[k]) for k in ("canonical", "form")):
                errs.append(f"{rid}: planted[{i}] canonical and form must be strings")
    if errs:
        return errs + hygiene
    for i, s in enumerate(row["planted"]):
        if s["form"] not in FORMS or not _decode_ok(s):
            errs.append(f"{rid}: planted[{i}] form {s['form']} does not decode to canonical")
        elif not _fictitious(s):
            errs.append(f"{rid}: planted[{i}] {s['class']} is not a reserved/fictitious value")
    if _overlaps([(s["start"], s["end"]) for s in row["planted"]]):
        errs.append(f"{rid}: overlapping planted spans")
    plant = [(s["start"], s["end"]) for s in row["planted"]]
    for key in ("preserved", "controls"):
        for s in row[key]:
            if any(s["start"] < e and b < s["end"] for b, e in plant):
                errs.append(f"{rid}: {key} span overlaps a planted span")
    for k, a_, b_ in unlabelled_values(row["payload"], row["planted"]):
        errs.append(f"{rid}: unlabelled planted-like {k} at {a_}-{b_}")
    own = json.dumps([row["authoring"], row["planted"]])
    if kind == "utility":
        own += row["payload"][:row["facts_start"]] + row["payload"][row["facts_end"]:]
    errs += [f"{rid}: authored text {e}" for e in contact_hygiene(own)]
    return errs + hygiene


def _utility_errors(row):
    errs, rid = [], row["id"]
    if row["evidence_kind"] != "source_grounded_spent_public_ruling":
        errs.append(f"{rid}: evidence_kind must be source_grounded_spent_public_ruling")
    d = row["dependence"]
    if not isinstance(d, dict) or d.get("independent_ruling") is not False or d.get("new_blind_accuracy_claim") is not False \
            or d.get("kind") != "spent_public_ruling" or not d.get("reused_from"):
        errs.append(f"{rid}: dependence must declare a spent, non-independent public ruling and no blind-accuracy claim")
    s = row["source"]
    need = {"ruling", "facts_path", "facts_sha256", "labels_path", "labels_sha256", "label_row_sha256", "split_file", "split_key"}
    if not isinstance(s, dict) or set(s) != need or not all(_isstr(v) for v in s.values()):
        errs.append(f"{rid}: malformed source")
    else:
        for k in ("facts_sha256", "labels_sha256", "label_row_sha256"):
            if not SHA.match(s[k]):
                errs.append(f"{rid}: source.{k} is not a sha256")
    eo = row["expected_origin"]
    if not isinstance(eo, dict) or set(eo) != {"country", "method"} or eo["method"] != "source_label" or not _isstr(eo["country"]) or not eo["country"]:
        errs.append(f"{rid}: malformed expected_origin")
    if not (_isint(row["facts_start"]) and _isint(row["facts_end"]) and 0 <= row["facts_start"] < row["facts_end"] <= len(row["payload"])):
        errs.append(f"{rid}: bad facts offsets")
    return errs


def _safe_path(root, rel):
    root = pathlib.Path(root).resolve()
    if not _isstr(rel) or not rel or rel.startswith("/") or "\\" in rel or "\x00" in rel or ".." in pathlib.PurePosixPath(rel).parts:
        return None
    try:
        p = (root / rel).resolve()
    except (OSError, ValueError):
        return None
    return p if p.is_relative_to(root) else None


def _cached(path, loader):
    st = path.stat()
    key = (str(path), st.st_size, st.st_mtime_ns)
    if key not in _CACHE:
        _CACHE[key] = loader(path.read_bytes())
    return _CACHE[key]


def _labels(raw):
    out = {}
    for line in raw.decode("utf-8").split("\n"):
        if line:
            r = json.loads(line)
            out[r["ruling"]] = (line, r)
    return out


def validate_row_against_source(row, root):
    """Re-read the committed source files and confirm the utility row reproduces them."""
    rid = row.get("id", "?") if isinstance(row, dict) else "?"
    try:
        s = row["source"]
        errs = []
        want = {"facts_path": f"backend/data/facts/{s['ruling']}.txt", "labels_path": LABELS_FILE, "split_file": SPLIT_FILE,
                "split_key": SPLIT_KEY.get(row["split"])}
        for k, v in want.items():
            if s[k] != v:
                errs.append(f"{rid}: source.{k} must be {v!r}")
        if errs:
            return errs
        facts_p, labels_p, split_p = (_safe_path(root, s[k]) for k in ("facts_path", "labels_path", "split_file"))
        if not (facts_p and labels_p and split_p and facts_p.is_file() and labels_p.is_file() and split_p.is_file()):
            return [f"{rid}: source path outside the repository or missing"]
        split = _cached(split_p, lambda b: json.loads(b.decode("utf-8")))
        if s["ruling"] not in split.get(s["split_key"], []):
            errs.append(f"{rid}: ruling is not in {SPLIT_FILE}:{s['split_key']}")
        facts = facts_p.read_bytes()
        if sha256_bytes(facts) != s["facts_sha256"]:
            errs.append(f"{rid}: facts file hash differs from the committed source")
        elif row["payload"][row["facts_start"]:row["facts_end"]] != facts.decode("utf-8"):
            errs.append(f"{rid}: payload facts section differs from the source file")
        if sha256_bytes(labels_p.read_bytes()) != s["labels_sha256"]:
            errs.append(f"{rid}: labels file hash differs")
        else:
            found = _cached(labels_p, _labels).get(s["ruling"])
            if found is None:
                errs.append(f"{rid}: ruling not in labels file")
            else:
                if sha256_bytes(found[0].encode("utf-8")) != s["label_row_sha256"]:
                    errs.append(f"{rid}: label row hash differs")
                if found[1]["primary_origin"] != row["expected_origin"]["country"]:
                    errs.append(f"{rid}: expected origin differs from the source label")
        return errs
    except (KeyError, TypeError, ValueError, OSError, UnicodeDecodeError) as e:
        return [f"{rid}: source check failed: {type(e).__name__}"]


def check_disjoint(a_rows, b_rows):
    errs = []
    try:
        if {r["id"] for r in a_rows} & {r["id"] for r in b_rows}:
            errs.append("split overlap: ids")
        if {r["payload_sha256"] for r in a_rows} & {r["payload_sha256"] for r in b_rows}:
            errs.append("split overlap: payloads")
        vals = lambda rs: {(p["class"], p["canonical"]) for r in rs for p in r["planted"]}
        if vals(a_rows) & vals(b_rows):
            errs.append("split overlap: planted values")
        src = lambda rs: {r["source"]["ruling"] for r in rs if "source" in r}
        if src(a_rows) & src(b_rows):
            errs.append("split overlap: source rulings")
        fh = lambda rs: {r["source"]["facts_sha256"] for r in rs if "source" in r}
        if fh(a_rows) & fh(b_rows):
            errs.append("split overlap: source facts")
    except (KeyError, TypeError):
        errs.append("split overlap check could not run on malformed rows")
    return errs


def check_no_results(obj, path="protocol"):
    errs = []
    if isinstance(obj, dict):
        if obj.get("scored_results") is not None:
            errs.append(f"{path}: scored_results must be null before scoring")
        for k, v in obj.items():
            if k in RESULT_KEYS:
                errs.append(f"{path}.{k}: result-like key not allowed in a frozen protocol")
            errs += check_no_results(v, f"{path}.{k}")
    elif isinstance(obj, list):
        for i, v in enumerate(obj):
            errs += check_no_results(v, f"{path}[{i}]")
    return errs


def check_protocol(proto, actual_counts, sources_bytes):
    errs = []
    if not isinstance(proto, dict):
        return ["protocol is not an object"]
    body = _gen().PROTOCOL_BODY
    derived = {"fixtures", "counts", "sources_sha256"}
    if set(proto) != set(body) | derived:
        errs.append(f"protocol keys differ from the frozen contract: {sorted(set(proto) ^ (set(body) | derived))}")
    for k, v in body.items():
        if proto.get(k) != v:
            errs.append(f"protocol.{k} differs from the frozen contract")
    for k, v in CORE.items():
        got = proto.get(k)
        if k == "modes":
            got = [m.get("id") for m in got] if isinstance(got, list) and all(isinstance(m, dict) for m in got) else None
        if k == "gates":
            got = {x: got.get(x) for x in v} if isinstance(got, dict) else None
        if got != v:
            errs.append(f"protocol.{k} must be {v!r}")
    if proto.get("budget", {}).get("paid_calls_in_task") != 0:
        errs.append("protocol.budget.paid_calls_in_task must be 0")
    sc = proto.get("scope", {})
    if not isinstance(sc, dict) or sc.get("default_on") is not True or sc.get("client_selectable_exemption") is not False or sc.get("pinned_case_exempt") is not False:
        errs.append("protocol.scope default-on and no-exemption flags are wrong")
    if proto.get("counts") != actual_counts:
        errs.append("protocol.counts differ from the actual row counts")
    if proto.get("sources_sha256") != sha256_bytes(sources_bytes):
        errs.append("protocol.sources_sha256 does not match sources.json")
    return errs


def _load_rows(path):
    errs, rows = [], []
    try:
        raw = path.read_bytes()
        text = raw.decode("utf-8")
    except (OSError, UnicodeDecodeError) as e:
        return None, [f"{path.name}: unreadable ({type(e).__name__})"]
    if "\r" in text or not text.endswith("\n") or not text.isascii():
        errs.append(f"{path.name}: must be ASCII with LF line endings and a final newline")
    for n, line in enumerate(text.split("\n")[:-1] if text.endswith("\n") else text.split("\n"), 1):
        try:
            r = json.loads(line)
        except ValueError:
            errs.append(f"{path.name}:{n}: malformed JSON line")
            continue
        rows.append(r)
    return rows, errs


def check_freeze(base):
    errs = []
    p = base / "FREEZE.sha256"
    if not p.is_file():
        return ["missing FREEZE.sha256"]
    try:
        text = p.read_bytes().decode("utf-8")
    except UnicodeDecodeError:
        return ["FREEZE.sha256 is not UTF-8"]
    seen = {}
    for line in text.split("\n"):
        if not line:
            continue
        m = re.fullmatch(r"([0-9a-f]{64})  (\S+)", line)
        if not m:
            errs.append(f"FREEZE.sha256: malformed line {line[:40]!r}")
            continue
        h, rel = m.groups()
        if rel in seen:
            errs.append(f"FREEZE.sha256: duplicate member {rel}")
        seen[rel] = h
    if set(seen) != FREEZE_MEMBERS:
        errs.append(f"FREEZE.sha256 membership must be exactly the frozen set; differs by {sorted(set(seen) ^ FREEZE_MEMBERS)}")
    for rel, h in seen.items():
        if rel not in FREEZE_MEMBERS:
            continue
        f = base / rel
        if not f.is_file() or sha256_bytes(f.read_bytes()) != h:
            errs.append(f"FREEZE mismatch for {rel}")
    return errs


def check_sources(root, sources, rows_by_file):
    errs = []
    if not isinstance(sources, dict) or not isinstance(sources.get("files"), list):
        return ["sources.json malformed"]
    listed = {}
    for s in sources["files"]:
        if not isinstance(s, dict) or set(s) != {"path", "sha256", "role"}:
            errs.append("sources.json: malformed file entry")
            continue
        p = _safe_path(root, s["path"])
        if p is None or not p.is_file():
            errs.append(f"source {s['path']!r}: unsafe or missing path")
        elif sha256_bytes(p.read_bytes()) != s["sha256"]:
            errs.append(f"source {s['path']}: hash differs")
        if s["path"] in listed:
            errs.append(f"source {s['path']}: listed twice")
        listed[s["path"]] = s
    for need, role in [(SPLIT_FILE, "split_file"), (LABELS_FILE, "label_file"), *((m, "media_reference_only") for m in MEDIA_FILES)]:
        if listed.get(need, {}).get("role") != role:
            errs.append(f"sources.json must list {need} with role {role}")
    want_facts = {}
    for name, (kind, split) in FIXTURES.items():
        if kind == "utility":
            for r in rows_by_file.get(name) or []:
                try:
                    want_facts[r["source"]["facts_path"]] = (r["source"]["facts_sha256"], f"utility_facts_{split}")
                except (KeyError, TypeError):
                    pass
    for path, (h, role) in want_facts.items():
        e = listed.get(path)
        if not e or e["sha256"] != h or e["role"] != role:
            errs.append(f"sources.json missing or wrong entry for facts file {path}")
    extra = {p for p, e in listed.items() if str(e.get("role", "")).startswith("utility_facts")} - set(want_facts)
    if extra:
        errs.append(f"sources.json lists facts files no row uses: {sorted(extra)[:3]}")
    sel = sources.get("selection", {})
    if not isinstance(sel, dict) or sel.get("external_source_operations") != 0:
        errs.append("sources.selection.external_source_operations must be 0")
    try:
        gen = _gen()
        for split, key, tag in (("dev", "dev", "dev"), ("reserved", "final", "reserved")):
            n = len(rows_by_file.get(f"utility-{split}.jsonl") or [])
            chosen, total, eligible = gen.utility_selection(root, key, gen.N_UTILITY[split], tag)
            exp = {"eligible": eligible, "selected": len(chosen), "split_key": key, "split_size": total, "tag": tag}
            if sel.get(split if split == "reserved" else "development") != exp:
                errs.append(f"sources.selection.{split} differs from the recomputed selection")
            got = [r.get("source", {}).get("ruling") for r in rows_by_file.get(f"utility-{split}.jsonl") or [] if isinstance(r, dict)]
            if got != [c[1] for c in chosen] or n != len(chosen):
                errs.append(f"utility-{split}: rows are not the first N by the frozen salted-hash selection")
        if sel.get("rule") != gen.SELECTION_RULE:
            errs.append("sources.selection.rule differs from the frozen rule")
    except Exception as e:  # recomputation depends on committed sources; report, never raise
        errs.append(f"selection recomputation failed: {type(e).__name__}")
    return errs


def validate_tree(root):
    try:
        return _validate_tree(pathlib.Path(root))
    except Exception as e:  # a validator must reject, not crash
        return [f"validator internal failure: {type(e).__name__}"]


def _validate_tree(root):
    base = root / "eval" / "privacy"
    errs = []
    try:
        sources_bytes = (base / "sources.json").read_bytes()
        proto = json.loads((base / "protocol.json").read_bytes().decode("utf-8"))
        sources = json.loads(sources_bytes.decode("utf-8"))
    except (OSError, ValueError) as e:
        return [f"cannot read protocol or sources: {type(e).__name__}"]
    errs += check_no_results(proto)
    rows_by_file, counts = {}, {}
    for name, (kind, split) in FIXTURES.items():
        p = base / "fixtures" / name
        if not p.is_file():
            errs.append(f"missing fixture {name}")
            continue
        rows, e = _load_rows(p)
        errs += e
        if rows is None:
            continue
        rows_by_file[name] = rows
        counts[f"{kind}_{split}"] = len(rows)
        if len(rows) < MIN_RESERVED.get(name, 1):
            errs.append(f"{name}: {len(rows)} rows, need at least {MIN_RESERVED.get(name, 1)}")
        ids = [r.get("id") if isinstance(r, dict) else None for r in rows]
        pays = [r.get("payload_sha256") if isinstance(r, dict) else None for r in rows]
        if len(set(map(str, ids))) != len(rows) or len(set(map(str, pays))) != len(rows):
            errs.append(f"{name}: duplicate ids or payloads")
        meta = proto.get("fixtures", {}).get(name) if isinstance(proto.get("fixtures"), dict) else None
        if not isinstance(meta, dict) or meta.get("sha256") != sha256_bytes(p.read_bytes()) or meta.get("rows") != len(rows):
            errs.append(f"{name}: protocol hash or row count does not match")
        for r in rows:
            if isinstance(r, dict) and r.get("split") != split:
                errs.append(f"{r.get('id')}: wrong split for {name}")
            re_ = validate_row(r, kind)
            errs += re_
            if kind == "utility" and not re_:
                errs += validate_row_against_source(r, root)
        if kind == "transport":
            errs += _coverage(name, split, rows)
    if isinstance(proto.get("fixtures"), dict) and set(proto["fixtures"]) != set(FIXTURES):
        errs.append("protocol.fixtures must list exactly the four fixture files")
    expected_counts = {f"{k}_{s}": counts.get(f"{k}_{s}") for k, s in FIXTURES.values()}
    errs += check_protocol(proto, expected_counts, sources_bytes)
    for kind in ("transport", "utility"):
        a, b = rows_by_file.get(f"{kind}-dev.jsonl"), rows_by_file.get(f"{kind}-reserved.jsonl")
        if a is not None and b is not None:
            errs += [f"{kind}: {e}" for e in check_disjoint(a, b)]
    errs += check_sources(root, sources, rows_by_file)
    errs += check_freeze(base)
    return errs


def _coverage(name, split, rows):
    seen, kept = {c: 0 for c in CLASSES}, {t: 0 for t in TRANSPORT_PRESERVED}
    for r in rows:
        if not isinstance(r, dict) or not _list_of_dicts(r, "planted") or not _list_of_dicts(r, "preserved"):
            continue
        for s in r["planted"]:
            if _isstr(s.get("class")) and s["class"] in seen:
                seen[s["class"]] += 1
        for s in r["preserved"]:
            if _isstr(s.get("type")) and s["type"] in kept:
                kept[s["type"]] += 1
    need = 20 if split == "reserved" else 3
    errs = []
    thin = sorted(c for c, n in seen.items() if n < need)
    if thin:
        errs.append(f"{name}: planted classes under-represented {thin}")
    thin = sorted(c for c, n in kept.items() if n < need)
    if thin:
        errs.append(f"{name}: preserved types under-represented {thin}")
    return errs


if __name__ == "__main__":
    root = pathlib.Path(sys.argv[1] if len(sys.argv) > 1 else ".")
    e = validate_tree(root)
    print("\n".join(e) if e else "ok")
    sys.exit(1 if e else 0)
