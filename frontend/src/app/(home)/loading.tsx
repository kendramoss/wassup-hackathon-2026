import { Instrument_Sans } from "next/font/google";
import { BusinessBar } from "@/components/op/business/business-bar";
import "@/components/op/business/business.css";

// Shown at once while the business story loads (switching from the
// technical view, or a slow first visit): the bar, the chapter numbers and
// grey blocks where chapter 1's text and heat gun go. Nothing slides in;
// the story replaces it in place.
const instrument = Instrument_Sans({ subsets: ["latin"], variable: "--font-instrument", display: "swap" });

export default function Loading() {
  return (
    <div className={instrument.variable}>
      <div className="biz" aria-busy="true">
        <BusinessBar />
        <div className="biz-shell side-closed">
          <nav aria-hidden="true" className="biz-rail">
            {[1, 2, 3, 4, 5, 6, 7].map((n) => (
              <a key={n} aria-current={n === 1 ? "step" : undefined}>
                <span className="mono">0{n}</span>
              </a>
            ))}
          </nav>
          <main className="biz-story biz-skel-page" aria-label="Loading">
            <div className="sk-text">
              <span className="sk" style={{ width: 120, height: 14 }} />
              <span className="sk" style={{ width: "90%", height: 48 }} />
              <span className="sk" style={{ width: "70%", height: 48 }} />
              <span className="sk" style={{ width: "95%", height: 18, marginTop: 12 }} />
              <span className="sk" style={{ width: "80%", height: 18 }} />
              <span className="sk" style={{ width: 160, height: 44, marginTop: 20 }} />
            </div>
            <span className="sk sk-visual" />
          </main>
        </div>
      </div>
    </div>
  );
}
