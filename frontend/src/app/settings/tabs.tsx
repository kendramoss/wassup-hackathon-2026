"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";

const tabs = [
  { href: "/settings", label: "API keys" },
  { href: "/settings/workspace", label: "Workspace" },
  { href: "/settings/privacy", label: "Data privacy" },
];

// Tabs that are addresses, so a shared link opens the right one.
export function SettingsTabs() {
  const path = usePathname();
  return (
    <nav aria-label="Settings" className="flex w-fit gap-1 rounded-xl bg-wash p-1">
      {tabs.map((t) => {
        const on = path === t.href;
        return (
          <Link
            key={t.href}
            href={t.href}
            aria-current={on ? "page" : undefined}
            className={on ? "inline-flex min-h-9 items-center rounded-[9px] bg-sheet px-4 text-sm font-medium text-ink shadow-[0_1px_2px_rgba(19,33,58,0.08)]" : "inline-flex min-h-9 items-center rounded-[9px] px-4 text-sm font-medium text-dim hover:text-ink"}
          >
            {t.label}
          </Link>
        );
      })}
    </nav>
  );
}
