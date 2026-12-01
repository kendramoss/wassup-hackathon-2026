import type { Metadata } from "next";
import { copy } from "@/lib/copy";
import { SettingsPanel } from "./panel";

export const metadata: Metadata = { title: copy.settings.title };

// The API keys tab of Settings (the layout draws the heading and tabs).
export default function Page() {
  return <SettingsPanel />;
}
