"""Promote frozen rulings into the production precedent pool (#943).

Usage:
  python3 -I -B eval/rescore/promote_pool.py <repo> --month YYYY-MM [--date D] [--commit SHA]
  python3 -I -B eval/rescore/promote_pool.py <repo> --before YYYY-MM  (every earlier frozen month)
  python3 -I -B eval/rescore/promote_pool.py <repo> --final2          (the 28 Sep-13 Nov 2026 window)

Adds a frozen month's labelled rulings (eval/rescore/<month>/labels.jsonl) and
their facts to the pool the server loads: backend/data/labels.jsonl, the Part
102 labels file and backend/data/facts. The frozen eval/data labels, which the
published results and studies pin by hash, are not touched. The Part 102
rulings are the month's labels_usmca.jsonl (written at freeze time by
`corpus final2-label -usmca-out`, from the raw text); a month without that file
adds none to the Part 102 pool. Nothing is removed. Running again changes
nothing: each promotion is recorded in eval/rescore/promoted.json (name, date,
source commit, ruling ids), so the earlier pool is the committed one minus those
ids. eval/SHA256SUMS pins the manifest. No model calls, no network.
"""
import datetime, hashlib, json, os, shutil, subprocess, sys

MANIFEST = "eval/rescore/promoted.json"
SUMS = "eval/SHA256SUMS"
LABELS = "backend/data/labels.jsonl"
USMCA = "backend/data/labels_usmca.jsonl"
FACTS = "backend/data/facts"
PINNED = {"rescore/promoted.json": MANIFEST}


def lines(path):
    if not os.path.exists(path):
        return []
    with open(path, encoding="utf-8") as f:
        return [l.rstrip("\n") for l in f if l.strip()]


def ids_of(rows):
    return [json.loads(l)["ruling"] for l in rows]


def append(path, rows):
    if not rows:
        return
    with open(path, "rb") as f:
        data = f.read()
    with open(path, "ab") as f:
        if data and not data.endswith(b"\n"):
            f.write(b"\n")
        f.write(("\n".join(rows) + "\n").encode("utf-8"))


def load_manifest(repo):
    p = os.path.join(repo, MANIFEST)
    if os.path.exists(p):
        with open(p, encoding="utf-8") as f:
            return json.load(f)
    return {"promotions": []}


def has_facts(path):
    return os.path.exists(path) and os.path.getsize(path) > 1


def promote(repo, name, labels_path, usmca_path, facts_dir, date, commit):
    """Promote one source. Returns the manifest entry, or None when already done."""
    man = load_manifest(repo)
    if any(p["name"] == name for p in man["promotions"]):
        return None
    labels = lines(os.path.join(repo, labels_path))
    usmca = lines(os.path.join(repo, usmca_path)) if usmca_path else []
    pool = set(ids_of(lines(os.path.join(repo, LABELS))))
    upool = set(ids_of(lines(os.path.join(repo, USMCA))))
    fdir = os.path.join(repo, facts_dir)
    add, uadd, no_facts, copy = [], [], [], set()
    for row in labels:
        i = json.loads(row)["ruling"]
        if i in pool:
            continue
        if not has_facts(os.path.join(fdir, i + ".txt")):
            no_facts.append(i)
            continue
        add.append(row)
        pool.add(i)
        copy.add(i)
    for row in usmca:
        i = json.loads(row)["ruling"]
        if i in upool or not has_facts(os.path.join(fdir, i + ".txt")):
            continue
        uadd.append(row)
        upool.add(i)
        copy.add(i)
    append(os.path.join(repo, LABELS), add)
    append(os.path.join(repo, USMCA), uadd)
    os.makedirs(os.path.join(repo, FACTS), exist_ok=True)
    for i in sorted(copy):
        dst = os.path.join(repo, FACTS, i + ".txt")
        if not os.path.exists(dst):
            shutil.copyfile(os.path.join(fdir, i + ".txt"), dst)
    dates = sorted(json.loads(r)["date"] for r in add)
    entry = {"name": name, "promoted_on": date, "source_commit": commit,
             "date_min": dates[0] if dates else None, "date_max": dates[-1] if dates else None,
             "rulings": ids_of(add), "usmca": ids_of(uadd), "without_facts": no_facts}
    man["promotions"].append(entry)
    with open(os.path.join(repo, MANIFEST), "w", encoding="utf-8") as f:
        json.dump(man, f, indent=1)
        f.write("\n")
    update_sums(repo)
    return entry


def update_sums(repo):
    p = os.path.join(repo, SUMS)
    with open(p, encoding="utf-8", newline="") as f:
        out = f.read().split("\n")
    seen = set()
    for n, l in enumerate(out):
        parts = l.split("  ", 1)
        if len(parts) == 2 and parts[1] in PINNED:
            out[n] = digest(os.path.join(repo, PINNED[parts[1]])) + "  " + parts[1]
            seen.add(parts[1])
    if out and out[-1] == "":
        out.pop()
    for k, rel in PINNED.items():
        if k not in seen:
            out.append(digest(os.path.join(repo, rel)) + "  " + k)
    with open(p, "w", encoding="utf-8", newline="") as f:
        f.write("\n".join(out) + "\n")


def digest(path):
    with open(path, "rb") as f:
        return hashlib.sha256(f.read()).hexdigest()


def promote_month(repo, month, date, commit):
    d = f"eval/rescore/{month}"
    usmca = f"{d}/labels_usmca.jsonl"
    return promote(repo, month, f"{d}/labels.jsonl", usmca if os.path.exists(os.path.join(repo, usmca)) else None,
                   f"{d}/facts", date, commit)


def frozen_months(repo):
    base = os.path.join(repo, "eval/rescore")
    return sorted(m for m in os.listdir(base) if os.path.exists(os.path.join(base, m, "splits.json"))
                  and os.path.exists(os.path.join(base, m, "labels.jsonl")))


def promote_final2(repo, date, commit):
    return promote(repo, "final2", "eval/data/labels_final2.jsonl", "eval/data/labels_usmca_final2.jsonl",
                   "eval/data/facts_final2", date, commit)


def head(repo):
    try:
        return subprocess.run(["git", "-C", repo, "rev-parse", "HEAD"], capture_output=True, text=True, check=True).stdout.strip()
    except (OSError, subprocess.CalledProcessError):
        return "unknown"


def arg(name):
    return sys.argv[sys.argv.index(name) + 1] if name in sys.argv else None


def main():
    if len(sys.argv) < 3:
        sys.exit(__doc__)
    repo = sys.argv[1]
    date = arg("--date") or datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%d")
    commit = arg("--commit") or head(repo)
    done = []
    if "--final2" in sys.argv:
        done.append(promote_final2(repo, date, commit))
    if arg("--month"):
        done.append(promote_month(repo, arg("--month"), date, commit))
    if arg("--before"):
        for m in frozen_months(repo):
            if m < arg("--before"):
                done.append(promote_month(repo, m, date, commit))
    done = [e for e in done if e]
    for e in done:
        print(f"promoted {e['name']}: {len(e['rulings'])} rulings ({len(e['usmca'])} Part 102), "
              f"{e['date_min']}..{e['date_max']}, {len(e['without_facts'])} without facts")
    if not done:
        print("nothing to promote")


if __name__ == "__main__":
    main()
