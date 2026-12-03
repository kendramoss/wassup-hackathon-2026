"use client";

// One answer per country for a product checked for several countries (#945,
// #932 direction R1 "stacked"). /business/answers?ids=a,b,c lists the cases
// the check made, in the order they were ticked (the United States first);
// &failed=ca,mx names countries whose check did not finish.
import { canPlan, hasPlanTemplate } from "@/lib/families";
import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { useEffect, useState } from "react";
import { peek, put } from "@/lib/page-cache";
import { api, type CaseResponse } from "@/lib/api/client";
import { isSigninRequired } from "@/lib/roles";
import { BusinessBar } from "./business-bar";
import { marketName } from "./business-check";
import "./business.css";

type Row = { id: string; c: CaseResponse | null; failed: boolean };

// The likely country in a few words, or a status naming the next step when
// the engine asks for more (needs_info) or gave no country (#1340: a status,
// not "Not sure", so a row of rules checks does not read as doubt). A country the engine is not sure
// enough of to accept on its own (needs_review) is shown, in amber, with a
// note that a broker should check it (#1184).
function codesMissing(c: CaseResponse): boolean {
  return !c.product?.hts?.trim() || !(c.product.components?.length) || c.product.components.some((p) => !p.hts?.trim());
}

function verdict(c: CaseResponse): { stamp: string; tone: "sure" | "check" | "unsure"; note: string } {
  const o = c.prediction?.origin_country?.trim();
  const us = c.jurisdiction === "us";
  if (!o || c.triage?.route === "needs_info")
    return us
      ? { stamp: "ANSWERS NEEDED", tone: "unsure", note: "Answer a few questions about the parts to get the answer." }
      : codesMissing(c)
        ? { stamp: "CODES NEEDED", tone: "unsure", note: "Add the tariff codes (HS codes) of the parts to get the answer." }
        : {
            stamp: "BROKER REVIEW",
            tone: "unsure",
            note: c.jurisdiction === "eu" && /no (?:list )?rule for this good|no product rule/i.test(c.prediction?.reasoning ?? "")
              ? "The EU has no product rule for this. A customs broker decides where the last main step happens."
              : "The rules are checked. A customs broker confirms the final answer.",
          };
  const stamp = us ? `MADE IN ${o.toUpperCase()}` : o.toUpperCase();
  if (c.triage?.route === "needs_review")
    return { stamp, tone: "check", note: "Likely “made in” country. A customs broker confirms it." };
  return { stamp, tone: "sure", note: "Likely “made in” country" };
}

// The decisions the answer cites, not the ones the search read (#1250): the
// search always reads 5, and the answer may use fewer, or none.
function basis(c: CaseResponse): string {
  if (c.jurisdiction === "us") {
    const cited = c.prediction?.cited_rulings;
    const n = cited ? cited.length : (c.precedents_detail?.length ?? c.prediction?.precedents?.length ?? 0);
    if (n > 0) return `Based on ${n} past Customs decision${n === 1 ? "" : "s"} on similar products.`;
    return cited ? "No close past Customs decision was found. Based on the U.S. origin rules." : "Based on the U.S. origin rules.";
  }
  if (c.jurisdiction_detail && !c.jurisdiction_detail.supported)
    return "This country is not checked yet.";
  return `Checked against the written origin rules of ${c.jurisdiction_detail?.name ?? marketName(c.jurisdiction ?? "")}.`;
}

export function BusinessAnswers() {
  const params = useSearchParams();
  const ids = [...new Set((params.get("ids") ?? "").split(",").filter(Boolean))].slice(0, 10);
  const failed = [...new Set((params.get("failed") ?? "").split(",").filter(Boolean))];
  // Step 1 filled blank tariff codes with suggestions (#1335).
  const codesSuggested = params.get("codes") === "suggested";
  // Why a country did not finish (#1268): too many checks at once (429) or
  // a dropped connection. Anything else keeps the general line.
  const busy = new Set((params.get("busy") ?? "").split(","));
  const dropped = new Set((params.get("dropped") ?? "").split(","));
  const failedWhy = (code: string) =>
    busy.has(code)
      ? "Too many checks at once. Try again in a minute. Your parts are kept."
      : dropped.has(code)
        ? "The connection dropped before this answer came back. Your parts are kept: check this country again."
        : "This check did not finish. Your parts are kept: check this country again.";
  const key = ids.join(",");
  // #1182: the check hands over the cases it just made, so the answers
  // show at once; the saved cases are still read and replace them.
  const [rows, setRows] = useState<Row[]>(() => ids.map((id) => ({ id, c: peek<CaseResponse>(`case:${id}`) ?? null, failed: false })));
  const [signIn, setSignIn] = useState(false);

  useEffect(() => {
    let live = true;
    const current = key.split(",").filter(Boolean);
    const settle = (id: string, c: CaseResponse | null, failed: boolean) => {
      if (!live) return;
      setRows((before) => current.map((key) => key === id
        ? { id, c, failed }
        : before.find((row) => row.id === key) ?? { id: key, c: peek<CaseResponse>(`case:${key}`) ?? null, failed: false }));
    };
    current.forEach((id) => {
      api.getCase(id).then((c) => {
        put(`case:${id}`, c);
        settle(id, c, false);
      }, (error) => {
        if (!live) return;
        const kept = peek<CaseResponse>(`case:${id}`) ?? null;
        if (!kept && isSigninRequired(error)) setSignIn(true);
        settle(id, kept, !kept);
      });
    });
    return () => {
      live = false;
    };
  }, [key]);

  const first = rows?.find((r) => r.c)?.c;
  const name = first?.display_name || first?.product?.name || "Your product";
  const parts = first?.product?.components ?? [];
  const made = [...new Set(parts.map((p) => p.made_in))];
  const count = ids.length + failed.length;

  return (
    <div className="biz">
      <BusinessBar />
      <main id="main" className="biz-check">
        <div className="biz-answers">
          <div className="biz-answers-head">
            <div>
              <p className="biz-eyebrow biz-eyebrow-name">
                {name}
                {made.length > 0 && ` · parts from ${made.join(", ")}`}
              </p>
              <h1>
                {count > 1
                  ? `Your answers for ${count} countries`
                  : "Your answer"}
              </h1>
            </div>
            <span className="biz-help">
              A likely answer, not an official ruling.
            </span>
          </div>

          {ids.length === 0 && (
            <p className="biz-problem">
              No answers to show.{" "}
              <Link href="/business/check" className="biz-link">
                Check a product
              </Link>
              .
            </p>
          )}
          {signIn && (
            <p className="biz-problem">
              Sign in with Google to see these answers. The button is at the top
              right.
            </p>
          )}

          {rows && (
            <div className="biz-answers-list">
              {rows.filter((r) => ids.includes(r.id)).map(({ id, c, failed: readFailed }, i) => {
                if (!c && !readFailed) return (
                  <section key={id} className="biz-band biz-skel" aria-busy="true" aria-label={`Loading answer ${i + 1}`}>
                    <span className="sk" style={{ width: 140, height: 18 }} />
                    <span className="sk stamp" />
                    <span className="sk" style={{ width: "90%", height: 12 }} />
                    <span />
                  </section>
                );
                if (!c)
                  return (
                    <section key={id} className="biz-band">
                      <div>
                        <b>Answer {i + 1}</b>
                      </div>
                      <span />
                      <p>This answer did not load. Try again in a moment.</p>
                      <span />
                    </section>
                  );
                const v = verdict(c);
                const us = c.jurisdiction === "us";
                return (
                  <section
                    key={id}
                    className={us ? "biz-band main" : "biz-band"}
                    aria-labelledby={`a-${id}`}
                  >
                    <div>
                      <b id={`a-${id}`}>
                        {c.jurisdiction_detail?.name ??
                          marketName(c.jurisdiction ?? "")}
                      </b>
                      <span className="biz-help">
                        {us ? "Full check" : "Rules check"}
                      </span>
                    </div>
                    <div className="biz-band-stamp">
                      <span
                        className={v.tone === "sure" ? "biz-stamp red" : "biz-stamp amber"}
                      >
                        {v.stamp}
                      </span>
                      <span className="biz-help">{v.note}</span>
                    </div>
                    <p>
                      {basis(c)}
                      {us && canPlan(c) ? " The changes open in the detailed view." : ""}
                      {!us && codesSuggested ? " We filled in some tariff codes for you. A customs broker confirms them." : ""}
                    </p>
                    {us && canPlan(c) ? (
                      <Link
                        href={`/cases/${encodeURIComponent(id)}/plan`}
                        className="biz-btn ink biz-band-go"
                      >
                        See changes that could lower the tax
                      </Link>
                    ) : (
                      <span className="biz-band-go">
                        <Link
                          href={
                            v.tone === "unsure" && !us && codesMissing(c) && c.jurisdiction
                              ? `/business/check?only=${encodeURIComponent(c.jurisdiction)}&codes=1`
                              : `/cases/${encodeURIComponent(id)}/origin`
                          }
                          className="biz-link"
                        >
                          {v.tone !== "unsure" ? "Why this answer" : us ? "Answer the questions" : codesMissing(c) ? "Add the codes" : "What the broker checks"}
                        </Link>
                        {us && (
                          <span className="biz-help">
                            {/* #1178: no product type, no plan: say so here, not on a dead-end page. */}
                            To see changes that lower the tax, check the product in the{" "}
                            <Link href="/cases/new?via=business" className="biz-link">full form</Link>{" "}
                            {hasPlanTemplate(c) ? "and say which production step each part belongs to." : "and pick its product type."}
                          </span>
                        )}
                      </span>
                    )}
                  </section>
                );
              })}
              {failed.map((code) => (
                <section key={code} className="biz-band">
                  <div>
                    <b>{marketName(code)}</b>
                  </div>
                  <span />
                  <p>{failedWhy(code)}</p>
                  <Link href={`/business/check?only=${encodeURIComponent(code)}`} className="biz-link biz-band-go">
                    Check again
                  </Link>
                </section>
              ))}
              {failed.length > 1 && (
                <div className="biz-answers-retry">
                  <Link href={`/business/check?only=${encodeURIComponent(failed.join(","))}`} className="biz-btn soft">
                    Check the {failed.length} that did not finish again
                  </Link>
                </div>
              )}
            </div>
          )}

          <div className="biz-answers-foot">
            <Link href="/business/check?fresh=1" className="biz-btn soft">
              + Check the same parts for another country
            </Link>
          </div>
        </div>
      </main>
    </div>
  );
}
