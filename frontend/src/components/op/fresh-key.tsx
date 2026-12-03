"use client";

import { Fragment, type ReactNode } from "react";
import { useSearchParams } from "next/navigation";

// Remounts its children when ?fresh= changes: "Run in background" on Step 1
// opens a new, empty form at the same address (lib/task-queue).
export function FreshKey({ children }: { children: ReactNode }) {
  return <Fragment key={useSearchParams().get("fresh") ?? ""}>{children}</Fragment>;
}
