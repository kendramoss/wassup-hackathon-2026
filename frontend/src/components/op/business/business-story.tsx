"use client";

// The business view (/business): seven chapters, one per scroll, beside a
// fixed panel that keeps what Unde is in view (the left fifth of the page).
// Numbers come from docs/NUMBERS.md: duty ≈41.7% vs ≈16.7% (DUTY-SOURCES,
// product-specific), 340 of 377 held-out rulings right, 96.0% when sure,
// p50 4.6 s. The money row is the illustrative fixture ($500k / $180k).
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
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

  // When the panel opens or closes, the right-side visuals land in new
  // places that are not just the chapter's own slide (a centred card moves
  // half as far). Glide each one from where it was, on the panel's curve.
  useEffect(() => {
    // Every element in the chapters on screen, except the
    // 3D heat gun (it glides itself) and the pinned buttons.
    const pick = () =>
      [...document.querySelectorAll<HTMLElement>(".biz-story > .biz-ch")]
        .filter((c) => { const r = c.getBoundingClientRect(); return r.bottom > 0 && r.top < window.innerHeight; })
        .flatMap((c) => [...c.querySelectorAll<HTMLElement | SVGSVGElement>("*")])
        .filter((e) => (e instanceof HTMLElement || e instanceof SVGSVGElement) && !e.querySelector(".biz-gun3d") && !e.closest(".biz-gun3d, .biz-ch1-acts"))
        // A tag inside a line of text moves with its text, not on its own
        // (in a flex or grid box each piece is laid out on its own, so it can).
        .filter((e) => {
          const up = e.parentElement;
          if (!up || /flex|grid/.test(getComputedStyle(up).display)) return true;
          return ![...up.childNodes].some((n) => n.nodeType === 3 && n.textContent?.trim());
        });
    const mid = (e: Element) => { const r = e.getBoundingClientRect(); return [r.left, r.left + r.width / 2, r.top]; };
    // A box that changes width glides by the point its content hangs from:
    // its middle when the content is centred, its left edge otherwise, and
    // its top edge.
    const centred = (e: Element) => {
      const cs = getComputedStyle(e);
      return cs.textAlign === "center" || (cs.display.includes("flex") ? (cs.flexDirection.startsWith("column") ? cs.alignItems === "center" : cs.justifyContent === "center") : false);
    };
    let pending: (() => void) | null = null;
    const onAfter = () => { const p = pending; pending = null; p?.(); };
    const onBefore = () => {
      if (window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;
      const els = pick();
      const was = new Map(els.map((e) => { e.getAnimations().forEach((a) => { if (a.id === "biz-flip") a.cancel(); }); return [e, mid(e)] as const; }));
      pending = () => {
        const moved = new Map<Element, [number, number]>();
        const now = new Map(els.map((e) => [e, mid(e)] as const));
        for (const e of els) {
          const o = was.get(e), n = now.get(e)!;
          if (!o) continue;
          // Subtract what the nearest moved ancestor already contributes.
          let up = e.parentElement, px = 0, py = 0;
          while (up) { const m = moved.get(up); if (m) { [px, py] = m; break; } up = up.parentElement; }
          const dx = centred(e) ? o[1] - n[1] : o[0] - n[0], dy = o[2] - n[2];
          moved.set(e, [dx, dy]);
          const kx = dx - px, ky = dy - py;
          if (Math.abs(kx) < 1 && Math.abs(ky) < 1) continue;
          const a = e.animate([{ translate: `${kx}px ${ky}px` }, { translate: "0 0" }], { duration: 600, easing: "cubic-bezier(0.65, 0, 0.35, 1)" });
          a.id = "biz-flip";
        }
      };
    };
    window.addEventListener("biz-before-layout", onBefore);
    window.addEventListener("biz-after-layout", onAfter);
    return () => { window.removeEventListener("biz-before-layout", onBefore); window.removeEventListener("biz-after-layout", onAfter); };
  }, []);

  // Tell the glides the new layout is in, before the browser paints it.
  useLayoutEffect(() => { window.dispatchEvent(new Event("biz-after-layout")); }, [sideOpen]);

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
              <BusinessGun3D after={false} alive />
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
              <p className="biz-fine">Example amounts. Enter your own. A customs broker confirms the tax rate</p>
            </Text>
            <div className="biz-visual biz-taxcard-wrap">
              <section className="biz-taxcard" aria-label="Import tax on one heat gun, today and after the change">
                <header>
                  <span>Import tax on the heat gun</span>
                  <span className="mono">for every $100 sold</span>
                </header>
                <div className="biz-taxgrid">
                  <span />
                  <span className="h">Today</span>
                  <span className="h">After the change</span>
                  <span className="k">Made in</span>
                  <span>China</span>
                  <span>Thailand</span>
                  <span className="k">Import tax</span>
                  <span className="mono">≈41.7%</span>
                  <span className="mono after">≈16.7%</span>
                  <span className="k">Tax you pay</span>
                  <span className="mono big was">$41.70</span>
                  <span className="mono big after">$16.70</span>
                </div>
                <footer>
                  <span>You pay <b>$25 less</b> tax on every $100</span>
                  <span className="biz-stamp-th">LIKELY MADE IN THAILAND</span>
                </footer>
              </section>
              <p className="biz-year-h">Over a year, with example amounts</p>
              <div className="biz-year">
                {[
                  ["Tax you save", 500, "$500k", ""],
                  ["Extra cost of making it in Thailand", 180, "−$180k", "cost"],
                  ["You keep", 320, "$320k", "keep"],
                ].map(([label, v, text, cls]) => (
                  <div key={label as string} className={`biz-year-row ${cls}`}>
                    <span>{label}</span>
                    <span className="bar" style={{ width: `${((v as number) / 500) * 100}%` }} />
                    <span className="mono">{text}</span>
                  </div>
                ))}
              </div>
            </div>
          </Chapter>

          <Chapter i={4}>
            <Text n={5} title="The real maker did this, and it worked" sub="2022: counted as made in China. Then the maker moved most of these parts. 2026: counted as made in Thailand.">
              <dl className="biz-figs">
                <dt>Right on past official decisions</dt>
                <dd className="mono">340 of 377</dd>
                <dt>Right when UndeLabs is sure</dt>
                <dd className="mono">96%</dd>
              </dl>
              <Actions next="Next: for brokers" secondary={<Link href="/technical/accuracy" className="biz-link">See the full test</Link>} />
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

          <Chapter i={6}>
            <Text n={7} title="Check your product" sub="Pick the country you import into. List your parts. See your country and how to change it">
              <div className="biz-ch7-cta">
                <Link href="/business/check" className="biz-btn accent">Check my product</Link>
                <Link href={tour} className="biz-link">Open the heat gun example</Link>
              </div>
            </Text>
            <StartCard />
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

// Chapter 7 (canvas 7A): the first step of the check, as the invitation.
// It starts the real check at /business/check with what was entered.
const markets = ["United States", "Canada", "Mexico"];

function StartCard() {
  const router = useRouter();
  const [product, setProduct] = useState("");
  const [market, setMarket] = useState(markets[0]);
  // Hand what was entered to the real check through its saved draft.
  const go = () => {
    const code = { "United States": "us", Canada: "ca", Mexico: "mx" }[market] ?? "us";
    try {
      const key = "unde.business-check.draft";
      const prev = JSON.parse(sessionStorage.getItem(key) ?? "null") as { parts?: unknown[]; assembly?: string } | null;
      sessionStorage.setItem(key, JSON.stringify({ name: product.trim(), markets: [code], parts: Array.isArray(prev?.parts) ? prev.parts : [], assembly: prev?.assembly ?? "" }));
    } catch {
      // Private mode: the check simply starts empty.
    }
    router.push("/business/check");
  };
  return (
    <form className="biz-visual biz-start" aria-label="Start a check" onSubmit={(e) => { e.preventDefault(); go(); }}>
      <span className="biz-start-step mono">Step 1 of 2</span>
      <h3>Your product</h3>
      <label className="biz-start-field">
        <span>Product</span>
        <input value={product} onChange={(e) => setProduct(e.target.value)} placeholder="e.g. Heat gun, 12.5 A" />
      </label>
      <fieldset className="biz-start-field">
        <legend>Country you import into</legend>
        <div className="biz-start-chips">
          {markets.map((m) => (
            <button key={m} type="button" aria-pressed={market === m} onClick={() => setMarket(m)}>{m}</button>
          ))}
          <Link href="/business/check">More</Link>
        </div>
      </fieldset>
      <div className="biz-start-field">
        <span>Parts list</span>
        <button type="submit" className="biz-start-drop">Drop a parts list (CSV, Excel or PDF)<small>or type the parts in the next step</small></button>
      </div>
      <div className="biz-start-foot"><button type="submit" className="biz-btn accent">Next: your parts</button></div>
    </form>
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

