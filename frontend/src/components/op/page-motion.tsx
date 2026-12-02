"use client";

import { usePathname } from "next/navigation";
import { useLayoutEffect, useRef } from "react";
import { fadeMainWhenReady } from "./motion";

// Between pages the new page's content fades in. The top bar stays still.
// Streamed pages may not have their real <main> yet when the path changes (or
// show a busy placeholder first), so wait for it instead of assuming it exists.
export function PageMotion() {
  const path = usePathname();
  const prev = useRef<string | null>(null);
  useLayoutEffect(() => {
    const from = prev.current;
    prev.current = path;
    if (from === null || from === path) return;
    return fadeMainWhenReady();
  }, [path]);
  return null;
}
