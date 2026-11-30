import type { Metadata } from "next";
import { ToolPicker } from "./picker";

export const metadata: Metadata = { title: "Developers: Pick a tool" };

export default function Page() {
  return (
    <>
      <div className="dev-head">
        <p className="dev-eyebrow">Pick a tool</p>
        <h1>Look at each tool closely</h1>
        <p className="dev-sub">Your agent picks tools by itself. Click a tool to see what it needs, what it gives back, and when to use it.</p>
      </div>
      <ToolPicker />
    </>
  );
}
