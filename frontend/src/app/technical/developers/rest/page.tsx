import type { Metadata } from "next";
import { RestPicker } from "./picker";

export const metadata: Metadata = { title: "Developers: REST API" };

export default function Page() {
  return (
    <>
      <div className="dev-head">
        <h1>What each endpoint does</h1>
      </div>
      <RestPicker />
    </>
  );
}
