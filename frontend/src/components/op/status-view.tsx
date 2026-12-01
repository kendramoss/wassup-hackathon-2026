"use client";

import { useCallback, useEffect, useState } from "react";
import { AppBar, Main } from "@/components/op/chrome";
import { Button, Spinner } from "@/components/op/ui";
import { copy } from "@/lib/copy";
import { readStatus, type Level } from "@/lib/status";
import "@/components/op/biz-skin.css";

type View = ReturnType<typeof readStatus>;
type State = { kind: "loading" } | { kind: "error" } | { kind: "ready"; data: NonNullable<View> };

const dot: Record<Level, string> = { operational: "bg-ok", degraded: "bg-fail", unknown: "bg-faint" };

function Dot({ level }: { level: Level }) {
  return <span aria-hidden="true" className={`size-2.5 shrink-0 rounded-full ${dot[level]}`} />;
}

// Public status page (#1115): the last health snapshot, as the backend
// reports it. No uptime number and no promise; unknown stays unknown.
export function StatusView() {
  const C = copy.status;
  const [state, setState] = useState<State>({ kind: "loading" });
  const read = useCallback(() => {
    fetch("/api/v1/status", { cache: "no-store" })
      .then((r) => (r.ok ? r.json() : Promise.reject(new Error("status"))))
      .then((raw) => {
        const data = readStatus(raw);
        setState(data ? { kind: "ready", data } : { kind: "error" });
      })
      .catch(() => setState({ kind: "error" }));
  }, []);
  useEffect(() => {
    read();
  }, [read]);
  const retry = () => {
    setState({ kind: "loading" });
    read();
  };

  return (
    <div className="biz-skin">
      <AppBar active="none" />
      <Main className="flex max-w-[720px] flex-col gap-8">
        <h1 className="text-[40px] font-medium leading-tight tracking-[-0.03em]">{C.title}</h1>
        {state.kind === "loading" && <Spinner label={C.loading} />}
        {state.kind === "error" && (
          <section role="alert" className="biz-card flex flex-col items-start gap-3 p-6">
            <h2 className="text-lg font-medium">{C.error.title}</h2>
            <p className="text-[15px] leading-[22px] text-body">{C.error.note}</p>
            <Button variant="ghost" onClick={retry}>
              {C.retry}
            </Button>
          </section>
        )}
        {state.kind === "ready" && <Ready data={state.data} onRetry={retry} />}
      </Main>
    </div>
  );
}

function Ready({ data, onRetry }: { data: NonNullable<View>; onRetry: () => void }) {
  const C = copy.status;
  const when = data.checkedAt ? new Date(data.checkedAt).toLocaleString("en-US", { dateStyle: "medium", timeStyle: "short" }) : null;
  return (
    <>
      <section aria-labelledby="overall-h" className="biz-card flex flex-col gap-2 p-6">
        <div className="flex items-center gap-3">
          <Dot level={data.status} />
          <h2 id="overall-h" className="text-[22px] font-medium tracking-[-0.02em]">
            {C.overall[data.status]}
          </h2>
        </div>
        <p className="text-[15px] leading-[22px] text-body">{C.overallNote[data.status]}</p>
        {when && <p className="text-sm text-dim">{C.checkedAt(when)}</p>}
        {data.status === "unknown" && (
          <Button variant="ghost" onClick={onRetry} className="mt-2 self-start">
            {C.recheck}
          </Button>
        )}
      </section>
      {data.components.length > 0 && (
        <section aria-labelledby="components-h" className="flex flex-col gap-3">
          <h2 id="components-h" className="text-base font-semibold">
            {C.componentsTitle}
          </h2>
          <ul className="biz-card divide-y divide-line">
            {data.components.map((c) => (
              <li key={c.name} className="flex min-h-12 items-center justify-between gap-4 px-6 py-3 text-[15px]">
                <span>{C.names[c.name] ?? c.name}</span>
                <span className="flex items-center gap-2 text-body">
                  <Dot level={c.status} />
                  {C.component[c.status]}
                </span>
              </li>
            ))}
          </ul>
        </section>
      )}
      <p className="text-sm text-dim">{C.refreshNote}</p>
    </>
  );
}
