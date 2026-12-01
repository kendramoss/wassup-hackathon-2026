import type { Metadata } from "next";
import { RestPicker } from "./picker";

export const metadata: Metadata = { title: "Developers: REST API" };

export default function Page() {
  return (
    <>
      <div className="dev-head wide">
        <h1>What each endpoint does</h1>
        <p className="dev-sub">Every UndeLabs endpoint in one place. Pick one on the left to see what to send, what comes back, what each status code means, and an example you can copy.</p>
      </div>
      <RestPicker />
    </>
  );
}
