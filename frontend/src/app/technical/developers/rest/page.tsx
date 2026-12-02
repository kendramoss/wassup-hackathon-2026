import type { Metadata } from "next";
import { RestPicker } from "./picker";

export const metadata: Metadata = { title: "Developers: REST API" };

export default function Page() {
  return (
    <>
      <div className="dev-head wide">
        <h1>The main endpoints</h1>
        <p className="dev-sub">For your own code. Send HTTP requests with your API key. The full list is in the OpenAPI spec.</p>
      </div>
      <RestPicker />
    </>
  );
}
