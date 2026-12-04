"use client";

import { useSyncExternalStore } from "react";
import type { PlanEvent, PredictStage } from "@/lib/api/client";

// The task queue: every check and plan search, from the moment it starts.
// The server works only while the browser keeps the request open, so a task
// lives here, in the page's memory, not in a component: it carries on across
// client navigations and ends if the tab is closed or reloaded. A task keeps
// its progress too, so the screen it came from can show it again.

export type TaskKind = "check" | "plan";
export type TaskState = "running" | "done" | "failed";

// What a plan search's screen replays: its events, and a "reset" when the
// search starts over (an automatic retry).
export type PlanFeed = PlanEvent | { event: "reset"; data: { since: number } } | { event: "cancelled" };

export type Task = {
  id: string;
  kind: TaskKind;
  // What the task is about: the product's name, and for a plan its target.
  label: string;
  caseId?: string;
  target?: string;
  state: TaskState;
  since: number;
  // The screen that shows the task as it runs.
  live: string;
  // Where the result is, once done.
  href?: string;
  error?: string;
  retry?: () => Promise<string>;
  // A check's analysis steps; a plan search's events and moves checked.
  stages?: PredictStage[];
  // A business check's countries and the parts it sent.
  runs?: { code: string; state: "checking" | "done" | "failed" }[];
  sent?: { name: string; country: string }[];
  feed?: PlanFeed[];
  done?: number;
  total?: number;
  // Stops the work, from any screen.
  cancel?: () => void;
};

let tasks: Task[] = [];
const listeners = new Set<() => void>();
const feeds = new Map<string, Set<(e: PlanFeed) => void>>();
let seq = 0;

function emit() {
  for (const l of listeners) l();
}

export function updateTask(id: string, p: Partial<Task>) {
  if (!tasks.some((t) => t.id === id)) return;
  tasks = tasks.map((t) => (t.id === id ? { ...t, ...p } : t));
  emit();
}

function errorText(e: unknown): string {
  return e instanceof Error && e.message ? e.message : "It did not finish. Try again.";
}

function follow(id: string, work: Promise<string>) {
  work.then(
    (href) => updateTask(id, { state: "done", href, error: undefined }),
    (e) => updateTask(id, { state: "failed", error: errorText(e) }),
  );
}

// startTask adds a task for work that has just started. work resolves to the
// page that shows the result; live(id) is the screen that shows it running.
// retry, when given, runs it again after a failure.
export function startTask(
  t: { kind: TaskKind; label: string; caseId?: string; target?: string; live: (id: string) => string; retry?: () => Promise<string> },
  work: Promise<string>,
): string {
  const id = `task-${++seq}`;
  tasks = [{ id, kind: t.kind, label: t.label, caseId: t.caseId, target: t.target, state: "running", since: Date.now(), live: t.live(id), retry: t.retry, feed: t.kind === "plan" ? [] : undefined }, ...tasks];
  emit();
  follow(id, work);
  return id;
}

export function retryTask(id: string) {
  const t = tasks.find((x) => x.id === id);
  if (!t?.retry) return;
  updateTask(id, { state: "running", since: Date.now(), error: undefined, stages: [] });
  follow(id, t.retry());
}

export function dismissTask(id: string) {
  tasks = tasks.filter((t) => t.id !== id);
  feeds.delete(id);
  emit();
}

export function getTask(id: string): Task | undefined {
  return tasks.find((t) => t.id === id);
}

// The plan search running for this case and target, if any.
export function runningPlan(caseId: string, target: string): Task | undefined {
  return tasks.find((t) => t.kind === "plan" && t.state === "running" && t.caseId === caseId && t.target === target);
}

// A plan search's event, kept for a screen that comes back to it and passed
// to the screens watching it now.
export function pushPlanEvent(id: string, e: PlanFeed) {
  const t = getTask(id);
  if (!t) return;
  const p: Partial<Task> = { feed: [...(t.feed ?? []), e] };
  if (e.event === "reset") Object.assign(p, { feed: [e], done: 0, total: 0, since: e.data.since });
  if (e.event === "start") p.total = e.data.total;
  if (e.event === "move_started" || e.event === "move_done") Object.assign(p, { done: e.data.done, total: Math.max(t.total ?? 0, e.data.total) });
  updateTask(id, p);
  for (const f of feeds.get(id) ?? []) f(e);
}

// watchPlan replays a plan search's events so far, then passes on each new
// one, until the returned function is called.
export function watchPlan(id: string, on: (e: PlanFeed) => void): () => void {
  for (const e of getTask(id)?.feed ?? []) on(e);
  const set = feeds.get(id) ?? new Set();
  set.add(on);
  feeds.set(id, set);
  return () => set.delete(on);
}

function subscribe(l: () => void) {
  listeners.add(l);
  return () => listeners.delete(l);
}

const none: Task[] = [];

export function useTasks(): Task[] {
  return useSyncExternalStore(subscribe, () => tasks, () => none);
}

export function useTask(id: string | null): Task | undefined {
  const all = useTasks();
  return id ? all.find((t) => t.id === id) : undefined;
}

// Leaving the page while a task runs would end it: the browser asks first.
if (typeof window !== "undefined") {
  window.addEventListener("beforeunload", (e) => {
    if (tasks.some((t) => t.state === "running")) e.preventDefault();
  });
}

// A deferred promise: the plan step settles it when its search ends, however
// the screen is left.
export function deferred<T>() {
  let resolve!: (v: T) => void;
  let reject!: (e: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  // A search no one watches may fail unobserved.
  promise.catch(() => {});
  return { promise, resolve, reject };
}
