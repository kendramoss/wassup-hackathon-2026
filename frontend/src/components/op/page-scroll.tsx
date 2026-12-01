"use client";

import { useCallback, useEffect, useRef, useState } from "react";

// The page's scrollbar, drawn like the home page's chapter dots (1 Dec): a
// column of small dots on the right edge, with the blue pill as the thumb.
// Drag the pill or click a dot to scroll; the browser's own bar is hidden
// (globals.css). Keyboard, wheel and touch scrolling are the browser's own,
// so this is a pointer aid and hidden from screen readers.
const DOTS = 7;
const STEP = 24; // px from one dot to the next
const PILL = 18;

export function PageScroll() {
  const [state, setState] = useState<{ on: boolean; p: number }>({ on: false, p: 0 });
  const track = useRef<HTMLDivElement>(null);
  const dragging = useRef(false);

  const measure = useCallback(() => {
    const doc = document.scrollingElement ?? document.documentElement;
    const max = doc.scrollHeight - window.innerHeight;
    // Pages with their own dots (the home story) or nothing to scroll: none.
    const own = Boolean(document.querySelector(".biz-dots"));
    const on = max > 8 && !own;
    const p = on ? Math.min(1, Math.max(0, window.scrollY / max)) : 0;
    setState((s) => (s.on === on && Math.abs(s.p - p) < 0.001 ? s : { on, p }));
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

  const scrollToFraction = (f: number, smooth: boolean) => {
    const doc = document.scrollingElement ?? document.documentElement;
    const max = doc.scrollHeight - window.innerHeight;
    window.scrollTo({ top: Math.round(Math.min(1, Math.max(0, f)) * max), behavior: smooth ? "smooth" : "auto" });
  };
  const fractionAt = (clientY: number) => {
    const r = track.current?.getBoundingClientRect();
    if (!r) return 0;
    return (clientY - r.top - PILL / 2) / (r.height - PILL);
  };

  if (!state.on) return null;
  const height = (DOTS - 1) * STEP + PILL;
  return (
    <div
      ref={track}
      aria-hidden="true"
      className="page-scroll"
      style={{ height }}
      onPointerDown={(e) => {
        // No text selection while dragging the pill.
        e.preventDefault();
        dragging.current = true;
        e.currentTarget.setPointerCapture(e.pointerId);
        const t = e.target as HTMLElement;
        // A dot jumps smoothly; anywhere else on the track (the pill) drags.
        if (t.dataset.dot) scrollToFraction(Number(t.dataset.dot) / (DOTS - 1), true);
        else scrollToFraction(fractionAt(e.clientY), false);
      }}
      onPointerMove={(e) => {
        if (dragging.current && e.buttons) scrollToFraction(fractionAt(e.clientY), false);
      }}
      onPointerUp={() => (dragging.current = false)}
      onPointerCancel={() => (dragging.current = false)}
    >
      {Array.from({ length: DOTS }, (_, i) => (
        <span key={i} data-dot={i} className="page-scroll-dot" style={{ top: i * STEP + PILL / 2 - 3 }} />
      ))}
      <span className="page-scroll-pill" style={{ top: state.p * (height - PILL) }} />
    </div>
  );
}
