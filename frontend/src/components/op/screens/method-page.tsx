import Link from "next/link";
import { Main } from "../chrome";
import { SectionStep } from "../section-step";
import { MethodArchitecture, MethodExperiments, MethodSchemas } from "../method-architecture";
import { Fold } from "../ui";
import { blob } from "@/lib/method";
import { kobalt, kobaltSources } from "@/lib/method-inspector";

function MethodGuardrails() {
  return (
    <section className="mi-section" aria-labelledby="mi-guardrails">
      <header className="mi-section-title"><h2 id="mi-guardrails">Safeguards</h2></header>
      <div className="mi-triple-grid">
        <article id="clean" className="mi-card" data-tone="evidence">
          <h3>Only earlier rulings</h3>
          <figure className="mi-figure" aria-labelledby="mi-timeline">
            <figcaption id="mi-timeline">Illustrated 2022 cutoff</figcaption>
            <dl className="mi-timeline">
              <div><dt>Earlier</dt><dd>Eligible</dd></div>
              <div><dt>{kobalt.setupRuling.label}</dt><dd>Cutoff</dd></div>
              <div><dt>Later</dt><dd>Blocked</dd></div>
            </dl>
            <p className="read mi-note">Same-day rulings are blocked. {kobalt.supporting.id} and {kobalt.backtestRuling.id} are later. The saved demo uses {kobalt.cutoff.label}.</p>
          </figure>
          <p className="read mi-note">The Jan–Sep 2026 test set of 377 CBP rulings was frozen before scoring.</p>
          <a className="mi-link" href={blob("docs/EVALUATION.md#2-how-the-validation-and-test-sets-are-built")}>Blind holdout protocol <span aria-hidden="true">↗</span></a>
        </article>

        <article id="plans" className="mi-card" data-tone="evidence">
          <h3>Rulings for and against</h3>
          <div className="mi-figure">
            <dl className="mi-evidence-pair">
              <div>
                <dt>For</dt>
                <dd><a href={"https://rulings.cbp.gov/ruling/" + kobalt.supporting.id}>{kobalt.supporting.id}</a></dd>
              </div>
              <div>
                <dt>Against</dt>
                <dd>{kobalt.counterRuling === null ? "0 found" : kobalt.counterRuling}</dd>
              </div>
            </dl>
            <div className="mi-score">
              <strong>{kobalt.verifierScore.toFixed(2)}</strong>
              <span>Shown · bar {kobalt.planBar.toFixed(2)}</span>
            </div>
            <p className="read mi-note">Later replay using the {kobalt.supporting.label} ruling. No qualifying counter-ruling recorded.</p>
          </div>
          <a href={blob(kobaltSources.plan)} className="mi-link">Recorded plan <span aria-hidden="true">↗</span></a>
        </article>

        <article className="mi-card" data-tone="evidence">
          <h3>Fixed rule check</h3>
          <div className="mi-figure">
            <p>19 CFR 102.20</p>
            <p className="read mi-note">Checks whether tariff codes change as the rule requires. Missing inputs leave it undetermined.</p>
          </div>
          <Link className="mi-link" href="/technical/examples/rule-check">Recorded rule check <span aria-hidden="true">→</span></Link>
        </article>
      </div>
      <p className="read mi-footnote">A move needs eligible support to clear the gate. Only CBP’s ruling binds.</p>
    </section>
  );
}

export function MethodPage() {
  return (
    <Main className="mi">
      <SectionStep selector=".mi-hero, .mi > .mi-section, .mi-folds" />
      <header id="model" className="mi-hero">
        <h1>Method</h1>
        {/* Canvas 10 (1 Dec): the caveats stay on screen under the title. */}
        <p className="read mi-lead">Six steps, each with a guardrail. The live service uses Gemini without fine-tuning. Each answer retrieves only CBP rulings dated before the case.</p>
        <p className="mt-3 flex flex-wrap gap-x-5 gap-y-1.5 text-[13px] text-dim">
          {["Gemini on Vertex AI, no fine-tuning", "Citations must come from the rulings it read"].map((t) => (
            <span key={t} className="flex items-center gap-1.5">
              <span aria-hidden="true" className="size-1.5 rounded-full bg-ok" />
              {t}
            </span>
          ))}
        </p>
        <details className="mi-limits">
          <summary>What this does not show</summary>
          <p className="read mi-note">Gemini’s pretraining exposure is unknown: we can’t tell which rulings it saw in training. The ruling search (BM25) weighs words by counts taken from every ruling, later ones included. Earlier test rulings can serve as precedents for later ones.</p>
        </details>
      </header>

      <MethodArchitecture />
      <MethodDropped />
      <MethodGuardrails />

      <div className="mi-folds">
        <Fold title={<>Inputs and outputs of each step<Tech /></>} meta="the exact fields">
          <MethodSchemas />
        </Fold>
        <Fold title={<>Every experiment<Tech /></>} meta="what failed and how it was fixed">
          <MethodExperiments />
        </Fold>
        <Fold title={<>Sources<Tech /></>} meta="evaluations, records and figures">
      <section id="check" className="mi-section mi-sources" aria-labelledby="mi-sources">
        <header className="mi-section-title"><h2 id="mi-sources">Check the evidence</h2></header>
        <div className="mi-source-grid">
          <Link className="mi-link" href="/technical/accuracy">Benchmarks and known failures <span aria-hidden="true">→</span></Link>
          <a className="mi-link" href={blob("docs/EVALUATION.md#15-a-held-out-part-102-plan-set-22-nov-2026-d570-d571")}>Part 102 evaluation <span aria-hidden="true">↗</span></a>
          <a className="mi-link" href={blob("docs/ARCHITECTURE.md")}>Architecture and source <span aria-hidden="true">↗</span></a>
          <Link className="mi-link" href="/technical/examples/plan-rule-check">Move rule check <span aria-hidden="true">→</span></Link>
          <Link className="mi-link" href="/technical/examples/part102-plan">Part 102 plan <span aria-hidden="true">→</span></Link>
          <Link className="mi-link" href="/technical/examples/revocation-alert">Revocation alert <span aria-hidden="true">→</span></Link>
          <Link className="mi-link" href="/technical/examples/blind-plan">Blind test, plywood <span aria-hidden="true">→</span></Link>
          <a className="mi-link" href={blob("docs/NUMBERS.md#market-and-time-from-hackathon-researchevidencefeesledgermd")}>Fig. 4 before figures <span aria-hidden="true">↗</span></a>
          <a className="mi-link" href={blob("eval/results/plan-heatgun-2022-local-litellm.json")}>Recorded heat-gun plan, 33 s (proxy run, demo fixture) <span aria-hidden="true">↗</span></a>
          <a className="mi-link" href={blob("docs/NUMBERS.md#evaluation-results-page--served-by-get-v1evalsummary")}>Cost per prediction, $0.0078 promo ($0.0157 list) <span aria-hidden="true">↗</span></a>
        </div>
        <details className="mi-limits">
          <summary>Where the time and cost figures come from</summary>
          <p className="read mi-note">21 days: the team’s count of 247 Asian-origin CBP rulings, median to a binding CBP ruling.</p>
          <p className="read mi-note">20 hours: CBP’s estimate across all ruling subjects, not only origin.</p>
          <p className="read mi-note">About $3,600: median of 23 subsidized Korean exporter purchases (KOTRA export-voucher records).</p>
          <p className="read mi-note">These are not like-for-like populations and not a universal broker fee. UndeLabs figures are likely answers, not binding. Only CBP’s ruling binds. The savings story is illustrative.</p>
        </details>
        <p className="read mi-note">The Kobalt backtest helped shape the search. It was not a blind test.</p>
      </section>
        </Fold>
      </div>
    </Main>
  );
}

function Tech() {
  return <span className="ml-2 rounded-md bg-wash px-2 py-0.5 text-xs font-normal text-dim">Technical</span>;
}

// What was tried and dropped, on screen (canvas 10). Figures from
// docs/DECISIONS.md (D153, rules-v1) and docs/NUMBERS.md (planner, held-out).
const dropped = [
  { tag: "Dropped", title: "Fine-tuning Gemini", text: "A tuned Gemini 3.5 Flash scored 87.9% against 91.1% for untuned Argon (development set): fixed 15, broke 30." },
  { tag: "Dropped", title: "A stricter rules prompt", text: "90.9% to 91.1% on the development set: 10 fixed, 9 broken, no real gain, so the simpler prompt stayed." },
  { tag: "Kept", title: "The 0.92 bar for moves", text: "On 18 real later changes and controls, every move shown at the bar was right: 9 of 9. This bar is for moves, not for origin answers (those use calibrated 0.90)." },
] as const;

function MethodDropped() {
  return (
    <section id="dropped" className="mi-section" aria-labelledby="mi-dropped">
      <header className="mi-section-title"><h2 id="mi-dropped">Methods we tried and dropped</h2></header>
      <div className="mi-triple-grid">
        {dropped.map((d) => (
          <article key={d.title} className="mi-card">
            <span className={d.tag === "Kept" ? "self-start rounded-full bg-ok-wash px-2.5 py-0.5 text-xs font-medium text-ok" : "self-start rounded-full bg-wash px-2.5 py-0.5 text-xs font-medium text-body"}>{d.tag}</span>
            <h3>{d.title}</h3>
            <p className="read mi-note">{d.text}</p>
          </article>
        ))}
      </div>
    </section>
  );
}
