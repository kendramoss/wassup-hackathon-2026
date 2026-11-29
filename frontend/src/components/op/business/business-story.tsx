"use client";

// The business view (/business): seven chapters, one per scroll, beside a
// fixed panel that keeps what Unde is in view (the left fifth of the page).
// Numbers come from docs/NUMBERS.md: duty ≈41.7% vs ≈16.7% (DUTY-SOURCES,
// product-specific), 340 of 377 held-out rulings right, 96.0% when sure,
// p50 4.6 s. The money row is the illustrative fixture ($500k / $180k).
import Link from "next/link";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { BusinessBar } from "./business-bar";
import { BusinessGun3D } from "./business-gun-3d";
import { useDemoLinks } from "../demo-links";
import "./business.css";

// Plain, literal words (DESIGN.md principle 5): one fast read, headlines of
// 8 words or fewer, customs never the subject, Trust and Brokers kept.
const chapters = ["The problem", "The main parts", "The change", "The savings", "Why trust it", "For brokers", "Try it"];

export function BusinessStory() {
  const story = useRef<HTMLDivElement>(null);
  const [active, setActive] = useState(0);
  const [sideOpen, setSideOpen] = useState(true);
  const [sideMoved, setSideMoved] = useState(false);

  // "[" opens and closes the side panel (not while typing in a field).
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "[" || e.ctrlKey || e.metaKey || e.altKey) return;
      const t = e.target as HTMLElement | null;
      if (t && (t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName))) return;
      e.preventDefault();
      window.dispatchEvent(new Event("biz-before-layout"));
      setSideMoved(true);
      setSideOpen((o) => !o);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);
  // Both "Open the heat gun example" links go straight to the pinned case's
  // plan tour, as on the landing (#892).
  const { tour } = useDemoLinks();

  useEffect(() => {
    const root = story.current;
    if (!root) return;
    const io = new IntersectionObserver(
      (entries) => {
        for (const e of entries) if (e.isIntersecting) setActive(Number((e.target as HTMLElement).dataset.i));
      },
      { root, threshold: 0.6 },
    );
    root.querySelectorAll("[data-i]").forEach((el) => io.observe(el));
    return () => io.disconnect();
  }, []);

  return (
    <div className="biz">
      <BusinessBar />

      <div className={`biz-shell${sideOpen ? "" : " side-closed"}${sideMoved ? " anim" : ""}`}>
        <button
          type="button"
          className="biz-side-toggle"
          aria-expanded={sideOpen}
          aria-controls="biz-side"
          aria-label={sideOpen ? "Hide the side panel" : "Show the side panel"}
          aria-keyshortcuts="["
          title={sideOpen ? "Hide the side panel  [" : "Show the side panel  ["}
          onClick={() => {
            window.dispatchEvent(new Event("biz-before-layout"));
            setSideMoved(true);
            setSideOpen((o) => !o);
          }}
        >
          <svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true" fill="none" stroke="currentColor" strokeWidth="1.6"><path d={sideOpen ? "M10 3 5 8l5 5" : "M6 3l5 5-5 5"} /></svg>
        </button>
        <nav aria-label="Chapters" className="biz-rail" aria-hidden={sideOpen}>
          {chapters.map((t, i) => (
            <a key={t} href={`#ch${i + 1}`} tabIndex={sideOpen ? -1 : undefined} aria-current={active === i ? "step" : undefined}>
              <span className="mono">0{i + 1}</span>
              <span className="biz-rail-tip">{t}</span>
            </a>
          ))}
        </nav>
        <aside id="biz-side" aria-label="About UndeLabs" className="biz-side" inert={!sideOpen}>
          <div className="biz-side-head">
            <span className="biz-side-label">How it works</span>
          </div>
          <nav aria-label="Chapters" className="biz-chapters">
            {chapters.map((t, i) => (
              <a key={t} href={`#ch${i + 1}`} aria-current={active === i ? "step" : undefined}>
                <span className="n mono">0{i + 1}</span>
                <span>{t}</span>
              </a>
            ))}
          </nav>
          <h1>Find ways to pay less import tax</h1>
          <p className="for">Where your parts are made decides the tax. UndeLabs shows which parts to move.</p>
          <details className="biz-proof">
            <summary>
              <span className="biz-proof-k">Accuracy</span>
              <b className="biz-proof-pct mono">96%</b>
              <svg className="biz-proof-chev" width="16" height="16" viewBox="0 0 16 16" aria-hidden="true" fill="none" stroke="currentColor" strokeWidth="1.6"><path d="M6 3l5 5-5 5" /></svg>
            </summary>
            <span className="biz-proof-t">of its confident answers were right</span>
            <svg width="240" height="28" viewBox="0 0 240 28" role="img" aria-label="100 bars: 96 right, 4 wrong">
              {Array.from({ length: 100 }, (_, i) => (
                <rect key={i} x={i * 2.4} y="0" width="1.6" height="28" fill={i < 96 ? "var(--ok)" : "var(--fail)"} />
              ))}
            </svg>
            <span className="biz-proof-fine">Tested on 377 past official decisions</span>
          </details>
        </aside>

        <main ref={story} className="biz-story" id="main">
          <Chapter i={0}>
            <Text n={1} title="This product pays China’s import tax" sub="It is put together in Thailand. But its main parts come from China, so it counts as made in China">
              <div className="biz-tax">
                <span className="mono">≈41.7%</span>
                <span>import tax into the U.S. today</span>
              </div>
            </Text>
            <figure className="biz-visual" style={{ margin: 0 }}>
              <BusinessGun3D after={false} />
            </figure>
            <div className="biz-ch1-acts">
              <Link href={tour} className="biz-btn outline">Open example</Link>
            </div>
          </Chapter>

          <Chapter i={1}>
            <Text n={2} title="The main parts decide the country" sub="Not where it is put together. 4 of its 5 parts come from China">
              <div className="biz-count">
                <span className="mono">4 of 5</span>
                <span>parts come from China</span>
              </div>
              <Actions next="Next: the change" />
            </Text>
            <div className="biz-split">
              <section aria-label="Made in China">
                <h3><span className="biz-tag cn">CN</span>Made in China · 4 parts</h3>
                <div className="biz-split-grid">
                  {parts3d.filter((p) => p.cn).map((p) => <PartTile key={p.k} {...p} />)}
                </div>
              </section>
              <section aria-label="Made in Thailand">
                <h3><span className="biz-tag th">TH</span>Made in Thailand · 1 part</h3>
                <div className="biz-split-grid one">
                  {parts3d.filter((p) => !p.cn).map((p) => <PartTile key={p.k} {...p} />)}
                </div>
                <p className="biz-step"><span className="biz-tag th">TH</span>Put together in Thailand</p>
              </section>
            </div>
          </Chapter>

          <Chapter i={2}>
            <Text n={3} title="Make all parts in Thailand" sub="Then it likely counts as made in Thailand. A similar product got this answer in a past official decision" />
            <Actions next="Next: the savings" />
            <div className="biz-move">
              <span className="biz-move-h">Today · from China</span>
              <span className="biz-move-h" style={{ gridColumn: 3 }}>After · made in Thailand</span>
              {parts3d.filter((p) => p.cn).map((p) => (
                <MoveRow key={p.k} {...p} />
              ))}
              <p className="biz-move-note">Based on past official decision N345938. A likely answer, not an official decision</p>
            </div>
            <AfterGun />
          </Chapter>

          <Chapter i={3}>
            <Text n={4} title="Import tax drops from ≈41.7% to ≈16.7%" sub="25 points less tax on each heat gun sold in the U.S.">
              <dl className="biz-figs">
                <dt>Tax saved per year</dt>
                <dd className="mono">$500k</dd>
                <dt>Extra cost per year</dt>
                <dd className="mono">$180k</dd>
                <dt>You keep per year</dt>
                <dd className="mono key">$320k</dd>
              </dl>
              <Actions next="Next: why trust it" />
              <p className="biz-fine">Example amounts. Enter your own. A customs broker confirms the tax rate</p>
            </Text>
            <figure className="biz-visual" style={{ margin: 0 }}>
              <DutyRuler />
            </figure>
          </Chapter>

          <Chapter i={4}>
            <Text n={5} title="The real maker did this, and it worked" sub="2022: counted as made in China. Then the maker moved most of these parts. 2026: counted as made in Thailand.">
              <dl className="biz-figs">
                <dt>Right on past official decisions</dt>
                <dd className="mono">340 of 377</dd>
                <dt>Right when UndeLabs is sure</dt>
                <dd className="mono">96%</dd>
              </dl>
              <Actions next="Next: for brokers" secondary={<Link href="/accuracy" className="biz-link">See the full test</Link>} />
            </Text>
            <Decisions />
          </Chapter>

          <Chapter i={5}>
            <Text n={6} title="Each team gets its answer" sub="Your customs broker gets a ready request to send">
              <section className="biz-gets" aria-label="What each team gets">
                <p>From the same check, each team gets</p>
                <dl>
                  <dt>Supply chain</dt><dd>Tax saved vs extra cost</dd>
                  <dt>Trade compliance</dt><dd>The likely country and the past decisions behind it</dd>
                  <dt>U.S. importer</dt><dd>A warning when a change saves nothing</dd>
                  <dt>Factory</dt><dd>Which parts to start making</dd>
                </dl>
                <p className="broker"><b>Your broker</b> starts from a filled draft, not a blank form</p>
              </section>
              <p className="biz-fine">Made for these roles. No customers yet.</p>
            </Text>
            <Actions next="Next: try it" />
            <div className="biz-visual biz-handoff">
              <div className="biz-hand-node">
                <b>One check</b>
                <span>Heat gun, 12.5 A</span>
              </div>
              <svg className="biz-hand-arrow" width="14" height="28" viewBox="0 0 14 28" aria-hidden="true" fill="none" stroke="var(--ok)" strokeWidth="1.5"><path d="M7 0v22M2 17l5 6 5-6" /></svg>
              <article className="biz-request" aria-label="Draft request for a ruling">
                <span className="biz-request-kicker mono">Draft · 19 CFR Part 177</span>
                <h3>Request for a ruling on country of origin</h3>
                <dl>
                  <dt>Product</dt><dd>Heat gun, 12.5 A, 120 V</dd>
                  <dt>Parts made in</dt><dd>Thailand: motor and fan, circuit board, switch, power cord, housing</dd>
                  <dt>Asked origin</dt><dd>Thailand</dd>
                  <dt>Supported by</dt><dd className="mono">N345938</dd>
                </dl>
                <p className="biz-request-sign">Importer name and signature: <span>[your client]</span></p>
                <span className="biz-stamp-th">LIKELY MADE IN THAILAND</span>
              </article>
              <svg className="biz-hand-arrow" width="14" height="28" viewBox="0 0 14 28" aria-hidden="true" fill="none" stroke="var(--ok)" strokeWidth="1.5"><path d="M7 0v22M2 17l5 6 5-6" /></svg>
              <div className="biz-hand-row">
                <div className="biz-hand-node strong">
                  <b>Your broker</b>
                  <span>Checks it, signs, sends it to U.S. Customs</span>
                </div>
                <span className="biz-hand-then">Then: an official decision</span>
              </div>
            </div>
          </Chapter>

          <Chapter i={6} stack>
            <div style={{ display: "flex", alignItems: "flex-end", gap: 40, flexWrap: "wrap" }}>
              <Text n={7} title="Check your product" sub="Pick the country you import into. List your parts. See your country and how to change it" wide />
              <div className="biz-actions">
                <Link href={tour} className="biz-link">Open the heat gun example</Link>
                <Link href="/business/check" className="biz-btn accent">Check my product</Link>
              </div>
            </div>
            <MovePreview />
          </Chapter>
        </main>
        {active < chapters.length - 1 && (
          <button
            type="button"
            className="biz-btn accent biz-next-sticky"
            aria-label={`Next: ${chapters[active + 1].toLowerCase()}`}
            onClick={() => document.getElementById(`ch${active + 2}`)?.scrollIntoView({ block: "start" })}
          >
            Next
            <svg width="14" height="14" viewBox="0 0 16 16" aria-hidden="true" fill="none" stroke="currentColor" strokeWidth="1.8"><path d="M3 8h10M9 4l4 4-4 4" /></svg>
          </button>
        )}
        <nav aria-label="Chapter position" className="biz-dots">
          {chapters.map((t, i) => (
            <a key={t} href={`#ch${i + 1}`} aria-label={`${i + 1}. ${t}`} aria-current={active === i ? "step" : undefined} />
          ))}
        </nav>
      </div>
    </div>
  );
}

// The app preview in chapter 7. The switches work: a part switched on is
// made in Thailand. Only the full plan (all four China parts) is backed by an
// earlier ruling (N345938), so only that shows the Thailand label; any other
// mix says it isn't backed yet rather than guessing.
function MovePreview() {
  const movable = parts.filter((p) => !p.home).map((p) => p.name);
  const [moved, setMoved] = useState<Set<string>>(() => new Set(movable));
  const all = movable.every((n) => moved.has(n));
  const none = moved.size === 0;
  const flip = (name: string) =>
    setMoved((prev) => {
      const next = new Set(prev);
      if (next.has(name)) next.delete(name);
      else next.add(name);
      return next;
    });
  return (
    <section aria-label="UndeLabs case preview" className="biz-card biz-app">
      <div className="biz-app-head">
        <span style={{ fontWeight: 500 }}>Heat gun, 12.5 A</span>
        <span style={{ color: "var(--dim)" }}>Put together in Thailand</span>
        <span className="mono" style={{ marginLeft: "auto", fontSize: 12, color: "var(--dim)" }}>Example · checked in 4.6 seconds</span>
      </div>
      <div className="biz-app-body">
        <div className="biz-rows">
          <div className="biz-row head"><span>Part</span><span>Made in</span><span style={{ textAlign: "right" }}>Move to Thailand</span></div>
          {parts.map((p) => {
            const th = p.home || moved.has(p.name);
            return (
              <div key={p.name} className="biz-row">
                <span>{p.name}</span>
                <span><span className={`biz-tag ${th ? "th" : "cn"}`}>{th ? "TH" : "CN"}</span></span>
                {p.home ? (
                  <span style={{ justifySelf: "end", fontSize: 12, color: "var(--dim)" }}>Already in Thailand</span>
                ) : (
                  <button type="button" role="switch" aria-checked={moved.has(p.name)} aria-label={`Move ${p.name.toLowerCase()} to Thailand`} onClick={() => flip(p.name)} className={`biz-switch${moved.has(p.name) ? " on" : ""}`} />
                )}
              </div>
            );
          })}
        </div>
        <div className="biz-result" aria-live="polite">
          {all ? (
            <>
              <span style={{ fontSize: 13, color: "var(--dim)" }}>Likely country after the change</span>
              <span className="biz-stamp" style={{ color: "var(--ok)", fontSize: 20, alignSelf: "flex-start" }}>MADE IN THAILAND</span>
              <span style={{ display: "flex", alignItems: "baseline", gap: 12 }}>
                <s className="mono" style={{ fontSize: 15, color: "var(--dim)" }}>≈41.7%</s>
                <span className="mono" style={{ fontSize: 32 }}>≈16.7%</span>
                <span style={{ fontSize: 13, color: "var(--dim)" }}>import tax</span>
              </span>
              <span style={{ fontSize: 14, lineHeight: "20px" }}>Backed by a past decision on a similar product</span>
            </>
          ) : none ? (
            <>
              <span style={{ fontSize: 13, color: "var(--dim)" }}>Counts as today</span>
              <span className="biz-stamp" style={{ color: "var(--fail)", fontSize: 20, alignSelf: "flex-start" }}>MADE IN CHINA</span>
              <span style={{ display: "flex", alignItems: "baseline", gap: 12 }}>
                <span className="mono" style={{ fontSize: 32 }}>≈41.7%</span>
                <span style={{ fontSize: 13, color: "var(--dim)" }}>import tax</span>
              </span>
              <span style={{ fontSize: 14, lineHeight: "20px" }}>The main parts still come from China</span>
            </>
          ) : (
            <>
              <span style={{ fontSize: 13, color: "var(--dim)" }}>Likely country with this mix</span>
              <span className="biz-stamp" style={{ color: "var(--dim)", fontSize: 20, alignSelf: "flex-start" }}>NOT CHECKED YET</span>
              <span style={{ fontSize: 14, lineHeight: "20px" }}>No past decision backs this mix. Check it to see the likely country</span>
              <Link href="/business/check" className="biz-link" style={{ fontSize: 14 }}>Check this mix</Link>
            </>
          )}
        </div>
      </div>
    </section>
  );
}

function Chapter({ i, stack, children }: { i: number; stack?: boolean; children: ReactNode }) {
  return (
    <section id={`ch${i + 1}`} data-i={i} aria-label={chapters[i]} className={`biz-ch${stack ? " stack" : ""}`}>
      {children}
    </section>
  );
}

function Text({ n, title, sub, wide, children }: { n: number; title: ReactNode; sub: string; wide?: boolean; children?: ReactNode }) {
  return (
    <div className="biz-text" style={wide ? { flex: 1, minWidth: 320 } : undefined}>
      <span className="biz-eyebrow">
        <span className="mono">0{n}</span>
        {chapters[n - 1]}
      </span>
      <h2>{title}</h2>
      <p className="biz-sub">{sub}</p>
      {children}
    </div>
  );
}

// "Next" scrolls the story to the following chapter.
// Next lives once, outside the chapters (sticky, bottom right); a chapter's
// Actions only carry its secondary link.
function Actions({ secondary }: { next?: string; secondary?: ReactNode }) {
  return secondary ? <div className="biz-actions">{secondary}</div> : null;
}

// Chapter 2: the heat gun's five parts, drawn from the 3D model (renders in
// public/biz/parts). Final assembly is a step, not a part.
const parts3d = [
  { k: "motor", name: "Motor and fan", cn: true },
  { k: "pcb", name: "Circuit board", cn: true },
  { k: "switch", name: "Switch", cn: true },
  { k: "cord", name: "Power cord", cn: true },
  { k: "housing", name: "Housing", cn: false },
];

// Chapter 3: the gun after the change, with a switch to see it with its
// China parts again, so the difference is plain.
function AfterGun() {
  const [after, setAfter] = useState(true);
  const flip = () => setAfter((a) => !a);
  return (
    <figure className="biz-after">
      <BusinessGun3D after={after} compact onToggle={flip} />
      <button type="button" className="sr-only" onClick={flip}>{after ? "Show it with its China parts" : "Show it after the change"}</button>
      <figcaption aria-live="polite">
        <span className={`biz-stamp-th${after ? "" : " cn"}`}>{after ? "LIKELY MADE IN THAILAND" : "MADE IN CHINA"}</span>
        <span className="biz-after-tax">import tax <span className={`mono${after ? "" : " cn"}`}>{after ? "≈16.7%" : "≈41.7%"}</span></span>
        {after && <span className="biz-after-note"><span className="biz-tag th">TH</span>Housing was already in Thailand</span>}
      </figcaption>
    </figure>
  );
}

function MoveRow({ k, name }: { k: string; name: string }) {
  return (
    <>
      <div className="biz-move-row was">
        {/* eslint-disable-next-line @next/next/no-img-element */}
        <img src={`/biz/parts/${k}.png`} alt="" />
        <span>{name}</span>
        <span className="biz-tag cn">CN</span>
      </div>
      <svg className="biz-move-arrow" width="40" height="14" viewBox="0 0 40 14" aria-hidden="true" fill="none" stroke="var(--ok)" strokeWidth="1.6"><path d="M2 7h34M30 2l6 5-6 5" /></svg>
      <div className="biz-move-row">
        {/* eslint-disable-next-line @next/next/no-img-element */}
        <img src={`/biz/parts/${k}-th.png`} alt="" />
        <span>{name}<span className="sr-only">: moves from China to Thailand</span></span>
        <span className="biz-tag th">TH</span>
      </div>
    </>
  );
}

function PartTile({ k, name, cn }: { k: string; name: string; cn: boolean }) {
  return (
    <figure className={`biz-part3d ${cn ? "cn" : "th"}`}>
      {/* eslint-disable-next-line @next/next/no-img-element */}
      <img src={`/biz/parts/${k}.png`} alt="" />
      <figcaption>
        {name}
        <span className={`biz-tag ${cn ? "cn" : "th"}`}>{cn ? "CN" : "TH"}</span>
      </figcaption>
    </figure>
  );
}

// Chapter 5 (canvas 5C): the 2026 official decision in front of the 2022
// one. Clicking the card behind brings it to the front.
const decisions = [
  { year: "2026", ref: "Official decision N357771 · 2026", fact: "Motor, fan, circuit board and cord now made in Thailand", stamp: "MADE IN: THAILAND", th: true },
  { year: "2022", ref: "Official decision N328954 · 2022", fact: "Motor, circuit board, switch and cord from China", stamp: "MADE IN: CHINA", th: false },
];

function Decisions() {
  const [front, setFront] = useState("2026");
  return (
    <div className="biz-visual biz-decisions">
      {decisions.map((d) => {
        const isFront = d.year === front;
        return (
          <button
            key={d.year}
            type="button"
            className={`biz-dec ${isFront ? "front" : "back"}`}
            aria-pressed={isFront}
            aria-label={isFront ? `${d.ref}: ${d.stamp}` : `Bring the ${d.year} decision to the front`}
            onClick={() => setFront(d.year)}
          >
            <span className="biz-dec-ref mono">{d.ref}</span>
            {/* eslint-disable-next-line @next/next/no-img-element */}
            <img src={`/biz/parts/gun-${d.th ? "th" : "cn"}.png`} alt="" />
            <span className="biz-dec-fact">{d.fact}</span>
            <span className={`biz-stamp-th${d.th ? "" : " cn"}`}>{d.stamp}</span>
          </button>
        );
      })}
      <p className="biz-dec-hint">Click the card behind to compare</p>
    </div>
  );
}

const parts: { name: string; home?: boolean; icon: ReactNode }[] = [
  { name: "Motor and fan", icon: <><circle cx="60" cy="60" r="40" /><circle cx="60" cy="60" r="8" /><path d="M60 52 C60 34 76 28 84 36 M68 60 C86 60 92 76 84 84 M60 68 C60 86 44 92 36 84 M52 60 C34 60 28 44 36 36" /></> },
  { name: "Circuit board", icon: <><rect x="16" y="28" width="88" height="64" rx="4" /><rect x="30" y="42" width="24" height="20" rx="2" /><rect x="64" y="42" width="14" height="14" rx="2" /><path d="M30 76 h60 M64 66 h26 M86 42 v14" /></> },
  { name: "Switch", icon: <><rect x="36" y="40" width="48" height="40" rx="6" /><rect x="48" y="48" width="24" height="12" rx="3" /><path d="M44 80 v12 M76 80 v12" /></> },
  { name: "Power cord", icon: <><path d="M20 90 C20 60 50 60 50 80 C50 100 80 100 80 70 C80 44 60 40 60 28" /><rect x="52" y="12" width="16" height="16" rx="3" /><path d="M56 12 v-6 M64 12 v-6" /></> },
  { name: "Housing", home: true, icon: <><path d="M14 48 a12 12 0 0 1 12 -12 h56 v48 h-56 a12 12 0 0 1 -12 -12z" /><path d="M82 46 h22 v28 h-22" /><path d="M40 84 l-8 26 h18 l8 -26" /></> },
  { name: "Final assembly", home: true, icon: <><path d="M30 90 l40 -40" /><path d="M66 46 l12 -12 l8 8 l-12 12z" /><path d="M24 96 l8 -8 l6 6 l-8 8z" /></> },
];

// Duty drawn like a dimension on a drawing: 0 to 50%, y = 520 − pct × 9.2.
function DutyRuler() {
  const ticks = [0, 10, 20, 30, 40, 50];
  return (
    <svg viewBox="0 0 520 600" width="100%" role="img" aria-label="Import tax on a scale from 0 to 50 percent. Made in China about 41.7 percent, Made in Thailand about 16.7 percent, about 25 points apart">
      <g fontFamily="var(--font-paper-mono), monospace" fontSize="11" fill="var(--dim)">
        <path d="M60 60 V520" stroke="var(--ink)" strokeWidth="1.5" />
        {ticks.map((t) => (
          <g key={t}>
            <path d={`M52 ${520 - t * 9.2} h8`} stroke="var(--ink)" strokeWidth="1.5" />
            <text x="44" y={524 - t * 9.2} textAnchor="end">{t === 50 ? "50%" : t}</text>
          </g>
        ))}
      </g>
      <path d="M60 136 H300" stroke="var(--fail)" strokeWidth="3" />
      <path d="M60 366 H300" stroke="var(--ok)" strokeWidth="3" />
      <g stroke="var(--dimension)" fill="var(--dimension)">
        <path d="M230 142 V360" fill="none" />
        <path d="M230 140 l-5 10 h10z" />
        <path d="M230 362 l-5 -10 h10z" />
      </g>
      <text x="242" y="256" fontFamily="var(--font-paper-mono), monospace" fontSize="15" fill="var(--dimension)">≈25 points</text>
      <text x="316" y="112" fontSize="14" fill="var(--dim)">Made in China</text>
      <text x="312" y="160" fontFamily="var(--font-paper-mono), monospace" fontSize="56" fontWeight="300" fill="var(--fail)">≈41.7%</text>
      <text x="316" y="342" fontSize="14" fill="var(--dim)">Made in Thailand</text>
      <text x="312" y="390" fontFamily="var(--font-paper-mono), monospace" fontSize="56" fontWeight="300" fill="var(--ok)">≈16.7%</text>
    </svg>
  );
}
