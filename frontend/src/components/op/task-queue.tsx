"use client";

import Link from "next/link";
import { useEffect, useId, useRef, useState } from "react";
import { copy } from "@/lib/copy";
import { dismissTask, retryTask, useTasks, type Task } from "@/lib/task-queue";
import { Elapsed } from "./chrome";
import { cx } from "./ui";

// Rows have one fixed height, so the list stops at four and a half rows and
// the half row shows there is more to scroll to.
const ROW = 60;
const MAX_ROWS = 4.5;

// The background task queue, bottom right on every page (lib/task-queue):
// "Checking…" for a check sent to the background from Step 1, "Planning
// moves…" for a plan search sent from the plan step. Closed, it is a round
// button with a stack icon and a status dot; on hover or keyboard focus, and
// while the list is open, it widens to say "Background tasks" and how they
// stand. The list opens upwards from it. A finished task links to its result;
// a failed one says why and offers a retry.
export function TaskQueue() {
  const tasks = useTasks();
  // Always shown: with nothing in it, closed, as a button that says so.
  const [open, setOpen] = useState(false);
  const listId = useId();
  // A task just sent to the background opens the list, so it is seen.
  const seen = useRef(0);
  useEffect(() => {
    if (tasks.length > seen.current) setOpen(true);
    seen.current = tasks.length;
  }, [tasks.length]);
  const running = tasks.filter((t) => t.state === "running").length;
  const failed = tasks.some((t) => t.state === "failed");
  const state = tasks.length === 0 ? "idle" : running ? "running" : failed ? "failed" : "done";
  const summary = tasks.length === 0 ? copy.queue.none : running ? copy.queue.show(running) : failed ? copy.queue.someFailed : copy.queue.allDone;
  return (
    <div className="biz-skin">
      <aside aria-label={copy.queue.title} className="no-print fixed bottom-4 right-12 z-40 sm:bottom-6 sm:right-14">
        {/* The list sits above the button, anchored to its right edge. */}
        <div
          id={listId}
          inert={!open}
          className={cx(
            "biz-card absolute bottom-full right-0 mb-2 w-[min(352px,calc(100vw-4rem))] origin-bottom-right overflow-hidden",
            "transition-[opacity,transform,visibility] duration-200 ease-out motion-reduce:transition-none",
            open ? "visible translate-y-0 opacity-100" : "invisible translate-y-2 opacity-0",
          )}
        >
          <div className="flex min-h-11 items-center gap-2.5 border-b border-[var(--hair)] px-4">
            <span className="text-[13.5px] font-medium text-ink">{copy.queue.title}</span>
            <span className="ml-auto whitespace-nowrap rounded-full bg-wash px-2 py-0.5 text-[12px] text-dim">{summary}</span>
          </div>
          <ul aria-live="polite" className="overflow-y-auto overscroll-contain px-1.5 pt-1.5 empty:hidden" style={{ maxHeight: ROW * MAX_ROWS + 6 }}>
            {tasks.map((t) => (
              <Row key={t.id} task={t} />
            ))}
          </ul>
          {tasks.length === 0 && <p className="px-4 pb-3 pt-2.5 text-[12.5px] leading-5 text-dim">{copy.queue.empty}</p>}
          {running > 0 && <p className="px-4 pb-2.5 pt-1.5 text-[11.5px] text-dim">{copy.queue.keepOpen}</p>}
        </div>
        <div className="flex justify-end">
          <button
            type="button"
            onClick={() => setOpen((o) => !o)}
            aria-expanded={open}
            aria-controls={listId}
            className="group flex h-12 items-center rounded-full bg-[var(--sheet)] px-3.5 text-[13.5px] shadow-[var(--soft),inset_0_0_0_1px_var(--hair)] hover:bg-wash focus-visible:outline-2 focus-visible:outline-offset-2"
          >
            <span className="relative shrink-0">
              <StackIcon />
              <span className="absolute -right-1 -top-1 rounded-full bg-[var(--sheet)] p-[2px]">
                <Dot state={state} />
              </span>
            </span>
            {/* The words: folded away until hover, focus or open. They stay in
                the accessibility tree either way, so the button keeps its name. */}
            <span
              className={cx(
                "grid transition-[grid-template-columns] duration-200 ease-out motion-reduce:transition-none",
                open ? "grid-cols-[1fr]" : "grid-cols-[0fr] group-hover:grid-cols-[1fr] group-focus-visible:grid-cols-[1fr]",
              )}
            >
              <span className="flex min-w-0 items-center gap-2.5 overflow-hidden whitespace-nowrap">
                <span className="pl-2.5 font-medium text-ink">{copy.queue.title}</span>
                <span className="rounded-full bg-wash px-2 py-0.5 text-[12px] text-dim">{summary}</span>
                <svg aria-hidden="true" viewBox="0 0 16 16" className={cx("size-4 shrink-0 text-dim transition-transform duration-200 motion-reduce:transition-none", !open && "rotate-180")}>
                  <path d="M4 6l4 4 4-4" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" />
                </svg>
              </span>
            </span>
            <span className="sr-only">{open ? copy.queue.hide : copy.queue.showList}</span>
          </button>
        </div>
      </aside>
    </div>
  );
}

// Stacked layers: work queued behind the page you are on.
function StackIcon() {
  return (
    <svg aria-hidden="true" viewBox="0 0 20 20" className="block size-5 text-ink">
      <path d="M10 3l7 3.5-7 3.5-7-3.5L10 3z" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinejoin="round" />
      <path d="M3 10l7 3.5 7-3.5M3 13.5L10 17l7-3.5" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  );
}

function Dot({ state }: { state: Task["state"] | "idle" }) {
  return (
    <span
      aria-hidden="true"
      className={cx(
        "size-2 shrink-0 rounded-full",
        state === "running" && "bg-ok motion-safe:animate-pulse",
        state === "done" && "bg-ok",
        state === "failed" && "bg-fail",
        state === "idle" && "border border-faint",
      )}
    />
  );
}

const action = "inline-flex min-h-8 shrink-0 items-center rounded-full px-3 text-[12.5px] font-medium";
const actionOn = "bg-ok-wash text-ok hover:bg-ok hover:text-white";

function Row({ task: t }: { task: Task }) {
  const what = t.target ? `${t.label} · ${copy.queue.to(t.target)}` : t.label;
  const status = t.state === "running" ? copy.queue.running[t.kind] : t.state === "done" ? copy.queue.done[t.kind] : copy.queue.failed[t.kind];
  // A failed task's second line says why; the whole reason is in its title.
  const detail = t.state === "failed" && t.error ? t.error : what;
  // The row goes to the task's own screen: as it runs, or its result.
  const to = t.state === "done" && t.href ? t.href : t.live;
  return (
    <li className="flex items-center gap-3 rounded-xl px-2.5 hover:bg-wash/50" style={{ height: ROW }}>
      <Dot state={t.state} />
      <Link href={to} className="min-w-0 flex-1 rounded-lg focus-visible:outline-2 focus-visible:outline-offset-2" aria-label={`${status} ${what}. ${t.state === "running" ? copy.queue.watch : copy.queue.open[t.kind]}`}>
        <p className={cx("flex items-baseline gap-2 truncate text-[13.5px] font-medium", t.state === "failed" ? "text-fail" : "text-ink")}>
          {status}
          {t.state === "running" && (
            <span className="text-[12px] font-normal text-dim">
              {t.kind === "plan" && t.total ? `${copy.queue.moves(t.done ?? 0, t.total)} · ` : ""}
              <Elapsed since={t.since} />
            </span>
          )}
        </p>
        <p className="truncate text-[12.5px] text-dim" title={t.state === "failed" ? `${what}: ${detail}` : what}>
          {detail}
        </p>
      </Link>
      {t.state === "failed" && t.retry ? (
        <button type="button" onClick={() => retryTask(t.id)} className={cx(action, actionOn)} aria-label={`${copy.queue.retry}: ${t.label}`}>
          {copy.queue.retry}
        </button>
      ) : t.state === "done" && t.href ? (
        <Link href={t.href} onClick={() => dismissTask(t.id)} className={cx(action, actionOn)} aria-label={`${copy.queue.open[t.kind]}: ${t.label}`}>
          {copy.queue.reopen}
        </Link>
      ) : (
        // Ready once the task is done.
        <button
          type="button"
          disabled
          className={cx(action, "cursor-not-allowed bg-wash text-faint")}
          aria-label={`${copy.queue.open[t.kind]}: ${copy.queue.notYet}`}
          title={copy.queue.notYet}
        >
          {copy.queue.reopen}
        </button>
      )}
      {t.state !== "running" && (
        <button
          type="button"
          onClick={() => dismissTask(t.id)}
          aria-label={copy.queue.dismiss(t.label)}
          className="-mr-1 inline-grid size-8 shrink-0 place-items-center rounded-full text-base text-dim hover:bg-wash hover:text-ink"
        >
          ×
        </button>
      )}
    </li>
  );
}
