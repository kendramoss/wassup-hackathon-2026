import type { Metadata } from "next";
import { AppBar } from "@/components/op/chrome";
import { CasesHome } from "@/components/op/screens/cases-home";
import "@/components/op/screens/cases.css";

export const metadata: Metadata = { title: "Examples" };

export default function Page() {
  return (
    <>
      <AppBar active="cases" />
      <CasesHome />
    </>
  );
}
