import type { Metadata } from "next";
import { tools } from "../catalog";
import { ToolPicker } from "./picker";

export const metadata: Metadata = { title: "Developers: Pick a tool" };

export default function Page() {
  return (
    <>
      <div className="dev-head wide">
        <p className="dev-eyebrow">Pick a tool</p>
        <h1>The {tools.length} tools your agent can use</h1>
        <p className="dev-sub">Your AI agent chooses the right tool on its own. Click any tool to see what it needs, what it gives back, and when to use it.</p>
      </div>
      <ToolPicker />
    </>
  );
}
