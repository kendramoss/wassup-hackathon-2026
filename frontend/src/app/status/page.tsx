import type { Metadata } from "next";
import { StatusView } from "@/components/op/status-view";

export const metadata: Metadata = { title: "Status" };

export default function Page() {
  return <StatusView />;
}
