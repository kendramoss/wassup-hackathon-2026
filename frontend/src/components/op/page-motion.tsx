"use client";

import { usePathname } from "next/navigation";
import { useLayoutEffect, useRef } from "react";
import { pageDir, slideIn } from "./motion";

// Between pages (1 Dec): the new page's content slides in from the side you
// are moving towards; pages outside a row rise in place. The top bar stays
// still: only #main moves.
export function PageMotion() {
  const path = usePathname();
  const prev = useRef<string | null>(null);
  // Before paint (1 Dec): waiting a frame let the new page show once at full
  // strength, then drop and fade back in, which read as a flash on .dev.
  useLayoutEffect(() => {
    const from = prev.current;
    prev.current = path;
    if (from === null || from === path) return;
    slideIn(document.getElementById("main"), pageDir(from, path));
  }, [path]);
  return null;
}
