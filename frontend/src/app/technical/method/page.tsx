import type { Metadata } from "next";
import "./method-inspector.css";
import { AppBar } from "@/components/op/chrome";
import "@/components/op/biz-skin.css";
import { MethodPage } from "@/components/op/screens/method-page";

export const metadata: Metadata = {
  title: "Method and stage inspector",
  description: "Explore the six stages, date and evidence guardrails, and experiments behind the UndeLabs U.S. origin and production-move assessments.",
};

export default function Page() {
  return (
    <>
      <AppBar active="method" />
      <div className="biz-skin">
        <MethodPage />
      </div>
    </>
  );
}
