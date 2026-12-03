"""Compare verifier runs against Argon case by case (D983)."""
import json, statistics, sys
from pathlib import Path

HERE = Path(__file__).parent
MODELS = ["gemini-4-argon", "gemini-4-neon", "gemini-3.8-flash", "gemini-4-neon-capped", "gemini-4-hydrogen", "gemini-4-argon-low"]


def load(m):
    name = "gemini-4-neon-dev-capped" if m == "gemini-4-neon-capped" else f"{m}-dev"
    return {r["id"]: r for r in map(json.loads, (HERE / f"{name}.jsonl").read_text().splitlines())}


def pct(xs, q):
    xs = sorted(xs)
    if not xs:
        return None
    k = (len(xs) - 1) * q
    lo = int(k)
    hi = min(lo + 1, len(xs) - 1)
    return xs[lo] + (xs[hi] - xs[lo]) * (k - lo)


def main():
    runs = {m: load(m) for m in MODELS if (HERE / ("gemini-4-neon-dev-capped.jsonl" if m == "gemini-4-neon-capped" else f"{m}-dev.jsonl")).exists()}
    ref = runs["gemini-4-argon"]
    out = {}
    for m, rows in runs.items():
        ids = sorted(ref)
        ok = [i for i in ids if i in rows and not rows[i].get("error") and not ref[i].get("error")]
        lat = [r["latency_ms"] / 1000 for r in rows.values() if not r.get("error")]
        summ = json.loads((HERE / ("gemini-4-neon-dev-capped-summary.json" if m == "gemini-4-neon-capped" else f"{m}-dev-summary.json")).read_text())
        res = {
            "cases": len(rows),
            "failed": sum(1 for r in rows.values() if r.get("error")),
            "failed_by_kind": {k: sum(1 for r in rows.values() if r.get("error") == k) for k in sorted({r["error"] for r in rows.values() if r.get("error")})},
            "cost_usd": round(sum(r.get("cost_usd", 0) for r in rows.values()), 4),
            "cost_per_answered_case": round(sum(r.get("cost_usd", 0) for r in rows.values()) / max(1, sum(1 for r in rows.values() if not r.get("error"))), 4),
            "zero_cost_rows": sum(1 for r in rows.values() if not r.get("cost_usd")),
            "model_calls_per_case": round(sum(r.get("model_calls", 0) for r in rows.values()) / max(1, len(rows)), 2),
            "output_tokens_per_case": round(sum(r.get("output_tokens", 0) for r in rows.values()) / len(rows)) if any("output_tokens" in r for r in rows.values()) else None,
            "input_tokens_per_case": round(sum(r.get("input_tokens", 0) for r in rows.values()) / len(rows)) if any("input_tokens" in r for r in rows.values()) else None,
            "p50_s": round(pct(lat, 0.5), 1),
            "p95_s": round(pct(lat, 0.95), 1),
            "shown": sum(1 for r in rows.values() if r.get("shown")),
            "matched_expected": summ["metrics"]["matched"],
        }
        if m != "gemini-4-argon":
            agree_sup = sum(1 for i in ok if rows[i]["changes_origin"] == ref[i]["changes_origin"])
            agree_bar = sum(1 for i in ok if rows[i].get("shown", False) == ref[i].get("shown", False))
            flips = [i for i in ok if rows[i].get("shown") and not ref[i].get("shown")]
            lost = [i for i in ok if ref[i].get("shown") and not rows[i].get("shown")]
            n = len(ids)
            res.update({
                "agree_supported": f"{agree_sup}/{n}", "agree_supported_pct": round(100 * agree_sup / n, 1),
                "agree_plan_bar": f"{agree_bar}/{n}", "agree_plan_bar_pct": round(100 * agree_bar / n, 1),
                "flips_not_shown_to_shown": flips,
                "answered_both": len(ok),
                "agree_supported_answered": f"{sum(1 for i in ok if rows[i]['changes_origin'] == ref[i]['changes_origin'])}/{len(ok)}",
                "agree_plan_bar_answered": f"{sum(1 for i in ok if rows[i].get('shown', False) == ref[i].get('shown', False))}/{len(ok)}", "shown_by_argon_not_candidate": lost,
                "disagree_supported": [i for i in ids if i not in ok or rows[i]["changes_origin"] != ref[i]["changes_origin"]],
            })
        out[m] = res
    json.dump(out, sys.stdout, indent=2)
    print()


if __name__ == "__main__":
    main()
