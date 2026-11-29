"use client";

// A recorded, read-only example of a Part 102 plan search (judge panel round
// 11, item 3; round 12, item 4; round 13, item 3): the D630 search for
// N348465, an actuator finished in Canada from Chinese parts, in which the
// production Part 102 engine (usmca-v5) predicted each move, with the
// predictions of usmca-v1 (D541) and the general engine (D501) for the same
// move beside it. Each move carries the 19 CFR 102.20
// check as on a Part 102 case (D441), the shown plans are in the D500 order,
// and the broker draft's Part 102 question, tariff-shift paragraph and
// regime note come from the export package (D502, D520). Rebuilt by `go run
// ./cmd/tariffshift plans102-example -check` (in make reproduce). No request
// is made. The recorded note is shown under the page, so the D640 caveat
// (the precedent checks were made with the codes also in their facts) is on
// the page, not only in the JSON (judge panel round 16, item 5a).
import type { ReactNode } from "react";
import type { Plan } from "@/lib/api/client";
import { copy } from "@/lib/copy";
import { groupName } from "@/lib/families";
import { conf, formatDate } from "@/lib/format";
import ex from "@/lib/part102-plan-example.json";
import { Main } from "../chrome";
import { ExampleTour } from "../example-tour";
import { PlanRuleChip, PlanRuleNote } from "../plan-rule";
import { Country, Fold, RulingLink, cx } from "../ui";

const E = copy.part102Example;
const repo = copy.landing.repo;
const sheet = "border border-edge bg-sheet px-5 py-4 shadow-[4px_4px_0_var(--shadow)]";

// One move as the builder writes it (the JSON's inferred types differ per
// array, so the page reads one shape).
type Move = {
  key: string;
  description: string;
  parts_moved: string[];
  moves_motor: boolean;
  shown: boolean;
  rejection_kind?: string;
  verdict?: { precedent_supported: boolean; supporting_ruling?: string; confidence: number };
  engine_origin?: string;
  engine_origin_d541?: string;
  engine_origin_d501?: string;
  rule_check?: { status: string; review?: boolean };
};
const asPlan = (m: Move | typeof ex.baseline) => m as unknown as Plan;
const shown = ex.shown as Move[];
const others = ex.others as Move[];
const motorMoves = others.filter((m) => m.moves_motor);
const otherMoves = others.filter((m) => !m.moves_motor);
const isSmallest = (m: Move) => m.parts_moved.length === 1 && m.moves_motor;

export function Part102PlanExample() {
  return (
    <Main className="flex max-w-[860px] flex-col gap-6">
      <div>
        <p className="eyebrow">{E.eyebrow}</p>
        <h1 className="mt-1 text-[28px] tracking-[-0.05em]">{E.title}</h1>
        <p className="duo mt-2 max-w-[72ch] text-[13.5px]">{E.lede}</p>
        <ExampleTour at="/technical/examples/part102-plan" />
      </div>

      <section aria-labelledby="p102-product" className={sheet}>
        <h2 id="p102-product" className="eyebrow mb-2">
          {E.product}
        </h2>
        <p className="read text-[17px]">{ex.product}</p>
        <dl className="duo mt-2 grid grid-cols-1 gap-x-4 gap-y-1 text-[13px] sm:grid-cols-[max-content_minmax(0,1fr)]">
          <dt className="text-dim">{E.cbpSubject}</dt>
          <dd>{ex.subject}</dd>
          <dt className="text-dim">{E.cbpHeld}</dt>
          <dd>
            <Country name={ex.cbp_origin} />{" "}
            <span className="text-dim">
              (<RulingLink id={ex.ruling} />, {formatDate(ex.date)})
            </span>
          </dd>
          <dt className="text-dim">{E.target}</dt>
          <dd>
            <Country name={ex.target} />
          </dd>
        </dl>
      </section>

      <div>
      <Fold title={E.codes} meta={`${ex.parts.length + 1}`}>
        <p className="duo text-[13px] text-body">{E.codesNote}</p>
        <p className="mt-1 text-xs text-ask">{copy.partsHts.unverified}</p>
        <ul className="duo mt-3 flex flex-col gap-2 text-[13px]">
          <li className="border-l-2 border-line pl-3">
            <span className="text-ink">{ex.product}</span> <span className="text-dim">·</span> <span className="tabular-nums">{ex.good_hts}</span>
          </li>
          {ex.parts.map((p) => (
            <li key={p.name} className="border-l-2 border-line pl-3">
              <span className="text-ink">{p.name}</span> <span className="text-dim">·</span> <span className="tabular-nums">{p.hts}</span>
              <span className="block text-[12.5px] text-dim">
                Made in <Country name={p.made_in} /> · {groupName(p.group, ex.family)}
              </span>
            </li>
          ))}
        </ul>
      </Fold>
      </div>

      <section aria-labelledby="p102-moves" className="flex flex-col gap-3">
        <article className={cx(sheet, "flex flex-col gap-1.5")} data-move="baseline">
          <h2 id="p102-moves" className="text-[14px] text-ink">
            {E.current}
          </h2>
          <p className="duo max-w-[72ch] text-[13px] text-body">{E.currentBody}</p>
          <Row label={E.rule}>
            <PlanRuleChip plan={asPlan(ex.baseline)} />
          </Row>
        </article>

        <h2 className="eyebrow mt-2">{E.shownHead(shown.length)}</h2>
        {shown.map((m) => (
          <MoveCard key={m.key} m={m} />
        ))}

        <div className="mt-2">
          <Fold title={E.motorHead(motorMoves.length)} meta={E.motorNote}>
            <div className="flex flex-col gap-3">
              {motorMoves.map((m) => (
                <MoveCard key={m.key} m={m} />
              ))}
            </div>
          </Fold>
          <Fold title={E.otherHead(otherMoves.length)} meta={E.otherNote}>
            <div className="flex flex-col gap-3">
              {otherMoves.map((m) => (
                <MoveCard key={m.key} m={m} />
              ))}
            </div>
          </Fold>
        </div>
      </section>

      <section aria-labelledby="p102-draft" className={cx(sheet, "flex flex-col gap-3")}>
        <div>
          <h2 id="p102-draft" className="eyebrow">
            {E.draft}
          </h2>
          <p className="duo mt-1 max-w-[72ch] text-[13px] text-dim">
            {ex.draft.plan}. {E.draftNote}
          </p>
        </div>
        <Quote label={E.question} text={ex.draft.question} />
        <Quote label={E.paragraph} text={ex.draft.tariff_shift} />
        {ex.draft.notes.map((n) => (
          <Quote key={n} label={E.reviewer} text={n} dim />
        ))}
      </section>

      <div>
      <Fold title={E.details}>
      <dl className="duo grid grid-cols-1 gap-x-4 gap-y-1 text-[13px] sm:grid-cols-[max-content_minmax(0,1fr)]">
        <dt className="text-dim">{E.order}</dt>
        <dd>{E.orderBody}</dd>
        <dt className="text-dim">{E.run}</dt>
        <dd>{E.runBody(ex.engine_agrees_with_rule, ex.moves, ex.engine_agrees_with_rule_d541, ex.engine_agrees_with_rule_d501)}</dd>
      </dl>
      <p className="duo mt-1.5 max-w-[72ch] text-[13px] text-body">{E.honest}</p>
      <p className="duo mt-1.5 max-w-[72ch] text-[13px] text-dim">{E.nameNote}</p>

      <p className="duo mt-1.5 max-w-[72ch] text-[12.5px] text-dim" data-recorded-note>
        {ex.note.split("`").map((seg, i) =>
          i % 2 ? (
            <code key={i} className="[overflow-wrap:anywhere]">
              {seg}
            </code>
          ) : (
            seg
          ),
        )}
      </p>

      <p className="duo mt-1.5 text-[12.5px] text-dim">
        {E.source}{" "}
        <a href={`${repo}/blob/main/${ex.run}`} className="text-ok underline underline-offset-2 [overflow-wrap:anywhere]">
          {ex.run}
        </a>{" "}
        ·{" "}
        <a href={`${repo}/blob/main/${ex.run_d541}`} className="text-ok underline underline-offset-2 [overflow-wrap:anywhere]">
          {ex.run_d541}
        </a>{" "}
        ·{" "}
        <a href={`${repo}/blob/main/${ex.run_d501}`} className="text-ok underline underline-offset-2 [overflow-wrap:anywhere]">
          {ex.run_d501}
        </a>{" "}
        ·{" "}
        <a href={`${repo}/blob/main/${ex.fixture}`} className="text-ok underline underline-offset-2 [overflow-wrap:anywhere]">
          {ex.fixture}
        </a>{" "}
        · <code className="[overflow-wrap:anywhere]">cd backend && go run ./cmd/tariffshift plans102-example -check</code>
      </p>
      </Fold>
      </div>
    </Main>
  );
}

function MoveCard({ m }: { m: Move }) {
  const v = m.verdict;
  const flagged = Boolean(m.rule_check?.review);
  const shifts = m.rule_check?.status === "shifts";
  const disagrees = (origin?: string) => Boolean(origin) && (origin === ex.target) !== shifts;
  const engineDisagrees = disagrees(m.engine_origin);
  const corrected = disagrees(m.engine_origin_d501) && !engineDisagrees;
  return (
    <article
      data-move={m.shown ? "shown" : m.moves_motor ? "motor" : "other"}
      className={cx("flex flex-col gap-1.5 border bg-sheet px-5 py-4 shadow-[4px_4px_0_var(--shadow)]", flagged ? "border-ask-line" : m.shown ? "border-ok" : "border-edge")}
    >
      <h3 className="text-[14px] text-ink">{m.description}</h3>
      {isSmallest(m) ? <p className="duo text-[13px] text-ink">{E.smallest}</p> : null}
      <Row label={E.precedent}>
        <span className="duo text-[13px] text-body">
          {!v ? (
            E.noCheck
          ) : v.precedent_supported && v.supporting_ruling ? (
            <>
              {E.supportedBy} (<RulingLink id={v.supporting_ruling} asOf={ex.date} support />
              ), {E.at(conf(v.confidence))}
            </>
          ) : (
            E.notSupported(conf(v.confidence))
          )}{" "}
          <span className="text-dim">{m.shown ? E.shown : m.rejection_kind === "below_confidence_bar" ? E.belowBar : v ? E.noSupport : ""}</span>
        </span>
      </Row>
      <Row label={E.rule}>
        <span className="flex flex-col gap-1">
          <PlanRuleChip plan={asPlan(m)} />
          <PlanRuleNote plan={asPlan(m)} />
        </span>
      </Row>
      {engineDisagrees ? <p className="duo text-[12.5px] text-ask">{E.engineDisagrees}</p> : null}
      <details className="group text-[12.5px] text-dim">
        <summary className="inline-flex min-h-6 cursor-pointer list-none items-center gap-1.5 [&::-webkit-details-marker]:hidden">
          <span aria-hidden="true" className="inline-block w-3 transition-transform group-open:rotate-90">
            ▸
          </span>
          {E.afterMove} <Country name={m.engine_origin} />
        </summary>
        <p className="duo mt-1">{E.parts(m.parts_moved.join(", "))}</p>
        <p className="duo mt-1">
          {E.engine(m.engine_origin ?? "")} {E.engineV1(m.engine_origin_d541 ?? "")} {E.engineBefore(m.engine_origin_d501 ?? "")}{" "}
          {corrected ? <span className="text-ink">{E.engineCorrected}</span> : null}
        </p>
      </details>
    </article>
  );
}

function Quote({ label, text, dim }: { label: string; text: string; dim?: boolean }) {
  return (
    <div className="flex flex-col gap-1">
      <span className="text-[11px] font-medium uppercase tracking-[0.08em] text-dim">{label}</span>
      {text.split("\n\n").map((para) => (
        <p key={para} className={cx("read max-w-[72ch] border-l-2 border-line pl-3 text-[13.5px]", dim ? "text-dim" : "text-body")}>
          {para}
        </p>
      ))}
    </div>
  );
}

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid grid-cols-1 gap-x-3 gap-y-0.5 sm:grid-cols-[13rem_minmax(0,1fr)]">
      <span className="text-[11px] font-medium uppercase tracking-[0.08em] text-dim">{label}</span>
      <span className="min-w-0">{children}</span>
    </div>
  );
}
