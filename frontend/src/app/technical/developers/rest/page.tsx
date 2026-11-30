import type { Metadata } from "next";
import { RestPicker } from "./picker";

export const metadata: Metadata = { title: "Developers: REST API" };

export default function Page() {
  return (
    <>
      <div className="dev-head">
        <p className="dev-eyebrow">REST API</p>
        <h1>Look at each endpoint closely</h1>
        <p className="dev-sub">
          Send JSON to <code>https://undelabs.dev/api</code> with your key in <code>X-API-Key</code>. Click an endpoint to see its fields, status codes and an example.
        </p>
      </div>
      <RestPicker />
    </>
  );
}
