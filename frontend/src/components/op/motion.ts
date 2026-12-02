"use client";

import { useLayoutEffect, useRef, useState, type RefObject } from "react";

// One motion for every page and tab switch: the content you switch to fades
// in, 200 ms, ease-out, opacity only. No direction, no movement. Nothing
// animates on first load, when data in place updates, or for people who ask
// for reduced motion.

export const FADE_MS = 200;
export const FADE_KEYFRAMES: Keyframe[] = [{ opacity: 0 }, { opacity: 1 }];
export const FADE_OPTIONS: KeyframeAnimationOptions = { duration: FADE_MS, easing: "ease-out" };

type Fadable = Pick<HTMLElement, "animate">;
const running = new WeakMap<object, Animation>();

const reducedMotion = () => typeof window !== "undefined" && window.matchMedia?.("(prefers-reduced-motion: reduce)").matches === true;

// Fade an element in. A second switch cancels the first, so fades never stack.
export function fadeIn(el: Fadable | null | undefined): Animation | null {
  if (!el || typeof el.animate !== "function") return null;
  running.get(el)?.cancel();
  if (reducedMotion()) return null;
  const a = el.animate(FADE_KEYFRAMES, FADE_OPTIONS);
  running.set(el, a);
  return a;
}

// Fades only when the key changes after the first run. The same key (a data
// update, a re-render) does nothing.
export function createFader() {
  let seen = false;
  let last: unknown;
  return (key: unknown, getEl: () => Fadable | null | undefined): Animation | null => {
    const changed = seen && !Object.is(last, key);
    seen = true;
    last = key;
    return changed ? fadeIn(getEl()) : null;
  };
}

// The container a tab panel sits in stays on screen; when the new content is
// taller or shorter, the container eases to its new height instead of
// jumping (2 Dec). Same ease as the tab pill. No height change, no motion.
export const HEIGHT_MS = 260;
export const HEIGHT_EASE = "cubic-bezier(.65, 0, .35, 1)";
type Sizable = Pick<HTMLElement, "animate" | "getBoundingClientRect" | "style">;
const resizing = new WeakMap<object, Animation>();

export function easeHeight(box: Sizable | null | undefined, from: number | undefined): Animation | null {
  if (!box || typeof box.animate !== "function" || from === undefined) return null;
  resizing.get(box)?.cancel();
  if (reducedMotion()) return null;
  const to = box.getBoundingClientRect().height;
  if (Math.abs(to - from) < 1) return null;
  const overflow = box.style.overflow;
  box.style.overflow = "hidden";
  const a = box.animate([{ height: `${from}px` }, { height: `${to}px` }], { duration: HEIGHT_MS, easing: HEIGHT_EASE });
  resizing.set(box, a);
  const done = () => {
    if (resizing.get(box) === a) {
      box.style.overflow = overflow;
      resizing.delete(box);
    }
  };
  a.addEventListener?.("finish", done);
  a.addEventListener?.("cancel", done);
  return a;
}

// Runs before paint, so the new content never shows once at full strength.
// `target` is an element id or a ref to the panel that changes. The panel's
// container keeps its place and eases to the new height: `box: "self"` when
// the panel element stays and its content changes, `"parent"` when each tab
// has its own panel element in one shared container.
export function useFadeOnChange(target: string | RefObject<HTMLElement | null>, key: unknown, opts: { box?: "self" | "parent" } = {}) {
  const [fader] = useState(createFader);
  const heightsRef = useRef({ last: undefined as number | undefined, observed: null as Element | null, ro: null as ResizeObserver | null });
  const side = opts.box ?? "self";
  useLayoutEffect(() => {
    const heights = heightsRef.current;
    const get = () => (typeof target !== "string" ? target.current : typeof document === "undefined" || typeof document.getElementById !== "function" ? null : document.getElementById(target));
    const el = get();
    const box = side === "parent" ? el?.parentElement : el;
    const from = heights.last;
    if (fader(key, () => el)) easeHeight(box, from);
    // Keep the container's settled height for the next switch: now, and
    // whenever it changes outside a switch (data, images, window width).
    if (box) {
      heights.last = box.getBoundingClientRect().height;
      if (heights.observed !== box && typeof ResizeObserver !== "undefined") {
        heights.ro?.disconnect();
        heights.ro = new ResizeObserver(() => {
          if (!resizing.has(box)) heights.last = box.getBoundingClientRect().height;
        });
        heights.ro.observe(box);
        heights.observed = box;
      }
    }
  }, [fader, key, target, side]);
  useLayoutEffect(() => {
    const heights = heightsRef.current;
    return () => heights.ro?.disconnect();
  }, []);
}

// Next keeps earlier pages mounted but hidden, so there can be several #main.
// The one on screen has a box. A main marked aria-busy is a loading
// placeholder: the page is not there yet, so it does not count.
export function visibleMain(doc: Document = document): HTMLElement | null {
  for (const m of doc.querySelectorAll<HTMLElement>("main#main")) {
    if (m.getAttribute("aria-busy") !== "true" && m.getClientRects().length > 0) return m;
  }
  return null;
}

type Env = { Observer: typeof MutationObserver; setTimeout: typeof setTimeout; clearTimeout: typeof clearTimeout };

// After a page switch: fade the page once its real <main> is on screen. That
// may be now, or later when streamed content replaces a loading placeholder,
// a cached page is shown again, or a busy main finishes. Returns a cancel.
// The timers are wrapped, not passed as is: called as env.setTimeout, the
// browser's own setTimeout gets `this = env` and throws "Illegal invocation"
// (#1241), which crashed the answers page after a check.
const browserEnv = (): Env => ({
  Observer: MutationObserver,
  setTimeout: ((fn: () => void, ms?: number) => globalThis.setTimeout(fn, ms)) as typeof setTimeout,
  clearTimeout: ((t?: ReturnType<typeof setTimeout>) => globalThis.clearTimeout(t)) as typeof clearTimeout,
});

export function fadeMainWhenReady(doc: Document = document, waitMs = 10000, env: Env = browserEnv()): () => void {
  const now = visibleMain(doc);
  if (now) {
    fadeIn(now);
    return () => {};
  }
  const watch = new env.Observer(() => {
    const m = visibleMain(doc);
    if (!m) return;
    stop();
    fadeIn(m);
  });
  const timer = env.setTimeout(() => stop(), waitMs);
  function stop() {
    watch.disconnect();
    env.clearTimeout(timer);
  }
  watch.observe(doc.body, { childList: true, subtree: true, attributes: true, attributeFilter: ["aria-busy", "style", "hidden", "class"] });
  return stop;
}
