import type { Metadata } from "next";
import { Chip, Panel, PanelHead } from "@/components/op/ui";
import { copy } from "@/lib/copy";

const t = copy.settings.privacy;

export const metadata: Metadata = { title: t.title };

// The Data privacy tab of Settings (#1164). Read-only: caching is set on the
// Google Cloud project, not per person, so there is nothing to toggle here.
export default function Page() {
  return (
    <Panel aria-label={t.heading}>
      <PanelHead right={<Chip tone="ok">{t.status}</Chip>}>{t.heading}</PanelHead>
      <p className="read text-lg text-ink">{t.lead}</p>
      <ul className="mt-3 flex list-disc flex-col gap-1.5 pl-5 text-sm text-body">
        {t.points.map((p) => (
          <li key={p}>{p}</li>
        ))}
      </ul>
    </Panel>
  );
}
