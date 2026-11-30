import type { Metadata } from "next";
import { RestPicker } from "./picker";
import { Crumb } from "../dev-ui";

export const metadata: Metadata = { title: "Developers: REST API" };

export default function Page() {
  return (
    <>
      <div className="dev-head">
        <Crumb page="REST API" />
        <h1>Look at each endpoint closely</h1>
        <p className="dev-sub">
          Send JSON to <code>https://undelabs.dev/api</code> with your key in <code>X-API-Key</code>. Click an endpoint to see its fields, status codes and an example.
        </p>
      </div>
      <RestPicker />
    </>
  );
}
