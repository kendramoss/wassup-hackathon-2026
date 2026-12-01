import type { ReactNode } from "react";
import "@/components/op/biz-skin.css";

// The five recorded example pages share the business look (canvas "Every
// page, proposed" 18, 1 Dec).
export default function ExamplesLayout({ children }: { children: ReactNode }) {
  return <div className="biz-skin">{children}</div>;
}
