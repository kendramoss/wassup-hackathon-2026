import type { Metadata } from "next";
import { RestPicker } from "./picker";

export const metadata: Metadata = { title: "Developers: REST API" };

export default function Page() {
  return (
    <>
      <div className="dev-head wide">
        <h1>What each endpoint does</h1>
        <p className="dev-sub">Pick an endpoint to see what to send, what comes back, and an example.</p>
      </div>
      <RestPicker />
    </>
  );
}
