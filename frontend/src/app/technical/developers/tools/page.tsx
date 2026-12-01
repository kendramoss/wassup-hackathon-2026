import type { Metadata } from "next";
import { ToolPicker } from "./picker";

export const metadata: Metadata = { title: "Developers: Pick a tool" };

// Same plain heading style as "What each endpoint does" (1 Dec).
export default function Page() {
  return (
    <>
      <div className="dev-head wide">
        <h1>What each tool does</h1>
      </div>
      <ToolPicker />
    </>
  );
}
