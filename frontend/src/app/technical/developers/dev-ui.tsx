"use client";

import Link from "next/link";
import { useRef, useState, type KeyboardEvent, type ReactNode } from "react";

// A dark code block. `marks` puts a numbered label beside a line (0-based
// line index → number); the same numbers are explained in a <Legend>.
export function CodeBlock({ label, value, marks = {}, json = false, copy = true }: {
  label: string;
  value: string;
  marks?: Record<number, number>;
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
          return (
            <span key={i} className={n ? "dev-ln on" : "dev-ln"}>
              <span className="g">{n ? <><span className="dev-dot" aria-hidden="true">{n}</span><span className="sr-only">Label {n}:</span></> : null}</span>
              <span className="t">{json ? <Json line={line} /> : line}{"\n"}</span>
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

export function Legend({ items }: { items: ReactNode[] }) {
  return (
    <ol className="dev-legend">
      {items.map((item, i) => (
        <li key={i}>
          <span className="dev-dot" aria-hidden="true">{i + 1}</span>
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
  return (
    <div role="tablist" aria-label={label} className="dev-tabs">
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

// Where you are in Developers (30 Nov): "Developers / Quickstart", in place of
// the small heading that named the page above its title.
export function Crumb({ page }: { page: string }) {
  return (
    <nav aria-label="Breadcrumb" className="dev-crumb">
      <Link href="/technical/developers/quickstart">Developers</Link>
      <span aria-hidden="true">/</span>
      <span aria-current="page">{page}</span>
    </nav>
  );
}
