"use client";

import { useSyncExternalStore } from "react";

// The background task queue: checks and plan searches the user sent to the
// background so they could start another check meanwhile. The server works
// only while the browser keeps the request open, so a task lives here, in
// the page's memory, not in a component: it carries on across client
// navigations and ends if the tab is closed or reloaded.

export type TaskKind = "check" | "plan";
export type TaskState = "running" | "done" | "failed";

export type Task = {
  id: string;
  kind: TaskKind;
  // What the task is about: the product's name, and for a plan its target.
  label: string;
  target?: string;
  state: TaskState;
  since: number;
  // Where the result is, once done; where to try again, once failed.
  href?: string;
  error?: string;
  retry?: () => Promise<string>;
};

let tasks: Task[] = [];
const listeners = new Set<() => void>();
let seq = 0;

function emit() {
  for (const l of listeners) l();
}

function patch(id: string, p: Partial<Task>) {
  tasks = tasks.map((t) => (t.id === id ? { ...t, ...p } : t));
  emit();
}

function errorText(e: unknown): string {
  return e instanceof Error && e.message ? e.message : "It did not finish. Try again.";
}

function follow(id: string, work: Promise<string>) {
  work.then(
    (href) => patch(id, { state: "done", href, error: undefined }),
    (e) => patch(id, { state: "failed", error: errorText(e) }),
  );
}

// adopt takes over work already running: it resolves to the page that shows
// the result. retry, when given, runs the task again after a failure;
// without it a failed task links to fallback.
export function adopt(t: { kind: TaskKind; label: string; target?: string; since?: number; fallback?: string; retry?: () => Promise<string> }, work: Promise<string>): string {
  const id = `task-${++seq}`;
  tasks = [...tasks, { id, kind: t.kind, label: t.label, target: t.target, state: "running", since: t.since ?? Date.now(), href: t.fallback, retry: t.retry }];
  emit();
  follow(id, work);
  return id;
}

export function retryTask(id: string) {
  const t = tasks.find((x) => x.id === id);
  if (!t?.retry) return;
  patch(id, { state: "running", since: Date.now(), error: undefined });
  follow(id, t.retry());
}

export function dismissTask(id: string) {
  tasks = tasks.filter((t) => t.id !== id);
  emit();
}

function subscribe(l: () => void) {
  listeners.add(l);
  return () => listeners.delete(l);
}

const none: Task[] = [];

export function useTasks(): Task[] {
  return useSyncExternalStore(subscribe, () => tasks, () => none);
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
  // A search no one adopted may fail unobserved.
  promise.catch(() => {});
  return { promise, resolve, reject };
}
