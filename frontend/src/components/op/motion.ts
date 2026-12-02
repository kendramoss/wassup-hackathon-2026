"use client";

import { useLayoutEffect, useState, type RefObject } from "react";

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

// Runs before paint, so the new content never shows once at full strength.
// `target` is an element id or a ref to the panel that changes.
export function useFadeOnChange(target: string | RefObject<HTMLElement | null>, key: unknown) {
  const [fader] = useState(createFader);
  useLayoutEffect(() => {
    fader(key, () => (typeof target !== "string" ? target.current : typeof document === "undefined" ? null : document.getElementById(target)));
  }, [fader, key, target]);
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
export function fadeMainWhenReady(doc: Document = document, waitMs = 10000, env: Env = { Observer: MutationObserver, setTimeout, clearTimeout }): () => void {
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
