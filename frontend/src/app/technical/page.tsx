import type { Metadata } from "next";
import { AppBar } from "@/components/op/chrome";

export const metadata: Metadata = { title: "Technical" };
import { Landing } from "@/components/op/landing/landing";

export default function Home() {
  return (
    <>
      <AppBar active="none" sticky />
      <Landing />
    </>
  );
}
