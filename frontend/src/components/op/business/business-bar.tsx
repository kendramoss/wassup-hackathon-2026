"use client";

// The business view's top bar, shared by the story (/, the home page) and the plain
// first step (/business/check, #893). Same height and right-hand spacing as
// the technical bar, so the view toggle and the account tile hold still.
import Link from "next/link";
import { ViewTransition } from "react";
import { useDemoLinks } from "../demo-links";
import { LogoMark } from "../logo";
import { SignIn } from "../sign-in";
import { ViewToggle } from "../view-toggle";
import "./business.css";

export function BusinessBar() {
  // Examples opens the heat gun example's plan tour, as chapter 1's link did.
  const { tour } = useDemoLinks();
  return (
    <header className="biz-bar">
      <Link href="/" className="biz-logo">
        <LogoMark size={22} />
        <span>UndeLabs</span>
      </Link>
      <nav aria-label="Main" className="biz-nav">
        {/* Plain links, as before the story moved to /: a full load opens the
            story at that chapter from any business page. How it works is
            chapters 1 to 3 (the problem, the main parts, the change). */}
        {/* eslint-disable-next-line @next/next/no-html-link-for-pages */}
        <a href="/#ch1">How it works</a>
        {/* eslint-disable-next-line @next/next/no-html-link-for-pages */}
        <a href="/#ch4">Savings</a>
        {/* eslint-disable-next-line @next/next/no-html-link-for-pages */}
        <a href="/#ch5">Trust</a>
        {/* eslint-disable-next-line @next/next/no-html-link-for-pages */}
        <a href="/#ch6">Brokers</a>
        <span className="biz-nav-sep" aria-hidden="true" />
        <Link href={tour}>Examples</Link>
      </nav>
      <div className="biz-bar-end">
        <Link href="/business/check" className="biz-btn ink" aria-label="Check a product">
          <span className="biz-wide" aria-hidden="true">Check a product</span>
          <span className="biz-narrow" aria-hidden="true">Check</span>
        </Link>
        <ViewToggle view="business" />
        <ViewTransition name="account-tile" share="bar-keep" default="none">
          <SignIn look="business" />
        </ViewTransition>
      </div>
    </header>
  );
}
