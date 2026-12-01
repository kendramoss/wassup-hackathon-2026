import type { Metadata } from "next";
import { RestPicker } from "./picker";

export const metadata: Metadata = { title: "Developers: REST API" };

export default function Page() {
  return (
    <>
      <div className="dev-head">
        <h1>Look at each endpoint closely</h1>
      </div>
      <RestPicker />
    </>
  );
}
