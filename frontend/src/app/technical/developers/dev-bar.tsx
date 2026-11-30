"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { ViewTransition, useEffect, useLayoutEffect, useRef, useState } from "react";
import { LogoMark } from "@/components/op/logo";
import { SignIn } from "@/components/op/sign-in";
import { ViewToggle } from "@/components/op/view-toggle";
import { copy } from "@/lib/copy";
import { apiBase, mcpEndpoint } from "./examples";

const repo = copy.landing.repo;

// The Developers dropdown: one wide panel, grouped by kind of document.
export const devSections = [
  { href: "/technical/developers", title: "Quickstart", line: "Start here: your first request in 3 steps", group: "Get started" },
  { href: "/technical/developers/mcp", title: "MCP server", line: "Connect your AI agent", group: "Connect" },
  { href: "/technical/developers/rest", title: "REST API", line: "Call UndeLabs from your own code", group: "Connect" },
  { href: "/technical/developers/tools", title: "Pick a tool", line: "Look at each of the 22 tools", group: "Reference" },
] as const;

const references = [
  { href: `${repo}/blob/main/docs/api/openapi.yaml`, title: "Full API reference", line: "Every endpoint, in OpenAPI 3.1" },
  { href: `${repo}/blob/main/docs/api/SECURITY.md`, title: "Limits and error codes", line: "What each error means and what to do" },
];

const groups = ["Get started", "Connect", "Reference"] as const;
const host = (url: string) => url.replace(/^https:\/\//, "");

export function DevBar() {
  const pathname = usePathname();
  const [open, setOpen] = useState(false);
  const wrap = useRef<HTMLDivElement>(null);
  const button = useRef<HTMLButtonElement>(null);
  const menu = useRef<HTMLDivElement>(null);

  // The panel opens under the button; on screens too narrow for that it
  // moves left just enough to stay 16 px inside the window.
  useLayoutEffect(() => {
    const el = menu.current;
    if (!open || !el) return;
    el.style.translate = "";
    const over = el.getBoundingClientRect().right - (window.innerWidth - 16);
    if (over > 0 && window.innerWidth > 900) el.style.translate = `${-over}px 0`;
  }, [open]);

  // Close on a link click, a click outside, or Escape (focus goes back to the button).
  useEffect(() => {
    if (!open) return;
    const onDown = (e: PointerEvent) => {
      if (!wrap.current?.contains(e.target as Node)) setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      setOpen(false);
      button.current?.focus();
    };
    document.addEventListener("pointerdown", onDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("pointerdown", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);

  return (
    <header className="dev-bar no-print">
      <Link href="/technical" className="dev-logo">
        <LogoMark size={22} />
        <span>UndeLabs</span>
      </Link>
      <nav aria-label="Main" className="dev-nav">
        <Link href="/cases">{copy.nav.cases}</Link>
        <Link href="/technical/accuracy">
          <span className="dev-wide">{copy.nav.accuracy}</span>
          <span className="dev-narrow">{copy.nav.accuracyShort}</span>
        </Link>
        <Link href="/technical/method">{copy.nav.method}</Link>
        <div className="dev-dd" ref={wrap}>
          <button
            ref={button}
            type="button"
            className="dev-ddb"
            aria-expanded={open}
            aria-controls="dev-menu"
            aria-current="page"
            onClick={() => setOpen((v) => !v)}
          >
            {copy.nav.api}
            <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
              <path d="M6 9l6 6 6-6" />
            </svg>
          </button>
          <div id="dev-menu" ref={menu} className="dev-menu" hidden={!open}>
            <div className="dev-menu-cols">
              {groups.map((group) => (
                <div key={group} className="dev-menu-col">
                  <p className="dev-menu-h">{group}</p>
                  {devSections.filter((s) => s.group === group).map((s) => (
                    <Link key={s.href} href={s.href} className="dev-mi" aria-current={pathname === s.href ? "page" : undefined} onClick={() => setOpen(false)}>
                      <span className="t">{s.title}</span>
                      <span className="d">{s.line}</span>
                    </Link>
                  ))}
                  {group === "Reference" && references.map((r) => (
                    <a key={r.href} href={r.href} className="dev-mi">
                      <span className="t">{r.title} <span aria-hidden="true">↗</span></span>
                      <span className="d">{r.line}</span>
                    </a>
                  ))}
                </div>
              ))}
            </div>
            <div className="dev-menu-foot">
              <span><span className="k">MCP</span> <span className="m">{host(mcpEndpoint)}</span></span>
              <span><span className="k">REST</span> <span className="m">{host(apiBase)}</span></span>
            </div>
          </div>
        </div>
      </nav>
      <div className="dev-bar-end">
        <Link href="/cases/new" className="dev-btn ink" aria-label={copy.cases.newCase}>
          <span className="dev-wide" aria-hidden="true">+ New case</span>
          <span className="dev-narrow" aria-hidden="true">+ New</span>
        </Link>
        <ViewToggle view="technical" look="soft" />
        <ViewTransition name="account-tile" share="bar-keep" default="none">
          <SignIn look="business" />
        </ViewTransition>
      </div>
    </header>
  );
}
