"use client";

// The business view (/business): seven chapters, one per scroll, beside a
// fixed panel that keeps what Unde is in view (the left fifth of the page).
// Numbers come from docs/NUMBERS.md: duty ≈41.7% vs ≈16.7% (DUTY-SOURCES,
// product-specific), 340 of 377 held-out rulings right, 96.0% when sure,
// p50 4.6 s. The money row is the illustrative fixture ($500k / $180k).
import Link from "next/link";
import { useRouter } from "next/navigation";
import { Fragment, useEffect, useRef, useState, type ReactNode } from "react";
import { BusinessBar } from "./business-bar";
import { BusinessGun3D } from "./business-gun-3d";
import { useDemoLinks } from "../demo-links";
import "./business.css";

// Plain, literal words (DESIGN.md principle 5): one fast read, headlines of
// 8 words or fewer, customs never the subject, Trust and Brokers kept.
// Safari (every iPad browser, and Safari on a Mac) lays out and measures a
// CSS zoom differently from Chrome: the fit below shrank chapters 4 to 7 into
// narrow columns with lines drawn over each other on an iPad (4 Dec). There
// the fit scales with a transform instead, which every browser measures the
// same way. ?fit=transform forces it, to check this path in Chrome.
function zoomFits(): boolean {
  if (new URLSearchParams(window.location.search).get("fit") === "transform") return false;
  const ua = navigator.userAgent;
  const ios = /iP(ad|hone|od)/.test(ua) || (/Macintosh/.test(ua) && navigator.maxTouchPoints > 1);
  const safari = /AppleWebKit/.test(ua) && !/Chrome|Chromium|Edg|OPR/.test(ua);
  return !(ios || safari);
}

const chapters = ["The problem", "The main parts", "The change", "The savings", "Why trust it", "For brokers", "Try it"];

export function BusinessStory() {
  const story = useRef<HTMLDivElement>(null);
  const [active, setActive] = useState(0);

  // Each chapter is one screen tall. When a short or zoomed-in window gives
  // a chapter less room than its content needs, shrink the content to fit
  // instead of cutting it off or needing an extra scroll.
  useEffect(() => {
    const el = story.current;
    if (!el) return;
    const zoom = zoomFits();
    // Scale a part of a chapter: CSS zoom where it fits, else a transform.
    // A transform keeps the box's size, so the text scales from its left edge
    // and a picture from its centre, then moves by data-dx (set below) into
    // the middle of the room right of the text.
    const scale = (c: HTMLElement, k: number) => {
      if (zoom) { c.style.zoom = String(k); return; }
      c.dataset.k = String(k);
      const dx = parseFloat(c.dataset.dx || "0");
      c.style.transform = k === 1 && !dx ? "" : `translateX(${dx}px) scale(${k})`;
      c.style.transformOrigin = c.matches(".biz-text") ? "left center" : "center";
    };
    const scaleOf = (c: HTMLElement) =>
      zoom ? parseFloat(c.style.zoom || getComputedStyle(c).zoom) || 1 : parseFloat(c.dataset.k || "1");
    const fit = () => {
      const wide = window.matchMedia("(min-width: 1024px)").matches;
      // The chapter 1 heat gun sets the size of every chapter's right side:
      // the whole right column wide and the screen height less 243px tall.
      // Fixed-size pictures (chapters 4 to 7) scale up or down to fill that
      // same box, so no chapter looks smaller than the first.
      const box = el.querySelector<HTMLElement>("#ch1 .biz-visual")?.getBoundingClientRect();
      for (const ch of el.querySelectorAll<HTMLElement>(":scope > .biz-ch")) {
        const kids = [...ch.children].filter((c): c is HTMLElement => c instanceof HTMLElement && !c.matches(".biz-ch1-acts, .biz-actions"));
        kids.forEach((c) => { c.style.zoom = ""; c.style.transform = ""; c.style.transformOrigin = ""; c.style.width = ""; c.style.justifySelf = ""; delete c.dataset.k; delete c.dataset.dx; });
        if (!wide) continue;
        const pic = ch.id !== "ch1" ? ch.querySelector<HTMLElement>(":scope > .biz-visual:not(figure)") : null;
        if (pic && box && box.width > 0) {
          // Measure what is drawn, not the box around it (some boxes are the
          // full column wide with the drawing centred inside).
          let l = Infinity, t = Infinity, r = -Infinity, b = -Infinity;
          for (const d of pic.querySelectorAll<HTMLElement>("*")) {
            const q = d.getBoundingClientRect();
            if (q.width < 2 || q.height < 2) continue;
            l = Math.min(l, q.left); t = Math.min(t, q.top); r = Math.max(r, q.right); b = Math.max(b, q.bottom);
          }
          const w = r - l, own = pic.getBoundingClientRect().width;
          // Never more than 1.3x, so the text in it stays near the page's own size.
          const k = Math.min(1.3, box.width / w, box.height / (b - t));
          if (Number.isFinite(k) && Math.abs(k - 1) > 0.01) {
            // Shrink the box to the drawing first, so the scaled box still
            // fits the column, then centre it there.
            if (w < own - 1) { pic.style.width = `${Math.ceil(w)}px`; pic.style.justifySelf = "center"; }
            scale(pic, k);
            if (!zoom) {
              // The scaled picture's centre goes to the middle of the room
              // between the text and the chapter's right padding.
              const text = ch.querySelector<HTMLElement>(":scope > .biz-text")?.getBoundingClientRect();
              const cr = ch.getBoundingClientRect(), q = pic.getBoundingClientRect();
              const from = text ? text.right + 24 : cr.left, to = cr.right - parseFloat(getComputedStyle(ch).paddingRight);
              pic.dataset.dx = String(Math.round((from + to) / 2 - (q.left + q.right) / 2));
              scale(pic, k);
            }
          }
        }
        const cs = getComputedStyle(ch);
        const room = ch.clientHeight - parseFloat(cs.paddingTop) - parseFloat(cs.paddingBottom);
        // Some parts already have a CSS zoom for narrow windows; scale on top of it.
        const base = kids.map(scaleOf);
        let k = 1;
        for (let n = 0; n < 3; n++) {
          const bb = kids.map((c) => c.getBoundingClientRect());
          const need = Math.max(...bb.map((b) => b.bottom)) - Math.min(...bb.map((b) => b.top));
          if (need <= room + 1) break;
          k *= room / need;
          kids.forEach((c, j) => scale(c, base[j] * k));
        }
      }
    };
    fit();
    document.fonts?.ready.then(fit);
    const ro = new ResizeObserver(fit);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  // Page Down, Page Up, Space, Home and End move exactly one chapter (or to
  // the first or last), so a chapter always lands centred on screen. The
  // browser's own step is a bit less than a screen, which the snap then
  // pulls back to the same chapter.
  useEffect(() => {
    const el = story.current;
    if (!el) return;
    // A quick second press counts from where the first one is going.
    let goal = -1, goalAt = 0;
    const onKey = (e: KeyboardEvent) => {
      if (e.defaultPrevented || e.altKey || e.ctrlKey || e.metaKey) return;
      const t = e.target as HTMLElement | null;
      if (t?.closest("input, textarea, select, [contenteditable=\"true\"]")) return;
      if (e.key === " " && t?.closest("button, a, [role=button]")) return;
      if (getComputedStyle(el).overflowY !== "auto") return;
      const chs = [...el.querySelectorAll<HTMLElement>(":scope > .biz-ch")];
      const now = goal >= 0 && performance.now() - goalAt < 700 ? goal : chs.reduce((b, c, i) => (Math.abs(c.offsetTop - el.scrollTop) < Math.abs(chs[b].offsetTop - el.scrollTop) ? i : b), 0);
      const step = e.key === "PageDown" || (e.key === " " && !e.shiftKey) ? 1 : e.key === "PageUp" || (e.key === " " && e.shiftKey) ? -1 : 0;
      const to = e.key === "Home" ? 0 : e.key === "End" ? chs.length - 1 : step ? Math.min(chs.length - 1, Math.max(0, now + step)) : -1;
      if (to < 0) return;
      e.preventDefault();
      goal = to;
      goalAt = performance.now();
      el.scrollTo({ top: chs[to].offsetTop });
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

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


  // "Open the heat gun example" (and Examples in the top bar) go straight to the pinned case's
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

      {/* No side panel and no chapter numbers: the dots on the right show the chapter. */}
      <div className="biz-shell side-closed">
        <main ref={story} className="biz-story" id="main">
          <Chapter i={0}>
            <Text n={1} title="This product pays China’s import tax" sub="It is put together in Thailand. But its main parts come from China, so it counts as made in China">
              <div className="biz-tax">
                <span className="mono">≈41.7%</span>
                <span>import tax into the U.S. today</span>
              </div>
            </Text>
            <figure className="biz-visual" style={{ margin: 0 }}>
              <BusinessGun3D after={false} apart sway />
            </figure>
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
                <h3><span className="biz-tag cn" role="img" aria-label="China">CN</span>Made in China · 4 parts</h3>
                <div className="biz-split-grid">
                  {parts3d.filter((p) => p.cn).map((p) => <PartTile key={p.k} {...p} />)}
                </div>
              </section>
              <section aria-label="Made in Thailand">
                <h3><span className="biz-tag th" role="img" aria-label="Thailand">TH</span>Made in Thailand · 1 part</h3>
                <div className="biz-split-grid one">
                  {parts3d.filter((p) => !p.cn).map((p) => <PartTile key={p.k} {...p} />)}
                </div>
                <p className="biz-step"><span className="biz-tag th" role="img" aria-label="Thailand">TH</span>Put together in Thailand</p>
              </section>
            </div>
          </Chapter>

          <Chapter i={2}>
            <Text n={3} title="Make all parts in Thailand" sub="Then it likely counts as made in Thailand. A similar product got this answer in a past official decision" />
            <Actions next="Next: the savings" />
            <MoveAndGun />
          </Chapter>

          <Savings />

          <Chapter i={4}>
            <Text n={5} title="The real maker did this, and it worked" sub="2022: counted as made in China. Then the maker moved most of these parts. 2026: counted as made in Thailand.">
              <dl className="biz-figs">
                <dt>Right on past official decisions</dt>
                <dd className="mono">340 of 377</dd>
                <dt>Right when UndeLabs is sure</dt>
                <dd className="mono">96%</dd>
              </dl>
              <Actions next="Next: for brokers" />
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
            {/* Chapter 6 (canvas 6Q, 1 Dec): the path as one line, a card under it for each step. */}
            <Handoff on={active === 5} />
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
// Chapter 4: the savings. It switches by itself between made in China and
// made in Thailand every few seconds (or on a click, which stops the
// switching); the % in the headline for that country is highlighted.
function Savings() {
  const [th, setTh] = useState(false);
  const [auto, setAuto] = useState(true);
  useEffect(() => {
    if (!auto || window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;
    const t = setInterval(() => setTh((v) => !v), 3000);
    return () => clearInterval(t);
  }, [auto]);
  const pick = (v: boolean) => { setAuto(false); setTh(v); };
  return (
    <Chapter i={3}>
            <Text n={4} title={<>Import tax drops from <span className={`biz-pct cn${th ? "" : " on"}`}>≈41.7%</span> to <span className={`biz-pct th${th ? " on" : ""}`}>≈16.7%</span></>} sub="25 points less tax on each heat gun sold in the U.S.">
              <p className="biz-fine">Example amounts. Enter your own. A customs broker confirms the tax rate</p>
            </Text>
            <div className="biz-visual biz-taxcard-wrap">
              <div className="biz-madein" aria-live="polite">
                <div className="biz-madein-switch" role="group" aria-label="Where it is made">
                  <button type="button" aria-pressed={!th} className="cn" onClick={() => pick(false)}>Made in China</button>
                  <button type="button" aria-pressed={th} className="th" onClick={() => pick(true)}>Made in Thailand</button>
                </div>
              </div>
              <section className={`biz-taxcard ${th ? "show-th" : "show-cn"}`} aria-label="Import tax on one heat gun, today and after the change">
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
                  <span className={`biz-stamp-th${th ? "" : " cn"}`}>{th ? "MADE IN THAILAND" : "MADE IN CHINA"}</span>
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
  );
}

// Chapter 3: the parts list and the heat gun share one state. The column
// that matches the gun shown is at full strength and the other is dimmed:
// the red (China) gun lights "Today · from China", the Thailand gun "After".
function MoveAndGun() {
  const [after, setAfter] = useState(true);
  return (
    <>
      <div className={`biz-move ${after ? "show-th" : "show-cn"}`}>
        <span className="biz-move-h was">Today · from China</span>
        <span className="biz-move-h now" style={{ gridColumn: 3 }}>After · made in Thailand</span>
        {parts3d.filter((p) => p.cn).map((p) => (
          <MoveRow key={p.k} {...p} />
        ))}
        <p className="biz-move-note">Based on past official decision N345938. A likely answer, not an official decision</p>
      </div>
      <AfterGun after={after} setAfter={setAfter} />
    </>
  );
}

function AfterGun({ after, setAfter }: { after: boolean; setAfter: (f: (a: boolean) => boolean) => void }) {
  const flip = () => setAfter((a) => !a);
  return (
    <figure className="biz-after">
      <BusinessGun3D after={after} compact sway onToggle={flip} />
      <button type="button" className="sr-only" onClick={flip}>{after ? "Show it with its China parts" : "Show it after the change"}</button>
      <figcaption aria-live="polite">
        <span className={`biz-stamp-th${after ? "" : " cn"}`}>{after ? "MADE IN THAILAND" : "MADE IN CHINA"}</span>
        <span className="biz-after-tax">import tax <span className={`mono${after ? "" : " cn"}`}>{after ? "≈16.7%" : "≈41.7%"}</span></span>
      </figcaption>
    </figure>
  );
}

// Chapter 7 (canvas 7A): the first step of the check, as the invitation.
// It starts the real check at /business/check with what was entered.
const markets = ["United States", "Canada", "Mexico"];

// Types an example product name letter by letter, deletes it, then types the
// next, as the field's example text.
const examples = ["Heat gun, 12.5 A", "LED desk lamp", "Electric kettle, 1.7 L", "Bluetooth speaker"];

function useTyping(words: string[]) {
  const [text, setText] = useState(words[0]);
  useEffect(() => {
    if (window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;
    let w = 0, i = words[0].length, del = true, t: ReturnType<typeof setTimeout>;
    const step = () => {
      if (del) {
        i -= 1;
        if (i <= 0) { del = false; w = (w + 1) % words.length; i = 0; }
      } else {
        i += 1;
      }
      setText(words[w].slice(0, Math.max(0, i)));
      const done = !del && i >= words[w].length;
      if (done) del = true;
      t = setTimeout(step, done ? 1600 : del ? 40 : 80);
    };
    t = setTimeout(step, 1600);
    return () => clearTimeout(t);
  }, [words]);
  return text;
}

function StartCard() {
  const router = useRouter();
  const [product, setProduct] = useState("");
  const [market, setMarket] = useState(markets[0]);
  const typed = useTyping(examples);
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
        <input value={product} onChange={(e) => setProduct(e.target.value)} placeholder={`e.g. ${typed}`} />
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
        <span className="biz-tag cn" role="img" aria-label="China">CN</span>
      </div>
      <svg className="biz-move-arrow" width="40" height="14" viewBox="0 0 40 14" aria-hidden="true" fill="none" stroke="var(--ok)" strokeWidth="1.6"><path d="M2 7h34M30 2l6 5-6 5" /></svg>
      <div className="biz-move-row now">
        {/* eslint-disable-next-line @next/next/no-img-element */}
        <img src={`/biz/parts/${k}-th.png`} alt="" />
        <span>{name}<span className="sr-only">: moves from China to Thailand</span></span>
        <span className="biz-tag th" role="img" aria-label="Thailand">TH</span>
      </div>
    </>
  );
}

function PartTile({ k, name, cn }: { k: string; name: string; cn: boolean }) {
  return (
    <figure className={`biz-part3d ${cn ? "cn" : "th"}`}>
      {/* The part itself in 3D, turning all the way round. */}
      <div className="biz-part3d-stage"><BusinessGun3D after={false} solo={k} showLabels={false} /></div>
      <figcaption>
        {name}
        <span className={`biz-tag ${cn ? "cn" : "th"}`} role="img" aria-label={cn ? "China" : "Thailand"}>{cn ? "CN" : "TH"}</span>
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

// Chapter 6: the path from one check to an official decision. Each step has
// its own card under the path.
const handSteps = ["One check", "Ready request", "Your broker", "Official decision"];
function Handoff({ on }: { on: boolean }) {
  const [step, setStep] = useState(0);
  // While the chapter is in view, the cards step 1, 2, 3, 4, then start
  // again at 1, on repeat. A click on a step stops it there.
  const [hold, setHold] = useState(false);
  const [wasOn, setWasOn] = useState(on);
  if (on !== wasOn) {
    setWasOn(on);
    if (on) { setStep(0); setHold(false); }
  }
  useEffect(() => {
    if (!on || hold || window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;
    const t = setTimeout(() => setStep((s) => (s + 1) % handSteps.length), 3500);
    return () => clearTimeout(t);
  }, [on, hold, step]);
  const card = (i: number) => `biz-request${step === i ? " on" : ""}`;
  return (
    <div className="biz-visual biz-handoff">
      <ol className="biz-hand-path" aria-label="From one check to an official decision">
        {handSteps.map((t, i) => (
          <Fragment key={t}>
            {i > 0 && <li aria-hidden="true"><svg className={`biz-hand-arrow${step >= i ? " done" : ""}`} width="40" height="20" viewBox="0 0 40 20" aria-hidden="true" fill="none" stroke="var(--ok)" strokeWidth="1.6"><path d="M0 10h34M28 4l7 6-7 6" /></svg></li>}
            <li>
              <button type="button" className={`biz-hand-node${i >= 2 ? " strong" : ""}${step === i ? " req" : ""}`} aria-pressed={step === i} onClick={() => { setStep(i); setHold(true); }}>
                <b>{t}</b>
              </button>
            </li>
          </Fragment>
        ))}
      </ol>
      <div className="biz-hand-cards">
        <article className={card(0)} aria-label="One check" aria-hidden={step !== 0}>
          <span className="biz-request-kicker mono">Check · under a minute</span>
          <h3>Where is this heat gun made?</h3>
          <dl>
            <dt>Product</dt><dd>Heat gun, 12.5 A, 120 V</dd>
            <dt>Parts listed</dt><dd>Motor and fan, circuit board, switch, power cord, housing, and where each is made</dd>
            <dt>Likely country</dt><dd>Thailand</dd>
            <dt>Based on</dt><dd className="mono">N345938</dd>
          </dl>
          <p className="biz-request-sign">A likely answer, not an official decision</p>
          <div className="biz-request-foot">
            <span className="biz-stamp-th">LIKELY: THAILAND</span>
            <span className="biz-hand-then">Next, UndeLabs fills in the request</span>
          </div>
        </article>
        <article className={card(1)} aria-label="Draft request for a ruling" aria-hidden={step !== 1}>
          <span className="biz-request-kicker mono">Draft · 19 CFR Part 177</span>
          <h3>Request for a ruling on country of origin</h3>
          <dl>
            <dt>Product</dt><dd>Heat gun, 12.5 A, 120 V</dd>
            <dt>Parts made in</dt><dd>Thailand: motor and fan, circuit board, switch, power cord, housing</dd>
            <dt>Asked origin</dt><dd>Thailand</dd>
            <dt>Supported by</dt><dd className="mono">N345938</dd>
          </dl>
          <p className="biz-request-sign">Importer name and signature: <span>[your client]</span></p>
          <div className="biz-request-foot">
            <span className="biz-stamp-th">MADE IN THAILAND</span>
            <span className="biz-hand-then">Your broker checks it, signs, sends it to U.S. Customs</span>
          </div>
        </article>
        <article className={card(2)} aria-label="What your broker does" aria-hidden={step !== 2}>
          <span className="biz-request-kicker mono">Your customs broker</span>
          <h3>Checks the request and sends it</h3>
          <dl>
            <dt>Checks</dt><dd>The parts, where each is made, and the tariff code</dd>
            <dt>Adds</dt><dd>Your company name and signature</dd>
            <dt>Sends</dt><dd>The request to U.S. Customs</dd>
            <dt>Starts from</dt><dd>A filled draft, not a blank form</dd>
          </dl>
          <p className="biz-request-sign">UndeLabs does not replace your broker</p>
          <div className="biz-request-foot">
            <span className="biz-stamp-th">SENT TO U.S. CUSTOMS</span>
            <span className="biz-hand-then">Then U.S. Customs decides</span>
          </div>
        </article>
        <article className={card(3)} aria-label="Official decision" aria-hidden={step !== 3}>
          <span className="biz-request-kicker mono">U.S. Customs · official decision</span>
          <h3>The answer you can rely on</h3>
          <dl>
            <dt>Wait</dt><dd>About 21 days</dd>
            <dt>Decides</dt><dd>The country on the label, and so the import tax</dd>
            <dt>For this product</dt><dd>Customs said Thailand in 2026, after the maker moved these parts</dd>
            <dt>Decision</dt><dd className="mono">N357771</dd>
          </dl>
          <p className="biz-request-sign">Import tax: about 41.7% made in China, about 16.7% made in Thailand</p>
          <div className="biz-request-foot">
            <span className="biz-stamp-th">MADE IN THAILAND</span>
            <span className="biz-hand-then">Official, from U.S. Customs</span>
          </div>
        </article>
      </div>
    </div>
  );
}

function Decisions() {
  const [front, setFront] = useState("2026");
  // Switch the card in front every few seconds; pause while the pointer or
  // focus is on the cards.
  const [hold, setHold] = useState(false);
  useEffect(() => {
    if (hold || window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;
    const t = setInterval(() => setFront((f) => (f === "2026" ? "2022" : "2026")), 4000);
    return () => clearInterval(t);
  }, [hold]);
  return (
    <div className="biz-visual biz-decisions" onPointerEnter={() => setHold(true)} onPointerLeave={() => setHold(false)} onFocus={() => setHold(true)} onBlur={() => setHold(false)}>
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
      <p className="biz-dec-hint">The cards switch by themselves. Click one to bring it to the front</p>
    </div>
  );
}

