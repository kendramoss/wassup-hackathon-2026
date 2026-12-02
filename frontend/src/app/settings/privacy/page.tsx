import type { Metadata } from "next";
import { Panel, PanelHead } from "@/components/op/ui";
import { copy } from "@/lib/copy";

const t = copy.settings.privacy;

export const metadata: Metadata = { title: t.title };

// The Data privacy tab of Settings (#1164). Read-only: caching is set on the
// Google Cloud project, not per person, so there is nothing to toggle here.
export default function Page() {
  return (
    <Panel aria-label={t.heading}>
      <PanelHead>{t.heading}</PanelHead>
      <p className="read text-sm text-body">{t.lead}</p>
    </Panel>
  );
}
