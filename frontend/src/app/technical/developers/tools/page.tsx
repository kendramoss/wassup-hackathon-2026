import type { Metadata } from "next";
import { ToolPicker } from "./picker";

export const metadata: Metadata = { title: "Developers: Pick a tool" };

// Same heading and sub as the REST page: the sub says who the page is for (1 Dec).
export default function Page() {
  return (
    <>
      <div className="dev-head wide">
        <h1>What each tool does</h1>
        <p className="dev-sub">For AI agents, such as Claude or Cursor. Your agent calls these tools by name, with your API key.</p>
      </div>
      <ToolPicker />
    </>
  );
}
