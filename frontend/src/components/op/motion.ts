"use client";

// Direction-aware motion for tabs and pages (canvas "Tab switching", option
// C, 1 Dec): what you move to slides in from the side you are moving
// towards. Forward (right in a row, or the next step) comes in from the
// right; back comes in from the left.

export type Dir = "fwd" | "back" | "none";

// Restart the slide-in on an element, so a second switch replays it.
export function slideIn(el: HTMLElement | null, dir: Dir) {
  if (!el) return;
  el.classList.remove("slide-in-fwd", "slide-in-back", "slide-in-none");
  void el.offsetWidth; // reflow, so the animation starts again
  el.classList.add(`slide-in-${dir}`);
}

// Pages that sit in a row, in the order people see them. A move inside one
// row slides by direction; anything else rises in place.
const ROWS: RegExp[][] = [
  // An example's steps, then its optional tabs
  [/\/cases\/[^/]+\/product$/, /\/cases\/[^/]+\/origin$/, /\/cases\/[^/]+\/plan$/, /\/cases\/[^/]+\/draft$/, /\/cases\/[^/]+\/scenarios$/, /\/cases\/[^/]+\/checks$/, /\/cases\/[^/]+\/compare$/],
  // For developers
  [/\/technical\/developers\/quickstart$/, /\/technical\/developers\/mcp$/, /\/technical\/developers\/rest$/, /\/technical\/developers\/tools$/],
  // Settings tabs
  [/^\/settings$/, /^\/settings\/workspace$/],
  // The top bar, left to right
  [/^\/technical\/method$/, /^\/technical\/accuracy$/, /^\/examples$/, /^\/technical\/developers\//],
];

export function pageDir(from: string, to: string): Dir {
  for (const row of ROWS) {
    const a = row.findIndex((r) => r.test(from));
    const b = row.findIndex((r) => r.test(to));
    if (a >= 0 && b >= 0 && a !== b) return b > a ? "fwd" : "back";
  }
  return "none";
}
