"use client";

import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import { slideIn } from "@/components/op/motion";

// A dark code block. `marks` puts a numbered label beside a line (0-based
// line index → number); the same numbers are explained in a <Legend>.
export function CodeBlock({ label, value, marks = {}, tags = {}, json = false, copy = true, letters = false }: {
  label: string;
  value: string;
  marks?: Record<number, number>;
  /** Show marks as A, B, C… so they are not mixed up with numbered steps nearby (1 Dec). */
  letters?: boolean;
  /** Plain words on a highlighted line, in place of a numbered mark (1 Dec). */
  tags?: Record<number, string>;
  json?: boolean;
  copy?: boolean;
}) {
  const pre = useRef<HTMLPreElement>(null);
  const [status, setStatus] = useState("");

  async function onCopy() {
    try {
      await navigator.clipboard.writeText(value);
      setStatus(`${label} copied.`);
    } catch {
      const selection = window.getSelection();
      if (selection && pre.current) {
        const range = document.createRange();
        range.selectNodeContents(pre.current);
        selection.removeAllRanges();
        selection.addRange(range);
        setStatus("Text selected. Use your device’s copy command.");
      } else setStatus("Copy unavailable.");
    }
  }

  return (
    <div className="dev-code">
      <header>
        <span>{label}</span>
        {copy && (
          <button type="button" aria-label={`Copy ${label}`} onClick={onCopy}>
            {status.endsWith("copied.") ? "Copied" : "Copy"}
          </button>
        )}
      </header>
      <pre ref={pre} tabIndex={0} aria-label={label}>
        {value.split("\n").map((line, i) => {
          const n = marks[i];
          const tag = tags[i];
          return (
            <span key={i} className={n || tag ? (tag ? "dev-ln on tagged" : "dev-ln on") : "dev-ln"}>
              <span className="g">{n ? <><span className="dev-dot" aria-hidden="true">{markText(n, letters)}</span><span className="sr-only">Label {markText(n, letters)}:</span></> : null}</span>
              <span className="t">{json ? <Json line={line} /> : line}{tag ? null : "\n"}</span>
              {tag ? <span className="dev-tag">{tag}{"\n"}</span> : null}
            </span>
          );
        })}
      </pre>
      <p role="status" className="sr-only">{status}</p>
    </div>
  );
}

function Json({ line }: { line: string }) {
  const parts = line.split(/("(?:[^"\\]|\\.)*"|\b(?:-?\d+(?:\.\d+)?|true|false|null)\b)/g);
  return parts.map((part, i) => {
    if (i % 2 === 0) return part;
    if (!part.startsWith('"')) return <span key={i} className="jn">{part}</span>;
    return <span key={i} className={parts[i + 1]?.trimStart().startsWith(":") ? "jk" : "js"}>{part}</span>;
  });
}

// A mark's label: 1, 2, 3… or A, B, C….
const markText = (n: number, letters: boolean) => (letters ? String.fromCharCode(64 + n) : String(n));

export function Legend({ items, letters = false }: { items: ReactNode[]; letters?: boolean }) {
  return (
    <ol className="dev-legend">
      {items.map((item, i) => (
        <li key={i}>
          <span className="dev-dot" aria-hidden="true">{markText(i + 1, letters)}</span>
          <span>{item}</span>
        </li>
      ))}
    </ol>
  );
}

export type TabItem<K extends string> = { key: K; label: string };

// Tabs with arrow-key movement, as the old portal had.
export function Tabs<K extends string>({ label, id, items, active, onSelect }: {
  label: string;
  id: string;
  items: TabItem<K>[];
  active: K;
  onSelect: (key: K) => void;
}) {
  function onKey(event: KeyboardEvent<HTMLButtonElement>, index: number) {
    const last = items.length - 1;
    const next = { ArrowLeft: index === 0 ? last : index - 1, ArrowRight: index === last ? 0 : index + 1, Home: 0, End: last }[event.key];
    if (next === undefined) return;
    event.preventDefault();
    onSelect(items[next].key);
    document.getElementById(`${id}-${items[next].key}-tab`)?.focus();
  }
  // Canvas "Tab switching" C (1 Dec): the white pill slides to the picked tab
  // and the panel slides in from the side you moved towards.
  const row = useRef<HTMLDivElement>(null);
  const [pill, setPill] = useState<{ left: number; width: number } | null>(null);
  const was = useRef(active);
  useLayoutEffect(() => {
    const b = row.current?.querySelector<HTMLElement>(`#${CSS.escape(`${id}-${active}-tab`)}`);
    if (b) setPill({ left: b.offsetLeft, width: b.offsetWidth });
    const from = items.findIndex((i) => i.key === was.current);
    const to = items.findIndex((i) => i.key === active);
    if (was.current !== active) slideIn(document.getElementById(`${id}-panel`), to > from ? "fwd" : "back");
    was.current = active;
  }, [active, id, items]);
  return (
    <div ref={row} role="tablist" aria-label={label} className="dev-tabs">
      {pill ? <span aria-hidden="true" className="tab-pill" style={{ left: pill.left, width: pill.width }} /> : null}
      {items.map((item, index) => (
        <button
          key={item.key}
          type="button"
          role="tab"
          id={`${id}-${item.key}-tab`}
          aria-selected={active === item.key}
          aria-controls={`${id}-panel`}
          tabIndex={active === item.key ? 0 : -1}
          onClick={() => onSelect(item.key)}
          onKeyDown={(event) => onKey(event, index)}
        >
          {item.label}
        </button>
      ))}
    </div>
  );
}

export const json = (value: unknown) => JSON.stringify(value, null, 2);

/** 0-based index of the first line containing `needle`, for code labels. */
export function lineOf(text: string, needle: string) {
  return text.split("\n").findIndex((line) => line.includes(needle));
}

/** Build a marks map from [needle, number] pairs, skipping missing lines. */
export function marksFor(text: string, pairs: [string, number][]) {
  const marks: Record<number, number> = {};
  for (const [needle, n] of pairs) {
    const at = lineOf(text, needle);
    if (at >= 0) marks[at] = n;
  }
  return marks;
}


// At the bottom of a picker page a light scroll up does nothing; a few quicker
// scrolls up (about 3 wheel notches within half a second) leave (1 Dec).
export function useHoldAtEnd() {
  useEffect(() => {
    let sum = 0;
    let last = 0;
    const onWheel = (e: WheelEvent) => {
      const doc = document.scrollingElement ?? document.documentElement;
      const atEnd = window.scrollY >= doc.scrollHeight - window.innerHeight - 2;
      const inPanel = (e.target as HTMLElement | null)?.closest?.(".dev-det, .dev-list .sc");
      if (!atEnd || e.deltaY >= 0 || inPanel) return;
      const now = performance.now();
      if (now - last > 500) sum = 0;
      last = now;
      sum += -e.deltaY;
      if (sum < 300) e.preventDefault();
    };
    window.addEventListener("wheel", onWheel, { passive: false });
    return () => window.removeEventListener("wheel", onWheel);
  }, []);
}
