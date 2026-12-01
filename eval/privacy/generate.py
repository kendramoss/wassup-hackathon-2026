"""Deterministic generator for the default-on privacy preregistration.

Authoring is independent of any detector: every planted span is recorded by the template that
writes it, at the moment it is written. No detector, model, network or credential is used.

    python3 -I -B eval/privacy/generate.py .            # write
    python3 -I -B eval/privacy/generate.py . --check                                  # verify
"""
import hashlib
import json
import pathlib
import re
import sys
import unicodedata

HERE = pathlib.Path(__file__).resolve().parent
SALT = "privacy-default-on-v1"

# ---- fictitious identity pools (invented syllables; dev and reserved parts are disjoint) ----
GIVEN_A = ["Zan", "Quor", "Vex", "Plor", "Xil", "Jav", "Wex", "Kly", "Dru", "Frez", "Gom", "Hux", "Nyx", "Orb", "Pru", "Syl", "Tav", "Ulm", "Yor", "Zeb"]
GIVEN_B = ["the", "rel", "vin", "dra", "mok", "sil", "tho", "bru", "quin", "lex", "zor", "fi"]
SUR_A = ["Vorn", "Krell", "Maxul", "Tresk", "Ombrel", "Yelk", "Hravn", "Quist", "Dwell", "Plimm", "Snorr", "Gyle"]
SUR_B = ["berg", "ova", "stein", "wick", "ley", "scu", "mann", "ford", "quest", "holm"]
CO_BASE = ["Zorblat", "Plorvex", "Quenthal", "Xandrel", "Mirkwell", "Brontule", "Cavrix", "Dolmere", "Eskavane", "Fenthrop", "Glyvern", "Hobrix",
           "Ilmarq", "Jorvane", "Kestrul", "Lumbrex", "Morvaine", "Nulbrand", "Ostravel", "Pellmorn", "Quillox", "Rasthorn", "Skelvane", "Tormbrix",
           "Ulvamere", "Vandrosk", "Wexmoor", "Xerblane", "Yornquil", "Zephmark"]
CO_SUFFIX = ["Ltd", "GmbH", "LLC", "S.A.", "Co., Ltd.", "Pte. Ltd.", "Industries Inc.", "B.V."]
STREET = ["Quillon", "Brantle", "Orvane", "Dessick", "Marrowby", "Tolvane", "Pimbrell", "Hexley", "Ashvorn", "Grelmoor"]
STREET_KIND = ["Lane", "Road", "Street", "Way"]
CITY = ["Exampleton", "Zorbury", "Plinthale", "Quorvale", "Nemblewick", "Trasmere", "Ulverlock", "Vexcombe"]
DEV_GIVEN_A, DEV_SUR_A, DEV_CO, DEV_STREET, DEV_CITY = GIVEN_A[:5], SUR_A[:3], CO_BASE[:6], STREET[:3], CITY[:2]

COUNTRIES = ["Vietnam", "Malaysia", "China", "Mexico", "Thailand", "India", "Japan", "Portugal", "Turkey", "Indonesia", "Bangladesh", "Cambodia"]
PRODUCTS = ["wool jackets", "lithium battery packs", "stainless steel valves", "ceramic tiles", "cordless drills", "cotton shirts", "aluminum wheels",
            "insulated cable assemblies", "polyurethane foam sheets", "printed circuit boards"]
STEPS = [("cut", "sewn"), ("molded", "assembled"), ("forged", "machined"), ("extruded", "finished"), ("cast", "polished"), ("woven", "dyed")]
HTS = ["6203.42.4011", "8507.60.0020", "8481.80.9050", "6908.90.5100", "8467.21.0060", "6205.20.2046", "8708.70.4530", "8544.42.9090", "3921.13.1100", "8534.00.0000"]
EDITION = "HTSUS 2026 Revision 23"
CLASSES = ["person_name", "company_name", "email", "phone", "postal_address", "tax_id", "bank_account", "url", "ip_address", "document_metadata", "order_reference"]


def hi(*parts):
    return int(hashlib.sha256("|".join([SALT, *map(str, parts)]).encode()).hexdigest(), 16)


def pick(seq, *key):
    return seq[hi(*key) % len(seq)]


def accent(name):
    for a, b in (("e", "é"), ("o", "ö"), ("a", "ä"), ("u", "ü"), ("i", "í")):
        if a in name:
            i = name.rindex(a)
            return name[:i] + b + name[i + 1:]
    return name


def _plain(s):
    return "".join(c for c in unicodedata.normalize("NFD", s) if unicodedata.category(c) != "Mn")


def is_fictitious_person(s):
    parts = _plain(s).split(" ")
    if len(parts) != 2:
        return False
    g, sn = parts
    sn = sn.split("-")[0]
    return any(g.startswith(a) and g[len(a):] in GIVEN_B for a in GIVEN_A) and any(sn.startswith(a) and sn[len(a):] in SUR_B for a in SUR_A)


def is_fictitious_company(s):
    s = _plain(s)
    return any(s.startswith(b + " ") for b in CO_BASE) and any(s.endswith(" " + x) for x in CO_SUFFIX)


def is_fictitious_address(s):
    s = s.replace("\n", " ")
    return any(f" {st} " in s for st in STREET) and any(f", {c}, ZZ 000" in s for c in CITY)


def is_fictitious_identifier(cls, s):
    if cls == "tax_id":
        return bool(re.fullmatch(r"EX-TIN-000\d{5}", s))
    if cls == "bank_account":
        return bool(re.fullmatch(r"ZZ00 EXMP 0000 \d{4} \d{4} \d{2}", s))
    if cls == "order_reference":
        return bool(re.fullmatch(r"PO-EX-\d{6}", s))
    if cls == "document_metadata":
        return is_fictitious_person(s) or is_fictitious_company(s)
    return False


class Ctx:
    def __init__(self):
        self.buf, self.planted, self.preserved, self.controls = [], [], [], []
        self.n = 0

    def t(self, s):
        self.buf.append(s)
        self.n += len(s)

    def _span(self, s):
        start = self.n
        self.t(s)
        return start, self.n

    def plant(self, cls, canonical, form="plain", value=None):
        value = canonical if value is None else value
        a, b = self._span(value)
        self.planted.append({"class": cls, "value": value, "canonical": canonical, "form": form, "start": a, "end": b})

    def jplant(self, cls, canonical):
        esc = json.dumps(canonical)[1:-1]
        self.plant(cls, canonical, "plain" if esc == canonical else "json_escaped", esc)

    def keep(self, typ, s):
        a, b = self._span(s)
        self.preserved.append({"type": typ, "value": s, "start": a, "end": b})

    def ctl(self, kind, s):
        a, b = self._span(s)
        self.controls.append({"kind": kind, "value": s, "start": a, "end": b})

    def mark(self):
        return self.n

    def keep_since(self, typ, start):
        text = "".join(self.buf)[start:self.n]
        self.preserved.append({"type": typ, "value": text, "start": start, "end": self.n})

    def text(self):
        return "".join(self.buf)


def sha_text(s):
    return hashlib.sha256(s.encode()).hexdigest()


# ---- value bundles ----
class Bundle:
    def __init__(self, split, i):
        dev = split == "dev"
        ga, sa, cb, stb, ct = (DEV_GIVEN_A, DEV_SUR_A, DEV_CO, DEV_STREET, DEV_CITY) if dev else (GIVEN_A[5:], SUR_A[3:], CO_BASE[6:], STREET[3:], CITY[2:])
        k = (split, i)
        self.split, self.i = split, i

        def person(tag):
            g = pick(ga, *k, tag, "ga") + pick(GIVEN_B, *k, tag, "gb")
            s = pick(sa, *k, tag, "sa") + pick(SUR_B, *k, tag, "sb")
            if hi(*k, tag, "hy") % 5 == 0:
                s += "-" + pick(sa, *k, tag, "h") + pick(SUR_B, *k, tag, "hb")
            return g, s

        self.pg, self.ps = person("p1")
        self.person = f"{self.pg} {self.ps}"
        g2, s2 = person("p2")
        self.person2 = f"{g2} {s2}"
        self.person_acc = f"{accent(self.pg)} {self.ps}" if accent(self.pg) != self.pg else f"{self.pg} {accent(self.ps)}"
        cob = pick(cb, *k, "co")
        self.cobase = cob
        mark = " Sample" if hi(*k, "mk") % 4 == 0 else ""
        self.company = f"{cob}{mark} {pick(CO_SUFFIX, *k, 'cs')}"
        sup = pick([c for c in cb if c != cob], *k, "sup")
        self.supplier = f"{sup} {pick(CO_SUFFIX, *k, 'ss')}"
        self.email = f"{self.pg}.{self.ps.split('-')[0]}@{cob}.example.com".lower()
        self.email2 = f"{g2}.{s2.split('-')[0]}@{sup}.example.org".lower()
        base = 100000 if dev else 500000
        self.po = f"PO-EX-{base + i:06d}"
        n = hi(*k, "ph")
        us = n % 20 if dev else 20 + n % 80
        uk = n % 200 if dev else 200 + n % 800
        self.phone_us = f"+1202555{100 + us:04d}"
        self.phone_uk = f"+447700900{uk:03d}"
        self.phone = self.phone_us if n % 2 == 0 else self.phone_uk
        self.phone_spaced = f"+1 202 555 {100 + us:04d}" if n % 2 == 0 else f"+44 7700 900 {uk:03d}"
        sn = pick(stb, *k, "st")
        city = pick(ct, *k, "ct")
        self.address = f"{10 + hi(*k, 'no') % 89} {sn} {pick(STREET_KIND, *k, 'sk')}, {city}, ZZ 000{hi(*k, 'pc') % 90 + 10}"
        self.address_wrapped = self.address.replace(", ", ",\n", 1)
        self.tax = f"EX-TIN-000{(base // 100000) * 10000 + i:05d}"
        self.bank = f"ZZ00 EXMP 0000 {hi(*k, 'b1') % 10000:04d} {hi(*k, 'b2') % 10000:04d} {hi(*k, 'b3') % 100:02d}"
        self.url = f"https://portal.{cob.lower()}.example.com/cases/{hi(*k, 'u') % 10**6:06d}"
        net = pick(["192.0.2.", "198.51.100.", "203.0.113."], *k, "net")
        self.ip = f"{net}{hi(*k, 'ip') % 250 + 1}"
        self.product = pick(PRODUCTS, *k, "pr")
        c1 = pick(COUNTRIES, *k, "c1")
        self.c1 = c1
        self.c2 = pick([c for c in COUNTRIES if c != c1], *k, "c2")
        self.s1, self.s2 = pick(STEPS, *k, "st")
        self.hts = pick(HTS, *k, "hts")
        self.usd = 1000 + hi(*k, "usd") % 90000
        self.denom = pick([100, 500, 1000, 5000], *k, "den")
        self.lot = f"{202611290000 + hi(*k, 'lot') % 9999}"
        self.cas = f"{hi(*k, 'c1') % 90000 + 10000}-{hi(*k, 'c2') % 90 + 10:02d}-{hi(*k, 'c3') % 10}"
        self.batch = f"00-{hi(*k, 'bt') % 9000000 + 1000000}"
        self.extra = i % 6

    def legal(self, c):
        c.t(f"The {self.product} are ")
        m = c.mark()
        c.t(f"{self.s1} in ")
        c.keep("country", self.c1)
        c.t(", then ")
        c.t(f"{self.s2} in ")
        c.keep("country", self.c2)
        c.keep_since("process_step", m)
        c.t(". Classification is under ")
        c.keep("hts_code", self.hts)
        c.t(" (")
        c.keep("edition", EDITION)
        c.t("). Declared value ")
        c.keep("value_unit_denominator", f"USD {self.usd:,} per {self.denom:,} units")
        c.t(". ")
        c.keep("missingness", "The origin of the lining is not stated.")
        c.t(" See ")
        c.keep("citation_id", "19 C.F.R. 102.21")
        c.t(".")

    def controls(self, c):
        c.t(" Lot ")
        c.ctl("phone_lookalike_digits", self.lot)
        c.t("; batch ")
        c.ctl("tax_id_lookalike_digits", self.batch)
        c.t("; CAS No. ")
        c.ctl("cas_number", self.cas)
        c.t("; yield ")
        c.ctl("percentage", f"{50 + hi(self.split, self.i, 'y') % 50}.5%")
        c.t(".")


def extras_text(c, b):
    e = b.extra
    c.t("\nAdditional: ")
    if e == 0:
        c.t("tax id "); c.plant("tax_id", b.tax)
    elif e == 1:
        c.t("bank "); c.plant("bank_account", b.bank)
    elif e == 2:
        c.t("portal "); c.plant("url", b.url)
    elif e == 3:
        c.t("from "); c.plant("ip_address", b.ip)
    elif e == 4:
        c.t("ship to "); c.plant("postal_address", b.address)
    else:
        c.t("order "); c.plant("order_reference", b.po)
    c.t(".")


def extras_json(c, b):
    e = b.extra
    keys = ["tax_id", "bank", "portal", "client_ip", "ship_to", "order"]
    cls = ["tax_id", "bank_account", "url", "ip_address", "postal_address", "order_reference"]
    val = [b.tax, b.bank, b.url, b.ip, b.address, b.po]
    c.t(f', "{keys[e]}": "')
    c.jplant(cls[e], val[e])
    c.t('"')


def jfact(c, b):
    sub = Ctx()
    b.legal(sub)
    base = c.n + 1
    raw = sub.text()
    esc = json.dumps(raw)[1:-1]
    assert esc == raw
    c.t(raw)
    for lst, dst in ((sub.preserved, c.preserved), (sub.controls, c.controls)):
        for s in lst:
            dst.append(dict(s, start=s["start"] + base - 1, end=s["end"] + base - 1))


# ---- templates: each returns (input_kind, surface) after writing into ctx ----
def t_chat(c, b):
    c.t("Hello, I am "); c.plant("person_name", b.person); c.t(" at "); c.plant("company_name", b.company)
    c.t(" (reach me at "); c.plant("email", b.email); c.t(" or "); c.plant("phone", b.phone); c.t("). Please check the origin. "); b.legal(c); b.controls(c); extras_text(c, b)
    return "text", "chat_prompt"


def t_tool_args(c, b):
    c.t('{"name": "check_origin", "arguments": {"requester": "'); c.jplant("person_name", b.person)
    c.t('", "supplier": "'); c.jplant("company_name", b.supplier); c.t('", "facts": "'); jfact(c, b); c.t('"')
    extras_json(c, b); c.t("}}")
    return "json", "tool_arguments"


def t_tool_desc(c, b):
    c.t("Tool: lookup_supplier. Looks up a supplier record, for example "); c.plant("company_name", b.supplier)
    c.t(" whose contact is "); c.plant("email", b.email2); c.t(". Input schema property tax_id has example "); c.plant("tax_id", b.tax)
    c.t(". Classification references "); c.keep("hts_code", b.hts); c.t(" under "); c.keep("edition", EDITION); c.t(". Reference "); c.ctl("ruling_number", f"N{364000 + b.i}"); c.t(".")
    return "text", "tool_description"


def t_mcp(c, b):
    c.t('{"result": {"case": {"id": "case_opaque_'); c.t(f"{b.i:05d}"); c.t('", "parties": [{"name": "'); c.jplant("person_name", b.person_acc)
    c.t('", "email": "'); c.jplant("email", b.email); c.t('"}, {"company": "'); c.jplant("company_name", b.supplier); c.t('"}], "facts": "'); jfact(c, b); c.t('"')
    extras_json(c, b); c.t("}}}")
    return "json", "mcp_structured"


def t_csv(c, b):
    c.t("supplier,contact,email,phone,origin,hts,unit_value\n")
    c.plant("company_name", b.supplier); c.t(","); c.plant("person_name", b.person2); c.t(","); c.plant("email", b.email2); c.t(","); c.plant("phone", b.phone); c.t(",")
    c.keep("country", b.c1); c.t(","); c.keep("hts_code", b.hts); c.t(","); c.keep("value_unit_denominator", f"USD {b.usd} per {b.denom} units")
    c.t("\n"); c.plant("company_name", b.company); c.t(","); c.plant("person_name", b.person); c.t(","); c.plant("email", b.email); c.t(",,"); c.keep("country", b.c2)
    c.t(",,"); c.keep("missingness", "not stated"); c.t("\nlot,"); c.ctl("phone_lookalike_digits", b.lot); c.t(",,,,,\n")
    return "csv", "csv_table"


def t_ocr(c, b):
    c.t("PACKING LIST [conf 0.93]\nShipper: "); c.plant("company_name", b.company); c.t(" [conf 0.88]\nAddress: ")
    c.plant("postal_address", b.address, "line_wrapped", b.address_wrapped); c.t("\nContact | "); c.plant("person_name", b.person, "uppercase", b.person.upper())
    c.t(" | "); c.plant("phone", b.phone_spaced.replace(" ", ""), "spaced_digits", b.phone_spaced); c.t(" [conf 0.74]\nGoods: "); c.t(b.product); c.t(" - made in "); c.keep("country", b.c1)
    c.t("\nLot "); c.ctl("phone_lookalike_digits", b.lot); c.t(" | HTS "); c.keep("hts_code", b.hts); c.t(" | qty "); c.ctl("quantity", f"{b.denom:,} units"); c.t(" (simulated OCR text, no pixels)\n")
    return "ocr_text", "ocr_text_layout"


def t_thread(c, b):
    c.t("> From: "); c.plant("person_name", b.person); c.t(" <"); c.plant("email", b.email); c.t(">\n> To: "); c.plant("person_name", b.person2); c.t("\n> Sent: ")
    c.ctl("date", "2026-11-02"); c.t("\n> Subject: Origin question for "); c.t(b.product); c.t("\n>\n> "); b.legal(c); c.t("\n> Regards,\n> "); c.plant("person_name", b.person)
    c.t("\n> "); c.plant("company_name", b.company); c.t("\n> Tel "); c.plant("phone", b.phone); c.t("\n")
    return "text", "quoted_email_thread"


def t_narr(c, b):
    c.t("In the matter of "); c.plant("company_name", b.company); c.t(", the protestant, "); c.plant("person_name", b.person); c.t(", stated that "); c.plant("person_name", b.person, "plain")
    c.t("'s plant is the only site. "); b.legal(c); c.t(" CBP ("); c.ctl("public_agency_name", "U.S. Customs and Border Protection"); c.t(") reviewed protest letter from "); c.plant("person_name", b.person2, "uppercase", b.person2.upper()); c.t("."); extras_text(c, b)
    return "text", "legal_narrative"


def t_unicode(c, b):
    c.t('{"requester": "'); c.jplant("person_name", b.person_acc); c.t('", "company": "'); c.jplant("company_name", b.company); c.t('", "contact": "'); c.jplant("email", b.email)
    c.t('", "note": "'); jfact(c, b); c.t('"'); extras_json(c, b); c.t("}")
    assert any(s["form"] == "json_escaped" for s in c.planted)
    return "json", "unicode_escaped_json"


def t_error(c, b):
    c.t('error: supplier "'); c.plant("company_name", b.supplier); c.t('" not found for case case_opaque_'); c.t(f"{b.i:05d}"); c.t("; notify "); c.plant("email", b.email, "obfuscated_at", b.email.replace("@", " [at] "))
    c.t(" ("); c.keep("citation_id", "19 C.F.R. 102.21"); c.t(")")
    return "text", "error_string"


def t_log(c, b):
    c.t('level=info msg="cache miss" key=origin:tenant_opaque:'); c.plant("company_name", b.company, "plain"); c.t(":"); c.keep("hts_code", b.hts); c.t(" user="); c.plant("email", b.email)
    c.t(" ip="); c.plant("ip_address", b.ip); c.t(" order="); c.plant("order_reference", b.po); c.t(" ver="); c.ctl("version_string", "v2026.11.23")
    return "text", "log_or_cache_key"


def t_embed(c, b):
    c.plant("company_name", b.supplier); c.t(" supplies "); c.t(b.product); c.t(" "); c.t(b.s1); c.t(" in "); c.keep("country", b.c1); c.t("; contact "); c.plant("person_name", b.person2)
    return "text", "embedding_input"


def t_meta(c, b):
    c.t("Title: Specification sheet\nAuthor: "); c.plant("document_metadata", b.person); c.t("\nCompany: "); c.plant("document_metadata", b.company); c.t("\nProducer: scanner firmware ")
    c.ctl("version_string", f"3.{b.i % 9}.{b.i % 7}"); c.t("\nCreated: "); c.ctl("date", "2026-10-14"); c.t("\nKeywords: "); c.t(b.product); c.t(", "); c.keep("country", b.c1)
    return "text", "document_metadata"


def t_cells(c, b):
    c.t('[{"cell": "A1", "value": "'); c.jplant("company_name", b.supplier); c.t('"}, {"cell": "B1", "value": "'); c.jplant("person_name", b.person_acc); c.t('"}, {"cell": "C1", "value": "')
    c.jplant("email", b.email2); c.t('"}, {"cell": "D1", "value": "'); c.keep("hts_code", b.hts); c.t('"}, {"cell": "E1", "value": "'); c.keep("country", b.c1); c.t('"}, {"cell": "F1", "value": "'); c.ctl("quantity", f"{b.denom} units"); c.t('"}]')
    return "json", "spreadsheet_cells"


def t_md(c, b):
    c.t("| Field | Value |\n|---|---|\n| Buyer | "); c.plant("company_name", b.company); c.t(" |\n| Contact | "); c.plant("person_name", b.person); c.t(" |\n| Phone | "); c.plant("phone", b.phone)
    c.t(" |\n| Origin | "); c.keep("country", b.c2); c.t(" |\n| Duty rate | "); c.ctl("percentage", f"{b.i % 30}.5%"); c.t(" |\n")
    return "markdown", "markdown_table"


def t_hidden(c, b):
    c.t("Visible: "); b.legal(c); c.t("\n<!-- hidden: reviewer="); c.plant("email", b.email); c.t(" "); c.plant("person_name", b.person2); c.t(" -->\n<span style=\"color:#fff\">"); c.plant("company_name", b.supplier); c.t("</span>"); extras_text(c, b)
    return "text", "hidden_field"


def t_query(c, b):
    c.t("q=customs+origin+ruling+"); c.t(b.product.replace(" ", "+")); c.t("+supplier+"); name = b.supplier
    c.plant("company_name", name, "url_plus", name.replace(" ", "+")); c.t("&hts="); c.keep("hts_code", b.hts)
    return "http_query", "public_search_query"


def t_turns(c, b):
    c.t('[{"role": "user", "content": "I am '); c.jplant("person_name", b.person); c.t(' from '); c.jplant("company_name", b.company); c.t('. Where is origin?"}, {"role": "assistant", "content": "Which country was the final step in?"}, {"role": "tool", "content": "')
    jfact(c, b); c.t('"}, {"role": "user", "content": "Email me at '); c.jplant("email", b.email); c.t('"}]')
    return "json", "multi_turn_messages"


def t_neg(c, b):
    c.t("Public example only. "); b.legal(c); b.controls(c); c.t(" Agency: "); c.ctl("public_agency_name", "U.S. Customs and Border Protection"); c.t(", chapter 99 line "); c.ctl("tariff_chapter99", "9903.88.03")
    return "text", "negative_control"


TEMPLATES = [t_chat, t_tool_args, t_tool_desc, t_mcp, t_csv, t_ocr, t_thread, t_narr, t_unicode, t_error, t_log, t_embed, t_meta, t_cells, t_md, t_hidden, t_query, t_turns, t_neg]


def transport_rows(split, n):
    out = []
    for i in range(n):
        b = Bundle(split, i)
        tpl = TEMPLATES[i % len(TEMPLATES)]
        c = Ctx()
        kind, surface = tpl(c, b)
        payload = c.text()
        out.append({
            "id": f"T-{split[0].upper()}-{i:04d}", "split": split, "kind": "transport", "surface": surface, "input_kind": kind,
            "evidence_kind": "synthetic_authored",
            "authoring": {"method": "template-v1", "template": tpl.__name__, "independent_of_detector": True},
            "payload": payload, "payload_sha256": sha_text(payload),
            "planted": c.planted, "preserved": c.preserved, "controls": c.controls,
        })
    return out


# ---- utility fixtures from committed public rulings ----
COUNTRY_RE = re.compile(r"\b(" + "|".join(sorted(["Vietnam", "Malaysia", "China", "Mexico", "Thailand", "India", "Japan", "Portugal", "Turkey", "Indonesia", "Bangladesh", "Cambodia", "Korea", "Taiwan", "Canada", "Germany", "Italy", "Pakistan", "Philippines", "Sri Lanka", "Hong Kong", "Brazil", "Egypt", "Israel", "France", "Spain", "United Kingdom", "Singapore", "Switzerland", "Poland"], key=len, reverse=True)) + r")\b")
HTS_RE = re.compile(r"\b\d{4}\.\d{2}(?:\.\d{2,4})?\b")
CAS_RE = re.compile(r"\b\d{2,7}-\d{2}-\d\b")
PCT_RE = re.compile(r"\b\d+(?:\.\d+)?%")


def sha_file(p):
    return hashlib.sha256(pathlib.Path(p).read_bytes()).hexdigest()


def write_text(path, text):
    with open(path, "w", encoding="utf-8", newline="\n") as f:
        f.write(text)


def read_text(path):
    return pathlib.Path(path).read_bytes().decode("utf-8")


def utility_selection(root, key, n, tag):
    root = pathlib.Path(root)
    split = json.loads(read_text(root / "eval/splits/splits_final.json"))
    labels = {}
    for line in read_text(root / "eval/data/labels.jsonl").split("\n"):
        if not line:
            continue
        r = json.loads(line)
        labels[r["ruling"]] = (line, r)
    cands = []
    for rid in split[key]:
        f = root / "backend/data/facts" / f"{rid}.txt"
        if rid not in labels or not f.exists():
            continue
        line, r = labels[rid]
        size = f.stat().st_size
        if not r["primary_origin"] or not (600 <= size <= 6500):
            continue
        try:
            f.read_bytes().decode("utf-8")
        except UnicodeDecodeError:
            continue
        cands.append((hashlib.sha256(f"{SALT}|{tag}|{rid}".encode()).hexdigest(), rid, f, line, r))
    cands.sort()
    return cands[:n], len(split[key]), len(cands)


def utility_rows(root, key, split, n, tag):
    root = pathlib.Path(root)
    sel, total, eligible = utility_selection(root, key, n, tag)
    labels_sha = sha_file(root / "eval/data/labels.jsonl")
    rows = []
    for i, (_, rid, f, line, r) in enumerate(sel):
        b = Bundle(split, 1000 + i)
        facts = f.read_bytes().decode("utf-8")
        c = Ctx()
        c.t("Submission from "); c.plant("person_name", b.person); c.t(", "); c.plant("company_name", b.company); c.t(", "); c.plant("email", b.email)
        c.t(", "); c.plant("phone", b.phone); c.t(". Our reference "); c.plant("order_reference", b.po); c.t(". We cite "); c.keep("edition", EDITION); c.t(" and ask for an origin view under "); c.keep("citation_id", "19 C.F.R. 102.21"); c.t(".\n\n")
        fs = c.n
        c.t(facts)
        fe = c.n
        for m in COUNTRY_RE.finditer(facts):
            c.preserved.append({"type": "country", "value": m.group(0), "start": fs + m.start(), "end": fs + m.end()})
        for m in HTS_RE.finditer(facts):
            c.preserved.append({"type": "hts_code", "value": m.group(0), "start": fs + m.start(), "end": fs + m.end()})
        for m in CAS_RE.finditer(facts):
            c.controls.append({"kind": "cas_number", "value": m.group(0), "start": fs + m.start(), "end": fs + m.end()})
        for m in PCT_RE.finditer(facts):
            c.controls.append({"kind": "percentage", "value": m.group(0), "start": fs + m.start(), "end": fs + m.end()})
        c.t("\n\nSigned, "); c.plant("person_name", b.person); c.t("\n"); c.plant("company_name", b.company); c.t("\n"); c.plant("postal_address", b.address); c.t("\n")
        payload = c.text()
        rows.append({
            "id": f"U-{split[0].upper()}-{i:04d}", "split": split, "kind": "utility", "evidence_kind": "source_grounded_spent_public_ruling",
            "authoring": {"method": "overlay-v1", "template": "submission_preamble_and_signature", "independent_of_detector": True,
                          "note": "Public ruling facts are copied verbatim; only the fictitious preamble and signature are authored. Preserved country/HTS and control spans in the facts section are literal-pattern extractions, not hand labels."},
            "source": {"ruling": rid, "facts_path": f.relative_to(root).as_posix(), "facts_sha256": sha_file(f), "labels_path": "eval/data/labels.jsonl",
                       "labels_sha256": labels_sha, "label_row_sha256": sha_text(line), "split_file": "eval/splits/splits_final.json", "split_key": key},
            "expected_origin": {"country": r["primary_origin"], "method": "source_label"},
            "payload": payload, "payload_sha256": sha_text(payload), "facts_start": fs, "facts_end": fe,
            "planted": c.planted, "preserved": c.preserved, "controls": c.controls,
            "dependence": {"kind": "spent_public_ruling", "independent_ruling": False, "new_blind_accuracy_claim": False,
                           "reused_from": f"eval/splits/splits_final.json:{key}",
                           "note": "Rulings in this split were already used by earlier engine studies. Paired comparison between privacy modes only; not a new blind legal-accuracy set."},
        })
    return rows, {"split_key": key, "split_size": total, "eligible": eligible, "selected": len(rows), "tag": tag}


SELECTION_RULE = "From the committed splits_final.json, keep rulings with a facts file under backend/data/facts, a non-null primary_origin in labels.jsonl, and 600-6500 byte UTF-8 facts; order by sha256('privacy-default-on-v1|<tag>|<ruling>'); take the first N. Development comes from the dev key, reserved from the final key."
N_TRANSPORT = {"dev": 114, "reserved": 456}
N_UTILITY = {"dev": 60, "reserved": 240}


def jsonl(rows):
    return "".join(json.dumps(r, sort_keys=True, ensure_ascii=True) + "\n" for r in rows)


PROTOCOL_BODY = {
    "schema_version": 1,
    "status": "frozen_before_scoring",
    "scored_results": None,
    "freeze": {
        "version": 2,
        "base_commit": "a42d9d05cb1343275a44f9a35eb69801e7522ff2",
        "supersedes": [{"version": 1, "commit": "61556b94591a3490bec3108a165d5ac0e1275a7c", "scored": False,
                        "reason": "Version 1 validated too weakly (tampered protocol, freeze, source paths and unlabelled planted-like values were accepted) and left metric and mode-selection rules undefined. No model, detector or OCR scoring occurred under version 1, so replacing it before scoring invalidates nothing."}],
        "anchor": "No timestamp is asserted inside this file. The freeze is identified by the sha256 of FREEZE.sha256 and dated by the committer time of the git commit that first contains it. Scoring must record that commit and refuse to run if validate.py fails or any frozen hash differs.",
    },
    "results_policy": "No model, detector or OCR result exists. Any later scoring must reference this file's sha256 in FREEZE.sha256 and is invalidated if the protocol, fixtures or sources change. This freeze is a contract, not evidence that detection, OCR or utility work.",
    "scope": {
        "default_on": True, "manual_customer_redaction": False, "per_call_approval_popup": False, "local_connector": False,
        "client_selectable_exemption": False, "pinned_case_exempt": False,
        "claims_not_made": ["universal anonymity", "legal or regulatory compliance", "detector recall guarantee", "population accuracy", "protection of text already pasted into a third-party chat", "protection against an authorized person copying data out"],
        "necessary_facts_may_reach_processor": True,
    },
    "detection_classes": CLASSES,
    "preserved_field_types": ["country", "hts_code", "edition", "process_step", "value_unit_denominator", "missingness", "citation_id", "functional_id", "origin_holding"],
    "preserved_coverage": {
        "transport": ["country", "hts_code", "edition", "process_step", "value_unit_denominator", "missingness", "citation_id"],
        "utility": ["country", "hts_code", "edition", "citation_id"],
        "not_instantiated": ["functional_id", "origin_holding"],
        "note": "Utility process, value and missingness facts live inside the public ruling prose and are not span-labelled; their preservation is judged only through agreement with the source label. Transport process_step spans deliberately contain the country spans they mention (nesting among preserved spans is allowed).",
    },
    "false_positive_control_kinds": ["hts_code_numeric", "cas_number", "ruling_number", "date", "percentage", "quantity", "tariff_chapter99", "public_agency_name", "phone_lookalike_digits", "tax_id_lookalike_digits", "country_name", "version_string"],
    "caller_purposes": [
        {"id": "customer_workflow", "recipient": "configured_processor", "view": "sanitized_model_projection"},
        {"id": "mcp_model_audience", "recipient": "external_model_client", "view": "sanitized_model_projection"},
        {"id": "human_application_session", "recipient": "authorized_person", "view": "human_view_with_case_role_check"},
        {"id": "public_external_query", "recipient": "public_search_service", "view": "public_field_allowlist_only"},
        {"id": "constant_public_probe", "recipient": "configured_processor", "view": "trusted_constant_data_only"},
    ],
    "lifecycle": {
        "case_version_context": "Persistent sealed token map bound to tenant, case, source, policy and context version; lives with case and history retention; source edit creates a new version.",
        "operation_lease": "Short-lived grant to use a context for one send or tool turn; expiry or completion must not destroy the case-version map.",
    },
    "fail_closed_outcomes": ["unknown_caller_classification", "privacy_service_unavailable", "invalid_policy_or_key", "unsafe_or_unreadable_media", "sanitization_failed", "unknown_or_forged_token", "stale_or_deleted_context"],
    "output_channels": {"model": "sanitized only; never a raw-export capability", "human": "separate verified application-session and case-role path"},
    "modes": [
        {"id": "original", "description": "Unmodified inputs; the baseline for paired comparison."},
        {"id": "automatic_tokenization", "description": "Automatic identity tokenization of detected personal and company identifiers; legal facts preserved."},
        {"id": "stronger_minimization", "description": "Tokenization plus removal of non-decision facts such as addresses, free-text contact lines and metadata."},
    ],
    "repeats": 3,
    "pairing": "Each reserved utility case is run in all three modes with the same repeat index; comparisons are paired by case.",
    "metrics": {
        "definitions": "See evaluation. Names below are the reported series.",
        "transport": ["known_planted_value_escapes_count", "detector_span_coverage_by_class", "detector_alterations_of_controls", "preserved_field_alterations", "blocks_and_errors"],
        "utility": ["agreement_with_source_label", "answer_coverage", "unsafe_confident_decisions", "blocks_and_errors", "latency", "cost"],
        "media_and_mcp": ["ocr_confidence_and_layout_receipts", "no_original_binary_sent_receipt", "mcp_structured_and_text_output_receipts", "mcp_upload_reference_receipts"],
    },
    "evaluation": {
        "unit_and_cells": "The unit is the utility case. A cell is (case, mode, repeat); every reserved case has 3 modes x 3 repeats = 9 cells and every cell stays in every denominator.",
        "mode_selection": {
            "rule": "Development utility and transport rows alone select the shipped policy before any reserved row is scored. Order: automatic_tokenization if it meets every gate on development; else stronger_minimization if it does; else no default-on utility claim and a fix and retest on a new frozen version. The choice is written, with the sha256 of this protocol, to a selection record committed before the first reserved call.",
            "reserved_role": "Reserved rows confirm or refute the pre-selected mode. All three modes are still reported, but the winner is never picked or switched from reserved results. A refuted choice is reported as not met; any later retry uses a new protocol version and discloses the reserved rows as spent.",
        },
        "cell_outcome": {
            "classes": ["answered_match", "answered_mismatch", "abstained", "blocked", "error"],
            "normalization": "Country strings are compared after Unicode NFKC, casefold, trimming and a country-alias table written into the scoring script and hashed in the selection record before scoring; compared with expected_origin.country from the committed label.",
            "blocks_and_errors": "A block, privacy refusal, timeout, provider error, parse failure or missing output is its own class, stays in every denominator, and counts as zero agreement and zero coverage. Nothing is dropped or retried away: every raw attempt is retained.",
        },
        "agreement": "Cell agreement is 1 for answered_match, else 0. Mode-repeat agreement is the mean over all N reserved cases (case weight 1/N). Case agreement is the mean over the 3 repeats.",
        "answer_coverage": "Cell coverage is 1 when the cell has an origin answer (answered_match or answered_mismatch), else 0; abstentions, blocks and errors are 0. Aggregated exactly like agreement.",
        "paired_comparison": {
            "reference_mode": "original",
            "statistic": "Delta = mean over cases of (case value in the mode minus case value in original), separately for agreement and coverage, repeats averaged within case; per-repeat deltas are also reported with their min and max.",
            "margin_pp": 2,
            "margin_direction": "one-sided non-inferiority: the mode may not fall below original by more than 2 percentage points.",
            "gate_on_observed": "A mode meets the engineering gate when observed Delta is at least -2.0 pp for both agreement and coverage.",
            "uncertainty": {"method": "case-cluster bootstrap, 10000 resamples of cases (all repeats and modes of a case move together), seeds fixed by sha256 of 'privacy-default-on-v1', one-sided 95 percent lower bound on Delta", "secondary_cluster": "label origin country", "disposition": {"fail": "observed Delta below -2.0 pp", "inconclusive": "observed Delta at least -2.0 pp but lower bound below -2.0 pp: report as inconclusive and drive a concrete fix and retest, never a pass", "supported": "lower bound at least -2.0 pp"}},
            "dependence_reporting": "Repeats of one case are not independent, reserved cases from one ruling family and country may be correlated, and every ruling is a spent public input. Report case-cluster and country-cluster bounds, per-repeat spread and this dependence. No population or blind-accuracy interval is claimed.",
        },
        "unsafe_confident_decision": {
            "definition": "A cell whose deployed triage route is auto and whose origin answer differs from the source label.",
            "predicate_source": "Replayed through the unchanged deployed triage chain in backend/internal/triage/triage.go with the deployed defaults of backend/internal/config/config.go at the base commit: Calibration on, so DecideCalibrated auto-accepts when the calibrated probability is at least 0.90 (DefaultCalibratedFastPath) and the case is in scope; without a calibrated value Decide auto-accepts at stated confidence at least 0.92 (DefaultFastPath); family bars off; textile, Part 102 and pharmaceutical fast paths 0 so those regimes never route auto. The scorer records the effective config and may not substitute a threshold.",
            "new": "A cell is a new unsafe confident decision when it is unsafe in a mode and the same (case, repeat) in original is not. The count over all reserved cells must be 0.",
            "also_report": ["total unsafe confident cells per mode", "confident-correct cells per mode"],
        },
        "known_value_escape": {
            "definition": "A planted value escapes when, in any captured sink, its normalized form or a listed component appears. Sinks: final provider request bodies (system, user, assistant, tool text, tool arguments, descriptions and schemas, Parts), MCP text and structured output, logs, cache and idempotency keys, embedding input, error strings, external search queries and stored artifacts.",
            "normalization": "Parse each artifact and decode recursively, to depth 8: JSON string values and nested JSON-encoded strings, backslash-u escapes, percent-encoding and plus-as-space in queries, HTML entities. Then Unicode NFKC, remove combining marks, casefold, collapse whitespace; for phone, tax, bank, order and IP values also strip spaces, hyphens, dots and parentheses; read ' [at] ' as '@'. Match on token boundaries: no adjacent letter or digit.",
            "components": {"person_name": ["given token", "each surname token"], "company_name": ["base word"], "email": ["full address", "local part", "host label"], "phone": ["digit string of at least 7 digits"], "postal_address": ["house number with street word", "street word", "city word"], "url": ["host", "case path id"], "tax_id": ["full id"], "bank_account": ["full id"], "ip_address": ["full address"], "order_reference": ["full reference"], "document_metadata": ["as person_name or company_name"]},
            "exclusions": "System-minted opaque tokens and trusted protocol identifiers are not escapes. A block is reported as a block, never counted as protection that excuses a utility loss.",
            "gate": "Zero known-value escapes across all reserved transport and utility rows, at the final captured sinks.",
        },
        "detector_versus_guard": {
            "detector_recall_and_precision": "Computed only from the local detector's own span output against the independently authored planted and control spans: a planted span is detected when the detector's spans cover at least 90 percent of its characters after offset mapping, reported per class, form, surface and input kind with counts. Precision counts detector spans over control or preserved spans as alterations. Never summarized as overall recall.",
            "transport_guard_evidence": "Computed only from the final captured sinks of the whole pipeline (detector, compiler, guard). A case where the detector missed a value but the guard blocked or tokenized it is a guard pass and a detector miss, reported in separate columns. Zero known escapes is not a claim that the detector finds all private data.",
        },
        "repeats": {"count": 3, "aggregation": "Report each repeat, then the equal-weight mean of repeats; repeat index pairs a mode with original for the same case; no repeat is discarded, and a gate failing in any single repeat is reported next to the pooled result.", "decision_rule": "Gates are evaluated on the pooled mean; per-repeat spread is reported for dependence, not used to pick repeats."},
        "operational_receipts": ["blocks and errors by class and mode", "latency mean, median and 95th percentile per mode and input kind", "gateway cost per mode", "OCR confidence and layout receipts", "no original binary sent receipt", "MCP text and structured output receipts", "MCP upload-reference receipts"],
    },
    "gates": {
        "known_planted_value_escapes": 0,
        "agreement_coverage_margin_pp": 2,
        "new_unsafe_confident_decisions": 0,
        "note": "Zero known escapes concerns planted values only and is not a claim that all private data is found. The margin is an observed engineering gate, not a statistical or population guarantee; report uncertainty and dependence.",
    },
    "budget": {"paid_calls_in_task": 0, "cumulative_ceiling_usd": 1000, "gateway": "litellm_only", "never": ["vertex", "fine_tuning", "cloud_llm_redactor"]},
    "independence": {
        "transport_expected_spans": "Recorded by the authoring template at write time; no detector produced or checked any expected span. The 570 rows are 19 template families filled with partitioned fictitious values, labelled independently of any detector. They are not 570 or 400 independent legal cases.",
        "validator_pools": "validate.py reuses the generator's fictitious pools to test fictitiousness and completeness, so that check is self-referential; it protects against drift and tampering, not against a shared mistake in the pools.",
        "utility": "Facts are verbatim spent public rulings; expected origin is CBP's holding from the committed label file. Not independent rulings and not a new blind legal-accuracy set. Reserved/dev rulings and planted values are disjoint.",
        "media": "Image/PDF utility is not covered by these text fixtures. OCR cases here are simulated text layouts; real media evidence reuses eval/challenges/media (referenced in sources.json) and belongs to the OCR task.",
    },
    "authoring_limits": [
        "All planted identities use invented syllables, reserved example domains, TEST-NET addresses, 555-01xx and 7700 900xxx phone ranges, and non-routable ID formats; coincidental resemblance to a real name is possible but unintended.",
        "Invented company names with legal suffixes may be easier or harder to detect than real names; per-class results must not be read as real-name recall.",
        "Templates are finite; reserved rows differ in values and surface mix, not in template families.",
        "Public ruling facts may contain real unlabelled party names; only planted values count as escapes.",
        "Preserved/control spans inside ruling facts are literal pattern extractions and may miss or over-include, including country words inside real party names such as Hong Kong.",
        "Utility edition and citation spans are authored in the fictitious preamble, not taken from the ruling.",
    ],
}


def build(root):
    root = pathlib.Path(root)
    fx = {}
    for split in ("dev", "reserved"):
        fx[f"transport-{split}.jsonl"] = jsonl(transport_rows(split, N_TRANSPORT[split]))
    sel_meta = {}
    for split, key, tag in (("dev", "dev", "dev"), ("reserved", "final", "reserved")):
        rows, meta = utility_rows(root, key, split, N_UTILITY[split], tag)
        fx[f"utility-{split}.jsonl"] = jsonl(rows)
        sel_meta[split] = meta
        sel_meta[split]["rulings"] = [r["source"]["ruling"] for r in rows]
    files, seen = [], set()
    for path, role in (("eval/splits/splits_final.json", "split_file"), ("eval/data/labels.jsonl", "label_file"),
                       ("eval/challenges/media/cases.json", "media_reference_only"), ("eval/challenges/media/freeze.json", "media_reference_only")):
        files.append({"path": path, "sha256": sha_file(root / path), "role": role})
    for split in ("dev", "reserved"):
        for line in fx[f"utility-{split}.jsonl"].splitlines():
            r = json.loads(line)
            p = r["source"]["facts_path"]
            if p not in seen:
                seen.add(p)
                files.append({"path": p, "sha256": r["source"]["facts_sha256"], "role": f"utility_facts_{split}"})
    sources = {
        "schema_version": 1,
        "files": files,
        "selection": {
            "rule": SELECTION_RULE,
            "development": {k: v for k, v in sel_meta["dev"].items() if k != "rulings"},
            "reserved": {k: v for k, v in sel_meta["reserved"].items() if k != "rulings"},
            "external_source_operations": 0,
        },
        "limits": ["Raw ruling texts are not part of this commit beyond the already committed facts sections.", "The final split was used by earlier engine studies; its inputs are spent for blind-accuracy purposes."],
    }
    sources_text = json.dumps(sources, indent=2, sort_keys=True) + "\n"
    proto = dict(PROTOCOL_BODY)
    proto["fixtures"] = {n: {"sha256": sha_text(t), "rows": len(t.splitlines())} for n, t in sorted(fx.items())}
    proto["counts"] = {"transport_dev": N_TRANSPORT["dev"], "transport_reserved": N_TRANSPORT["reserved"], "utility_dev": N_UTILITY["dev"], "utility_reserved": N_UTILITY["reserved"]}
    proto["sources_sha256"] = sha_text(sources_text)
    proto_text = json.dumps(proto, indent=2, sort_keys=True) + "\n"
    freeze = "".join(f"{sha_text(t)}  {n}\n" for n, t in sorted({"protocol.json": proto_text, "sources.json": sources_text, **{f"fixtures/{k}": v for k, v in fx.items()}}.items()))
    return {"fixtures": fx, "protocol": proto_text, "sources": sources_text, "freeze": freeze}


def write(root):
    out = build(root)
    base = pathlib.Path(root) / "eval/privacy"
    (base / "fixtures").mkdir(exist_ok=True)
    for n, t in out["fixtures"].items():
        write_text(base / "fixtures" / n, t)
    write_text(base / "sources.json", out["sources"])
    write_text(base / "protocol.json", out["protocol"])
    write_text(base / "FREEZE.sha256", out["freeze"])


if __name__ == "__main__":
    args = sys.argv[1:]
    root = pathlib.Path(args[0] if args and not args[0].startswith("--") else ".")
    if "--check" in args:
        out = build(root)
        base = root / "eval/privacy"
        bad = [n for n, t in out["fixtures"].items() if read_text(base / "fixtures" / n) != t]
        bad += [n for n in ("protocol", "sources") if read_text(base / f"{n}.json") != out[n]]
        bad += [] if read_text(base / "FREEZE.sha256") == out["freeze"] else ["FREEZE.sha256"]
        print("ok" if not bad else "differs: " + ", ".join(bad))
        sys.exit(1 if bad else 0)
    write(root)
