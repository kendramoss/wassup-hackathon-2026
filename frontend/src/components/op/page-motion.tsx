"use client";

import { usePathname } from "next/navigation";
import { useEffect, useRef } from "react";
import { pageDir, slideIn } from "./motion";

// Between pages (1 Dec): the new page's content slides in from the side you
// are moving towards; pages outside a row rise in place. The top bar stays
// still: only #main moves.
export function PageMotion() {
  const path = usePathname();
  const prev = useRef<string | null>(null);
  useEffect(() => {
    const from = prev.current;
    prev.current = path;
    if (from === null || from === path) return;
    // The new page renders in this same commit; wait a frame for #main.
    const f = requestAnimationFrame(() => slideIn(document.getElementById("main"), pageDir(from, path)));
    return () => cancelAnimationFrame(f);
  }, [path]);
  return null;
}
