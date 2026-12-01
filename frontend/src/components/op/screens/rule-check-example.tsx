"use client";

// A recorded, read-only example of the per-part HTS suggestions (D380) and
// the 19 CFR 102.20 rule check (D363), for the judge's tour (judge panel
// round 8, N11): the pinned demo case has no part codes, so its pages show
// neither. The data is one development ruling from the committed D382 run,
// rebuilt with the real rule check by `go run ./cmd/tariffshift
// parts-example -check` (in make reproduce). No request is made.
import type { CaseResponse, PartHtsCandidate } from "@/lib/api/client";
import { copy } from "@/lib/copy";
import ex from "@/lib/rule-check-example.json";
import { Main } from "../chrome";
import { ExampleTour } from "../example-tour";
import { RuleCheckPanel, headline } from "../rule-check";
import { Chip, Country, Fold, RulingLink } from "../ui";

type RuleCheck = NonNullable<CaseResponse["rule_check"]>;

const E = copy.ruleCheckExample;
const P = copy.partsHts;
const repo = copy.landing.repo;

// The recorded result, in the shape the case API sends, so the panel is the
// same one a case shows.
function asCase(result: RuleCheck["result"], robustness?: RuleCheck["robustness"]): CaseResponse {
  const rc: RuleCheck = { rules: "19 CFR 102.20", applies: "part102", country: ex.country, country_from: "final assembly plant", review: false, note: "", result, robustness };
  return { id: "", rule_check: rc } as CaseResponse;
}


export function RuleCheckExample() {
  const before = ex.before as RuleCheck["result"];
  const after = ex.after as RuleCheck["result"];
  const beforeRc = asCase(before).rule_check!;
  const open = (before.materials ?? []).filter((m) => m.status === "missing_hts").map((m) => m.name);
  const afterOrigin = after.status === "decided" ? after.origin : undefined;
  // Canvas 18 (1 Dec): the answer first, as three result cards; the product
  // as a table; the rest folds, mostly Technical.
  return (
    <Main className="flex max-w-[1100px] flex-col gap-7">
      <div className="flex flex-col gap-2.5">
        <p className="eyebrow">Recorded example · no model call</p>
        <h1 className="text-[34px] font-medium leading-tight tracking-[-0.03em] sm:text-[40px]">{E.title}</h1>
        <p className="read max-w-[760px] text-lg text-body">{E.lede}</p>
        <ExampleTour at="/technical/examples/rule-check" />
      </div>

      <div className="grid gap-4 md:grid-cols-3">
        <section aria-labelledby="ex-before" className="biz-card flex flex-col gap-2 p-6">
          <h2 id="ex-before" className="text-sm text-dim">
            Only the codes the ruling states
          </h2>
          <p className="text-[22px] font-medium tracking-[-0.02em]">{open.length ? "Can’t run yet" : headline(beforeRc).text}</p>
          <p className="text-sm text-body">{open.length ? `No code in the ruling for: ${open.join(", ")}` : null}</p>
        </section>
        <section aria-labelledby="ex-after" className="biz-card flex flex-col gap-2 p-6">
          <h2 id="ex-after" className="text-sm text-dim">
            With suggested part codes
          </h2>
          <p className="text-[22px] font-medium tracking-[-0.02em]">{afterOrigin ? <Country name={afterOrigin} /> : headline(asCase(after).rule_check!).text}</p>
          <p className="text-sm text-body">{ex.robustness ? "The same with every code suggested for each part" : null}</p>
        </section>
        <section aria-labelledby="ex-cbp" className="biz-card flex flex-col gap-2 p-6 shadow-[0_8px_24px_rgba(19,33,58,0.05),inset_0_0_0_2px_var(--ok)]">
          <h2 id="ex-cbp" className="text-sm text-dim">
            What Customs held · <RulingLink id={ex.ruling} />
          </h2>
          <p className="text-[22px] font-medium tracking-[-0.02em]">
            <Country name={ex.cbp_origin} />
          </p>
          <p className="text-sm text-body">{ex.agrees ? E.agrees : E.differs}</p>
        </section>
      </div>

      <section aria-labelledby="ex-product" className="biz-card p-6 sm:p-8">
        <h2 id="ex-product" className="text-[22px] font-medium tracking-[-0.02em]">
          The product <span className="text-base font-normal text-dim">· {ex.product}, made in {ex.country}</span>
        </h2>
        <table className="mt-3 w-full border-collapse text-[15px]">
          <thead>
            <tr className="text-left text-[12.5px] text-dim">
              <th scope="col" className="border-b border-line py-2 pr-4 font-normal">Part</th>
              <th scope="col" className="border-b border-line py-2 pr-4 font-normal">Made in</th>
              <th scope="col" className="border-b border-line py-2 font-normal">Code</th>
            </tr>
          </thead>
          <tbody>
            {ex.parts.map((p) => (
              <tr key={p.name} className="border-b border-line/60 last:border-0">
                <td className="py-3 pr-4 first-letter:uppercase">{p.name}</td>
                <td className="py-3 pr-4">
                  <Country name={p.origin} />
                </td>
                <td className="py-3 font-mono tabular-nums">{"stated_hts" in p && p.stated_hts ? p.stated_hts : (p.suggestions as PartHtsCandidate[]).map((c) => c.hts).join(" or ") || "—"}</td>
              </tr>
            ))}
          </tbody>
        </table>
        <p className="mt-4 text-[13px] text-dim">
          Product code {ex.good_hts}, from ruling <RulingLink id={ex.ruling} /> ({ex.date}). {P.unverified}
        </p>
      </section>

      <div>
        <Fold title="Why these codes" meta="earlier ruling vs the model’s reading">
          <p className="duo text-[13px] text-body">{E.partsNote}</p>
          <ul className="mt-3 flex flex-col gap-4">
            {ex.parts.map((p) => (
              <li key={p.name} className="border-l-2 border-line pl-3">
                <p className="text-[14px] text-ink">
                  {p.name} <span className="text-dim">·</span> <Country name={p.origin} className="text-[13px] text-body" />
                </p>
                <p className="duo text-[12.5px] text-dim">{"stated_hts" in p && p.stated_hts ? E.stated(p.stated_hts) : E.noneStated}</p>
                <Suggestions cands={p.suggestions as PartHtsCandidate[]} />
                {"note" in p && p.note ? (
                  <details data-example-note className="group mt-2 max-w-[72ch] border-l-2 border-ask-line pl-2.5 text-[12.5px] text-body">
                    <summary className="cursor-pointer list-none [&::-webkit-details-marker]:hidden">
                      <span className="text-ask">△ {E.ourNoteShort}</span> <span className="text-ok group-open:hidden">More</span>
                    </summary>
                    <span className="text-ask">{E.ourNote}:</span> {p.note.replace(/^Our note, added after the run: /, "")}
                  </details>
                ) : null}
              </li>
            ))}
          </ul>
        </Fold>
        <Fold title={<>The rule check, part by part<Tech /></>} meta={after.status === "decided" ? after.basis : copy.ruleCheck.title}>
          <h3 className="text-sm font-semibold">{E.before}</h3>
          <p className="duo mb-3 text-[13.5px] text-body">
            {copy.ruleCheck.title}: {open.length ? copy.ruleCheck.addCodes(open.length, false) : headline(beforeRc).text}
            {open.length ? <span className="text-dim"> ({open.join(", ")})</span> : null}
          </p>
          <RuleCheckPanel c={asCase(after, ex.robustness as RuleCheck["robustness"])} />
        </Fold>
        <Fold title={<>{E.details}<Tech /></>} meta={after.status === "decided" ? after.rule?.id : undefined}>
          <p className="duo max-w-[72ch] text-[13px] text-dim">{E.detailsBody}</p>
          <p className="duo mt-1.5 max-w-[72ch] text-[13px] text-dim">{E.honest}</p>
          <p className="duo mt-1.5 text-[12.5px] text-dim">
            {E.source}{" "}
            <a href={`${repo}/blob/main/${ex.run}`} className="text-ok underline underline-offset-2">
              {ex.run}
            </a>{" "}
            · <code className="[overflow-wrap:anywhere]">cd backend && go run ./cmd/tariffshift parts-example -check</code>
          </p>
        </Fold>
      </div>
    </Main>
  );
}

function Tech() {
  return <span className="ml-2 rounded-md bg-wash px-2 py-0.5 text-xs font-normal text-dim">Technical</span>;
}

// The recorded suggestions, read only: the same labels as the parts table,
// without the "Use" buttons.
function Suggestions({ cands }: { cands: PartHtsCandidate[] }) {
  if (!cands.length) return <p className="text-[12.5px] text-dim">{P.none}</p>;
  return (
    <>
    <ol className="mt-1.5 flex flex-wrap gap-x-4 gap-y-1.5">
      {cands.map((c, i) => {
        const rulings = c.source === "rulings";
        return (
          <li key={c.hts} className="flex flex-wrap items-baseline gap-x-2.5 gap-y-1 text-[12.5px]">
            <span className={i === 0 ? "min-w-16 border border-ok bg-ok-wash px-2 text-ok tabular-nums" : "min-w-16 border border-line bg-white px-2 tabular-nums"}>{c.hts}</span>
            <Chip tone={rulings ? "ok" : "ask"}>{rulings ? P.fromRulings : P.fromModel}</Chip>
          </li>
        );
      })}
    </ol>
    <details className="group mt-1 text-[12.5px]">
      <summary className="inline-flex min-h-6 cursor-pointer list-none items-center gap-1.5 text-ok [&::-webkit-details-marker]:hidden">
        <span aria-hidden="true" className="inline-block w-3 text-dim transition-transform group-open:rotate-90">
          ▸
        </span>
        {E.why}
      </summary>
      <ul className="flex flex-col gap-1">
      {cands.map((c) => {
        const rulings = c.source === "rulings";
        return (
          <li key={c.hts} className="flex flex-wrap items-baseline gap-x-2.5 gap-y-1">
            <span className="tabular-nums text-dim">{c.hts}</span>
            <span className="duo min-w-0 basis-60 flex-1 text-body">
              {c.reason}
              {rulings && c.supporting_rulings?.length ? (
                <span className="text-dim">
                  {" "}
                  (
                  {c.supporting_rulings.map((r, k) => (
                    <span key={r.id}>
                      {k > 0 && ", "}
                      <RulingLink id={r.id ?? ""} />
                    </span>
                  ))}
                  )
                </span>
              ) : null}
            </span>
          </li>
        );
      })}
      </ul>
    </details>
    </>
  );
}
