import type { ReactNode } from "react";
import "@/components/op/biz-skin.css";

// An example's steps 1-4 and its optional tabs, in the business look (30 Nov).
export default function CaseLayout({ children }: { children: ReactNode }) {
  return <div className="biz-skin">{children}</div>;
}
