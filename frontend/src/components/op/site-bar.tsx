"use client";

// The one top bar for the whole site, in the business look (Instrument Sans,
// hairlines, soft hover). The technical sections live here; there is no
// business/technical view toggle any more. Built from the Developers bar
// (#1068): the Developers dropdown is that bar's, unchanged.

import Link from "next/link";
import { usePathname } from "next/navigation";
import { Suspense, ViewTransition, useEffect, useLayoutEffect, useRef, useState } from "react";
import { LogoMark } from "@/components/op/logo";
import { SignIn } from "@/components/op/sign-in";
import { tools } from "@/app/technical/developers/catalog";
import { copy } from "@/lib/copy";
import { api, type DemoList } from "@/lib/api/client";
import { load, peek } from "@/lib/page-cache";

const repo = copy.landing.repo;

// The Developers dropdown: one wide panel, grouped by kind of document.
export const devSections = [
  { href: "/technical/developers/quickstart", title: "Quickstart", line: "", group: "Get started" },
  { href: "/technical/developers/mcp", title: "MCP server", line: "Connect your AI agent", group: "Connect" },
  { href: "/technical/developers/rest", title: "REST API", line: "Call it from code", group: "Connect" },
  { href: "/technical/developers/tools", title: "Pick a tool", line: `Browse all ${tools.length} tools`, group: "Reference" },
] as const;

const references = [
  { href: `${repo}/blob/main/docs/api/openapi.yaml`, title: "Full API reference", line: "Every endpoint in OpenAPI" },
  { href: `${repo}/blob/main/docs/api/SECURITY.md`, title: "Limits and error codes", line: "What each error means" },
];

const groups = ["Get started", "Connect", "Reference"] as const;

export type Section = "cases" | "accuracy" | "method" | "api" | "none";

function sectionOf(path: string): Section {
  // Your own check (/cases/new, /cases/{id}) is not an example (#1187).
  if (path.startsWith("/examples") || path === "/cases" || path.startsWith("/triage")) return "cases";
  if (path.startsWith("/technical/accuracy")) return "accuracy";
  if (path.startsWith("/technical/method") || path.startsWith("/technical/examples")) return "method";
  if (path.startsWith("/technical/developers")) return "api";
  return "none";
}

type BarProps = { active?: Section; sticky?: boolean };

// The bar prerenders in every page's static shell without the URL (pages
// like /cases/[id] only know it at request time); the current section is
// marked once the path streams in.
export function SiteBar(props: BarProps) {
  return (
    <Suspense fallback={<Bar {...props} pathname="" />}>
      <BarAtPath {...props} />
    </Suspense>
  );
}

function BarAtPath(props: BarProps) {
  const pathname = usePathname() ?? "";
  const caseId = /^\/cases\/([^/]+)(?:\/|$)/.exec(pathname)?.[1];
  const needsIdentity = props.active === undefined && !!caseId && caseId !== "new";
  const [demos, setDemos] = useState<DemoList["demos"]>(() => peek<DemoList["demos"]>("examples:demos"));
  useEffect(() => {
    if (!needsIdentity) return;
    const kept = peek<DemoList["demos"]>("examples:demos");
    let live = true;
    const rows = kept ? Promise.resolve(kept) : load("examples:demos", () => api.demos().then((r) => r.demos ?? []));
    rows.then(
      (rows) => { if (live) setDemos(rows); },
      () => {},
    );
    return () => { live = false; };
  }, [needsIdentity]);
  const pinned = needsIdentity && demos?.some((d) => d.pinned_case_id && encodeURIComponent(d.pinned_case_id) === caseId);
  return <Bar {...props} active={pinned ? "cases" : props.active} pathname={pathname} />;
}

function Bar({ active, sticky = false, pathname }: BarProps & { pathname: string }) {
  const on = active ?? sectionOf(pathname);
  const cur = (k: Section) => (on === k ? ("page" as const) : undefined);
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
    <header className={`site-bar no-print${sticky ? " sticky" : ""}`}>
      <div className="site-start">
        <Link href="/" className="site-logo">
          <LogoMark size={22} />
          <span>UndeLabs</span>
        </Link>
        {/* Case screens portal their case menu here, as a breadcrumb (17 Oct). */}
        <div data-case-crumb="" className="site-crumb" />
      </div>
      <nav aria-label="Main" className="site-nav">
        {/* Method, Accuracy, Cases, then For developers (30 Nov). */}
        <Link href="/technical/method" aria-current={cur("method")}>{copy.nav.method}</Link>
        <Link href="/technical/accuracy" aria-current={cur("accuracy")}>
          <span className="site-wide">{copy.nav.accuracy}</span>
          <span className="site-narrow">{copy.nav.accuracyShort}</span>
        </Link>
        <Link href="/examples" aria-current={cur("cases")}>{copy.nav.cases}</Link>
        <div className="site-dd" ref={wrap}>
          <button
            ref={button}
            type="button"
            className="site-ddb"
            aria-expanded={open}
            aria-controls="site-menu"
            aria-current={cur("api")}
            onClick={() => setOpen((v) => !v)}
          >
            {copy.nav.api}
            <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
              <path d="M6 9l6 6 6-6" />
            </svg>
          </button>
          <div id="site-menu" ref={menu} className="site-menu" hidden={!open}>
            <div className="site-menu-cols">
              {groups.map((group) => (
                <div key={group} className="site-menu-col">
                  <p className="site-menu-h">{group}</p>
                  {devSections.filter((s) => s.group === group).map((s) => (
                    <Link key={s.href} href={s.href} className="site-mi" aria-current={pathname === s.href ? "page" : undefined} onClick={() => setOpen(false)}>
                      <span className="t">{s.title}</span>
                      {s.line && <span className="d">{s.line}</span>}
                    </Link>
                  ))}
                  {group === "Reference" && references.map((r) => (
                    <a key={r.href} href={r.href} className="site-mi">
                      <span className="t">{r.title} <span aria-hidden="true">↗</span></span>
                      <span className="d">{r.line}</span>
                    </a>
                  ))}
                </div>
              ))}
            </div>
          </div>
        </div>
      </nav>
      <div className="site-bar-end">
        <Link href="/business/check" className="site-btn ink" aria-label="Check a product">
          <span className="site-wide" aria-hidden="true">Check a product</span>
          <span className="site-narrow" aria-hidden="true">Check</span>
        </Link>
        <ViewTransition name="account-tile" share="bar-keep" default="none">
          <SignIn look="business" />
        </ViewTransition>
      </div>
    </header>
  );
}
