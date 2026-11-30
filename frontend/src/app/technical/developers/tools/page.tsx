import type { Metadata } from "next";
import { tools } from "../catalog";
import { ToolPicker } from "./picker";
import { Crumb } from "../dev-ui";

export const metadata: Metadata = { title: "Developers: Pick a tool" };

export default function Page() {
  return (
    <>
      <div className="dev-head wide">
        <Crumb page="Pick a tool" />
        <h1>The {tools.length} tools your agent can use</h1>
        <p className="dev-sub">Your AI agent chooses the right tool on its own. Click any tool to see what it needs, what it gives back, and when to use it.</p>
      </div>
      <ToolPicker />
    </>
  );
}
