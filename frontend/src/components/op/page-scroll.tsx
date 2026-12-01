"use client";

import { useCallback, useEffect, useRef, useState } from "react";

// The page's scrollbar, in the home page's dot-indicator style (1 Dec): the
// blue pill slides along a hairline track on the right edge, no dots. Drag
// the pill, or click the track to jump there; the browser's own bar is hidden
// (globals.css). Keyboard, wheel and touch scrolling are the browser's own,
// so this is a pointer aid and hidden from screen readers.
const TRACK = 160; // px
const PILL = 18;

export function PageScroll() {
  // p: how far down (0-1); v: how much of the page is on screen (0-1).
  const [state, setState] = useState<{ on: boolean; p: number; v: number }>({ on: false, p: 0, v: 1 });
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
    setState((s) => (s.on === on && Math.abs(s.p - p) < 0.001 && Math.abs(s.v - v) < 0.001 ? s : { on, p, v }));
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
  // The pill is as long as the share of the page on screen, so the track
  // left below it shows how much more there is to scroll.
  const pill = Math.max(PILL, Math.round(TRACK * state.v));
  const fractionAt = (clientY: number) => {
    const r = track.current?.getBoundingClientRect();
    if (!r) return 0;
    return (clientY - r.top - pill / 2) / (r.height - pill);
  };

  if (!state.on) return null;
  const height = TRACK;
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
        // The pill drags; a click on the track glides there.
        scrollToFraction(fractionAt(e.clientY), !t.classList.contains("page-scroll-pill"));
      }}
      onPointerMove={(e) => {
        if (dragging.current && e.buttons) scrollToFraction(fractionAt(e.clientY), false);
      }}
      onPointerUp={() => (dragging.current = false)}
      onPointerCancel={() => (dragging.current = false)}
    >
      <span className="page-scroll-track" />
      <span className="page-scroll-pill" style={{ top: state.p * (height - pill), height: pill }} />
    </div>
  );
}
