import type { Metadata } from "next";
import { AdminScreen } from "@/components/op/screens/admin-screen";
import { text } from "@/lib/admin";

export const metadata: Metadata = { title: text.title };

// The Workspace tab of Settings (the layout draws the heading and tabs).
export default function Page() {
  return <AdminScreen />;
}
