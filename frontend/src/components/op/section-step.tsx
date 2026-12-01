"use client";

import { useEffect } from "react";

// One section per step (Method page, 1 Dec): a wheel turn, Arrow Down/Up or
// Page Down/Up moves to the next or previous section, placed so the space
// above it is a third of the free space (centred, then raised). A section
// taller than the screen scrolls normally until its end shows, then the next
// step moves on. Touch, the scrollbar, Space and Home/End stay the
// browser's own; inputs and widgets that use the arrows (the step list) keep
// them.
export function SectionStep({ selector }: { selector: string }) {
  useEffect(() => {
    let lockUntil = 0;
    const reduce = window.matchMedia("(prefers-reduced-motion: reduce)");

    const barHeight = () => document.querySelector<HTMLElement>(".site-bar")?.getBoundingClientRect().height ?? 0;
    const sections = () => [...document.querySelectorAll<HTMLElement>(selector)].filter((el) => el.offsetParent !== null);

    // Where the page must scroll to for a section to sit in its place.
    const targetOf = (el: HTMLElement) => {
      const top = barHeight();
      const room = window.innerHeight - top;
      const r = el.getBoundingClientRect();
      const free = room - r.height;
      const offset = free > 0 ? top + free / 3 : top + 16;
      const max = document.documentElement.scrollHeight - window.innerHeight;
      return Math.max(0, Math.min(max, Math.round(window.scrollY + r.top - offset)));
    };

    // Returns true when it moved, so the caller stops the browser's own scroll.
    const step = (dir: 1 | -1) => {
      const list = sections();
      if (!list.length) return false;
      const y = window.scrollY;
      const vh = window.innerHeight;
      // Still inside a tall section: let the browser scroll through it.
      const inside = list.find((el) => {
        const r = el.getBoundingClientRect();
        return r.height > vh - barHeight() && r.top < vh && r.bottom > barHeight();
      });
      if (inside) {
        const r = inside.getBoundingClientRect();
        if (dir === 1 && r.bottom > vh + 2) return false;
        if (dir === -1 && r.top < barHeight() - 2) return false;
      }
      const targets = list.map(targetOf);
      const next = dir === 1 ? targets.find((t) => t > y + 4) : [...targets].reverse().find((t) => t < y - 4);
      if (next === undefined) return false;
      lockUntil = performance.now() + (reduce.matches ? 150 : 700);
      window.scrollTo({ top: next, behavior: reduce.matches ? "auto" : "smooth" });
      return true;
    };

    const onWheel = (e: WheelEvent) => {
      if (e.ctrlKey || Math.abs(e.deltaY) < Math.abs(e.deltaX) || Math.abs(e.deltaY) < 4) return;
      // Something inside that scrolls on its own (a code box, a list) keeps the wheel.
      for (let el = e.target as HTMLElement | null; el && el !== document.body; el = el.parentElement) {
        const s = getComputedStyle(el);
        if (/(auto|scroll)/.test(s.overflowY) && el.scrollHeight > el.clientHeight + 1) return;
      }
      // A trackpad keeps sending wheel events after a flick: they hold the lock
      // instead of moving on again.
      if (performance.now() < lockUntil) { lockUntil = Math.max(lockUntil, performance.now() + 150); e.preventDefault(); return; }
      if (step(e.deltaY > 0 ? 1 : -1)) e.preventDefault();
    };

    const onKey = (e: KeyboardEvent) => {
      if (e.defaultPrevented || e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return;
      const dir = e.key === "ArrowDown" || e.key === "PageDown" ? 1 : e.key === "ArrowUp" || e.key === "PageUp" ? -1 : 0;
      if (!dir) return;
      const t = e.target as HTMLElement | null;
      if (t?.closest("input, textarea, select, [contenteditable='true'], [role='tablist'], [role='listbox'], [role='menu'], [role='slider']")) return;
      if (performance.now() < lockUntil || step(dir as 1 | -1)) e.preventDefault();
    };

    window.addEventListener("wheel", onWheel, { passive: false });
    window.addEventListener("keydown", onKey);
    return () => {
      window.removeEventListener("wheel", onWheel);
      window.removeEventListener("keydown", onKey);
    };
  }, [selector]);
  return null;
}
