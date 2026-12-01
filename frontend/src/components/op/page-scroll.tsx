"use client";

import { useCallback, useEffect, useRef, useState } from "react";

// The page's scrollbar (canvas "Scrollbar", option C with a stretch, 1 Dec):
// a blue bar on a pale hairline on the right edge, as long as the share of
// the page on screen, so the hairline left below it is what is left to read.
// It moves like an inchworm: the leading end stretches to the new place and
// holds a moment, then the trailing end follows until the bar is its own
// length again. Drag the bar, or click the hairline to glide there; the
// browser's own bar is hidden (globals.css). Keyboard, wheel and touch
// scrolling are the browser's own, so this is a pointer aid and hidden from
// screen readers.
const TRACK = 100; // px (shorter, 1 Dec)
const MIN_BAR = 18;

type Dir = "down" | "up" | "drag";

export function PageScroll() {
  // p: how far down (0-1); v: how much of the page is on screen (0-1).
  const [state, setState] = useState<{ on: boolean; p: number; v: number; dir: Dir }>({ on: false, p: 0, v: 1, dir: "down" });
  const track = useRef<HTMLDivElement>(null);
  const dragging = useRef(false);

  const measure = useCallback(() => {
    const doc = document.scrollingElement ?? document.documentElement;
    const max = doc.scrollHeight - window.innerHeight;
    // Pages with their own dots (the home story) or nothing to scroll: none.
    const own = Boolean(document.querySelector(".biz-dots"));
    const on = max > 8 && !own;
    const p = on ? Math.min(1, Math.max(0, window.scrollY / max)) : 0;
    const v = Math.min(1, window.innerHeight / doc.scrollHeight);
    setState((s) => {
      if (s.on === on && Math.abs(s.p - p) < 0.001 && Math.abs(s.v - v) < 0.001) return s;
      const dir: Dir = dragging.current ? "drag" : p > s.p ? "down" : p < s.p ? "up" : s.dir;
      return { on, p, v, dir };
    });
  }, []);

  useEffect(() => {
    const first = requestAnimationFrame(measure);
    const ro = new ResizeObserver(measure);
    ro.observe(document.body);
    window.addEventListener("scroll", measure, { passive: true });
    window.addEventListener("resize", measure);
    return () => {
      cancelAnimationFrame(first);
      ro.disconnect();
      window.removeEventListener("scroll", measure);
      window.removeEventListener("resize", measure);
    };
  }, [measure]);

  const bar = Math.max(MIN_BAR, Math.round(TRACK * state.v));
  const scrollToFraction = (f: number, smooth: boolean) => {
    const doc = document.scrollingElement ?? document.documentElement;
    const max = doc.scrollHeight - window.innerHeight;
    window.scrollTo({ top: Math.round(Math.min(1, Math.max(0, f)) * max), behavior: smooth ? "smooth" : "auto" });
  };
  const fractionAt = (clientY: number) => {
    const r = track.current?.getBoundingClientRect();
    if (!r) return 0;
    return (clientY - r.top - bar / 2) / (r.height - bar);
  };

  if (!state.on) return null;
  const top = Math.round(state.p * (TRACK - bar));
  return (
    <div
      ref={track}
      aria-hidden="true"
      className="page-scroll"
      style={{ height: TRACK }}
      onPointerDown={(e) => {
        // No text selection while dragging the bar.
        e.preventDefault();
        const onBar = (e.target as HTMLElement).classList.contains("page-scroll-pill");
        dragging.current = onBar;
        e.currentTarget.setPointerCapture(e.pointerId);
        // The bar drags; a click on the hairline glides there.
        scrollToFraction(fractionAt(e.clientY), !onBar);
      }}
      onPointerMove={(e) => {
        if (dragging.current && e.buttons) scrollToFraction(fractionAt(e.clientY), false);
      }}
      onPointerUp={() => (dragging.current = false)}
      onPointerCancel={() => (dragging.current = false)}
    >
      <span className="page-scroll-track" />
      {/* Its two ends move apart: top and bottom, not top and height. */}
      <span className="page-scroll-pill" data-dir={state.dir} style={{ top, bottom: TRACK - top - bar }} />
    </div>
  );
}
