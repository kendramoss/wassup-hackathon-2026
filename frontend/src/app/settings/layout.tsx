import { Suspense, type ReactNode } from "react";
import { AppBar, Main } from "@/components/op/chrome";
import "@/components/op/biz-skin.css";
import { SettingsTabs } from "./tabs";

// API keys and Workspace are two tabs of one Settings page (canvas "Every
// page, proposed" 14 and 15, 1 Dec), in the business look.
export default function SettingsLayout({ children }: { children: ReactNode }) {
  return (
    <div className="biz-skin">
      <AppBar active="none" />
      <Main className="flex flex-col gap-6">
        <header className="flex flex-col gap-2.5">
          <h1 className="text-[40px] font-medium leading-tight tracking-[-0.03em]">Settings</h1>
          <p className="read max-w-[760px] text-lg text-body">API keys for your agents and code, who is in your workspace, and how your data is kept private.</p>
        </header>
        <Suspense fallback={null}>
          <SettingsTabs />
        </Suspense>
        {children}
      </Main>
    </div>
  );
}
