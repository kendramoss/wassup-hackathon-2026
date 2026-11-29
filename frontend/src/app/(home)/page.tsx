import type { Metadata } from "next";
import { Instrument_Sans } from "next/font/google";
import { BusinessStory } from "@/components/op/business/business-story";

// The home page is the business view: the product told as a seven-chapter
// story for the people who pay for and plan the move. The technical view
// lives under /technical; the toggle in both top bars switches between them.
const instrument = Instrument_Sans({ subsets: ["latin"], variable: "--font-instrument", display: "swap" });

export const metadata: Metadata = {
  title: { absolute: "UndeLabs · Find ways to pay less import tax" },
  description: "Find ways to pay less import tax. Where your parts are made decides the tax; UndeLabs shows which parts to move and what it saves.",
};

export default function Page() {
  return (
    <div className={instrument.variable}>
      <BusinessStory />
    </div>
  );
}
