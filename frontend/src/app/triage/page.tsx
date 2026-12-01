import type { Metadata } from "next";
import { AppBar } from "@/components/op/chrome";
import { TriagePage } from "@/components/op/screens/triage-page";
import "@/components/op/biz-skin.css";

export const metadata: Metadata = { title: "Check many products at once" };

export default function Page() {
  return (
    // Canvas 13 (1 Dec): the business look and plain words.
    <div className="biz-skin">
      <AppBar />
      <TriagePage />
    </div>
  );
}
