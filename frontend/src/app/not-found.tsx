import type { Metadata } from "next";
import Link from "next/link";
import { AppBar, Main } from "@/components/op/chrome";
import { ButtonLink } from "@/components/op/ui";
import "@/components/op/biz-skin.css";

export const metadata: Metadata = { title: "Page not found" };

// Unknown URLs (a typo, an old shared link) keep the app's chrome and offer
// the two places most people want (#155).
export default function NotFound() {
  return (
    <div className="biz-skin">
      <AppBar active="none" />
      {/* Canvas 19 (1 Dec): the business look; the words were already short. */}
      <Main className="flex min-h-[60vh] flex-col justify-center gap-4">
        <p className="eyebrow">404</p>
        <h1 className="text-[44px] font-medium leading-tight tracking-[-0.03em]">This page isn&apos;t here</h1>
        <p className="read max-w-[60ch] text-lg text-body">The link may be old or mistyped. Examples and your checks are still where they were.</p>
        <div className="mt-2 flex flex-wrap gap-3">
          <ButtonLink href="/examples">Open examples</ButtonLink>
          <ButtonLink href="/" variant="ghost">
            Home
          </ButtonLink>
        </div>
        <p className="text-sm">
          <Link href="/technical/accuracy" className="text-ok underline underline-offset-2">
            How accurate is it?
          </Link>
        </p>
      </Main>
    </div>
  );
}
