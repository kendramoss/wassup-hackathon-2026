import type { ReactNode } from "react";
import { Instrument_Sans } from "next/font/google";
import { DevBar } from "./dev-bar";
import "./dev.css";

// All four Developers pages share the business-look bar and type (#1068).
const instrument = Instrument_Sans({ subsets: ["latin"], variable: "--font-instrument", display: "swap" });

export default function DevelopersLayout({ children }: { children: ReactNode }) {
  return (
    <div className={`dev ${instrument.variable}`}>
      <DevBar />
      <main id="main" className="dev-main">
        {children}
      </main>
    </div>
  );
}
