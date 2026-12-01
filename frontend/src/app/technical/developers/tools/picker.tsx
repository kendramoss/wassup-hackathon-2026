"use client";

import { useState, useSyncExternalStore, type ReactNode } from "react";
import { copy } from "@/lib/copy";
import { filterTools, rates, toolGroups, tools, type Tool, type ToolGroup, type ToolName } from "../catalog";
import { CodeBlock, Legend, json, marksFor, useHoldAtEnd } from "../dev-ui";
import { fieldInfo, toolExamples } from "../examples";

const repo = copy.landing.repo;
const names = new Set<string>(tools.map((t) => t.name));

// The picked tool lives in the URL hash (#search_rulings), so a link can open one.
function picked() {
  const hash = decodeURIComponent(window.location.hash.slice(1));
  return names.has(hash) ? (hash as ToolName) : "predict_origin";
}
function onHash(listener: () => void) {
  window.addEventListener("hashchange", listener);
  return () => window.removeEventListener("hashchange", listener);
}
export function pick(name: string) {
  window.history.replaceState(window.history.state, "", `#${name}`);
  window.dispatchEvent(new Event("hashchange"));
}

// Labels on the predict_origin output; other tools show their example plain.
const outputLabels: Partial<Record<ToolName, { pairs: [string, number][]; items: ReactNode[] }>> = {
  predict_origin: {
    pairs: [['"id"', 1], ['"origin_country"', 2], ['"calibrated_confidence"', 3], ['"cited_rulings"', 4], ['"disclaimer"', 5]],
    items: [
      "The case ID. Other tools need it.",
      "The likely origin.",
      <>How sure, from 0 to 1. Use this, not <code>confidence</code>.</>,
      <>Past official decisions used. Open one with <code>get_ruling</code>.</>,
      "Always show this to your users.",
    ],
  },
};

export function ToolPicker() {
  const active = useSyncExternalStore(onHash, picked, () => "predict_origin" as ToolName);
  const [query, setQuery] = useState("");
  const shown = filterTools(query);
  const tool = tools.find((t) => t.name === active) ?? tools[0];

  useHoldAtEnd();
  return (
    <div className="dev-pick">
      <div className="dev-card dev-list">
        <div className="s">
          <label>
            <span className="sr-only">Search tools</span>
            <input type="search" placeholder={`Search ${tools.length} tools`} value={query} onChange={(e) => setQuery(e.target.value)} />
          </label>
        </div>
        <div className="sc" role="region" aria-label="Tools" tabIndex={0}>
          {(Object.keys(toolGroups) as ToolGroup[]).map((group) => {
            const items = shown.filter((t) => t.group === group);
            if (!items.length) return null;
            return (
              <div key={group}>
                <p className="gh">{toolGroups[group]}</p>
                {items.map((t) => (
                  <button key={t.name} type="button" className="dev-li" aria-pressed={t.name === tool.name} aria-controls="tool-detail" onClick={() => pick(t.name)}>
                    <span className="p">{t.name}</span>
                    <span className={`dev-pill ${t.rate}`}>{t.rate}</span>
                  </button>
                ))}
              </div>
            );
          })}
          {!shown.length && <p className="dev-fine" style={{ padding: "12px 8px" }}>No tool matches. Try a word like ruling, plan or tariff.</p>}
        </div>
        <p role="status" className="sr-only">{shown.length} tools match. Showing {tool.name}.</p>
      </div>
      <ToolDetail key={tool.name} tool={tool} />
    </div>
  );
}

function ToolDetail({ tool }: { tool: Tool }) {
  const example = toolExamples[tool.name as ToolName];
  const input = json(example.input);
  const output = json(example.output);
  const fields = [...new Set([...(tool.required ?? []), ...Object.keys(example.input)])];
  const labels = outputLabels[tool.name as ToolName];

  return (
    <section id="tool-detail" className="dev-card dev-det" aria-labelledby="tool-name">
      <div className="dev-det-head">
        <div>
          <h2 id="tool-name" className="name m" style={{ margin: 0 }}>{tool.name}</h2>
          <p>{tool.summary}</p>
        </div>
        <div className="dev-det-tags">
          <span className={`dev-pill ${tool.rate}`}>{tool.rate} · {rates[tool.rate]} a minute</span>
          <span className="dev-pill basic">REST: {tool.rest}</span>
        </div>
      </div>
      <div className="dev-det-body">
        <div className="dev-col" style={{ gap: 20 }}>
          <div>
            <h3>What you send</h3>
            <div className="dev-tbl">
              <div className="r h f" style={{ gridTemplateColumns: "150px 76px 1fr" }}><span>Input</span><span /><span>What it means</span></div>
              {fields.map((f) => (
                <div key={f} className="r f" style={{ gridTemplateColumns: "150px 76px 1fr" }}>
                  <span className="m" style={{ fontSize: 13, overflowWrap: "anywhere" }}>{f}</span>
                  {tool.required ? <span className={tool.required.includes(f as never) ? "dev-req" : "dev-opt"}>{tool.required.includes(f as never) ? "required" : "optional"}</span> : <span />}
                  <span>{fieldInfo[f] ?? "See the MCP guide."}</span>
                </div>
              ))}
            </div>
            <p className="dev-fine" style={{ marginTop: 8 }}>
              More optional inputs are in the <a href={`${repo}/blob/main/docs/MCP.md#tools`}>MCP guide ↗</a>.
            </p>
          </div>
          <div className="dev-uses">
            <div><b>Use it when</b><br />{tool.useWhen}</div>
            {tool.next && (
              <div>
                <b>Use next</b><br />
                {tool.next.map((n, i) => (
                  <span key={n}>
                    {i > 0 && " or "}
                    <button type="button" className="m" onClick={() => pick(n)}>{n}</button>
                  </span>
                ))}
              </div>
            )}
          </div>
          {example.note && <p className="dev-fine">{example.note}</p>}
        </div>
        <div className="dev-col" style={{ gap: 10 }}>
          <CodeBlock label="What you send · example" value={input} json />
          <CodeBlock label="What you get back · example" value={output} json copy={false} marks={labels ? marksFor(output, labels.pairs) : {}} />
          {labels && <Legend items={labels.items} />}
        </div>
      </div>
    </section>
  );
}
