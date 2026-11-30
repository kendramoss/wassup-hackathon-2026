"use client";

import Link from "next/link";
import { useState, useSyncExternalStore } from "react";
import { copy } from "@/lib/copy";
import { rates } from "../catalog";
import { CodeBlock, Legend, json, marksFor } from "../dev-ui";
import { fieldInfo, restExample } from "../examples";
import { endpointId, restEndpoints, restGroups, type Endpoint } from "../rest";

const repo = copy.landing.repo;
const ids = new Map(restEndpoints.map((e) => [endpointId(e), e]));
const first = endpointId(restEndpoints[0]);

function picked() {
  const hash = window.location.hash.slice(1);
  return ids.has(hash) ? hash : first;
}
function onHash(listener: () => void) {
  window.addEventListener("hashchange", listener);
  return () => window.removeEventListener("hashchange", listener);
}
function pick(id: string) {
  window.history.replaceState(window.history.state, "", `#${id}`);
  window.dispatchEvent(new Event("hashchange"));
}

// Status codes and what to do, shared by every endpoint (docs/api/SECURITY.md).
const statuses = (ok: string): [string, string][] => [
  [ok, ok === "201" ? "It worked. The case is made." : ok === "204" ? "It worked. Nothing comes back." : "It worked."],
  ["400", "Something in the request is wrong. Read message: it names the field."],
  ["401", "Your key is wrong or turned off. Copy the whole key again."],
  ["404", "Not found, or it belongs to someone else."],
  ["429", "Too many requests. Wait the seconds in Retry-After, then try again."],
  ["503", "Busy or at today’s limit. Try again later."],
];

export function RestPicker() {
  const active = useSyncExternalStore(onHash, picked, () => first);
  const [query, setQuery] = useState("");
  const terms = query.toLowerCase().trim().split(/\s+/).filter(Boolean);
  const shown = restEndpoints.filter((e) => terms.every((t) => `${e.method} ${e.path} ${e.summary}`.toLowerCase().includes(t)));
  const endpoint = ids.get(active) ?? restEndpoints[0];

  return (
    <div className="dev-pick">
      <div className="dev-card dev-list">
        <div className="s">
          <label>
            <span className="sr-only">Search endpoints</span>
            <input type="search" placeholder="Search endpoints" value={query} onChange={(e) => setQuery(e.target.value)} />
          </label>
        </div>
        <div className="sc" role="region" aria-label="Endpoints" tabIndex={0}>
          {restGroups.map((group) => {
            const items = shown.filter((e) => e.group === group);
            if (!items.length) return null;
            return (
              <div key={group}>
                <p className="gh">{group}</p>
                {items.map((e) => {
                  const id = endpointId(e);
                  return (
                    <button key={id} type="button" className="dev-li" style={{ justifyContent: "flex-start", fontSize: 12 }} aria-pressed={id === endpointId(endpoint)} aria-controls="endpoint-detail" onClick={() => pick(id)}>
                      <span className={`dev-pill ${e.method}`} style={{ width: 54 }}>{e.method}</span>
                      <span className="p">{e.path}</span>
                    </button>
                  );
                })}
              </div>
            );
          })}
          {!shown.length && <p className="dev-fine" style={{ padding: "12px 8px" }}>No endpoint matches.</p>}
        </div>
        <a className="foot" href={`${repo}/blob/main/docs/api/openapi.yaml`}>All endpoints in the OpenAPI spec ↗</a>
        <p role="status" className="sr-only">{shown.length} endpoints match. Showing {endpoint.method} {endpoint.path}.</p>
      </div>
      <EndpointDetail key={endpointId(endpoint)} endpoint={endpoint} />
    </div>
  );
}

function EndpointDetail({ endpoint: e }: { endpoint: Endpoint }) {
  const ex = restExample(e);
  const fields = Object.keys(ex.body ?? {});
  const output = ex.output ? json(ex.output) : "";
  const needsKey = e.needsKey !== false;

  return (
    <section id="endpoint-detail" className="dev-card dev-det" aria-labelledby="endpoint-name">
      <div className="dev-det-head">
        <div>
          <h2 id="endpoint-name" style={{ margin: 0, display: "flex", alignItems: "center", gap: 10, flexWrap: "wrap" }}>
            <span className={`dev-pill ${e.method}`} style={{ minHeight: 26, fontSize: 13 }}>{e.method}</span>
            <span className="name m">{e.path}</span>
          </h2>
          <p>{e.summary}</p>
        </div>
        <div className="dev-det-tags">
          <span className={`dev-pill ${e.rate}`}>{e.rate} · {rates[e.rate]} a minute</span>
          <span className="dev-pill basic">{needsKey ? "needs your key" : "key optional"}</span>
          {e.tool && <Link className="dev-pill basic" href={`/technical/developers/tools#${e.tool}`} style={{ textDecoration: "none" }}>MCP: {e.tool}</Link>}
        </div>
      </div>
      <div className="dev-det-body">
        <div className="dev-col" style={{ gap: 20 }}>
          {fields.length > 0 && (
            <div>
              <h3>{e.method === "GET" ? "Query" : "Body (JSON)"}</h3>
              <div className="dev-tbl">
                <div className="r h" style={{ gridTemplateColumns: "150px 1fr" }}><span>Field</span><span>What it means</span></div>
                {fields.map((f) => (
                  <div key={f} className="r kv" style={{ gridTemplateColumns: "150px 1fr" }}>
                    <span className="m" style={{ fontSize: 13 }}>{f}</span>
                    <span>{fieldInfo[f] ?? "See the API reference."}</span>
                  </div>
                ))}
              </div>
            </div>
          )}
          <div>
            <h3>What the status code means</h3>
            <div className="dev-tbl">
              {statuses(ex.status).map(([code, text]) => (
                <div key={code} className="r" style={{ gridTemplateColumns: "52px 1fr", padding: "7px 0" }}>
                  <span className="m" style={{ fontWeight: 500, color: code.startsWith("2") ? "var(--ok)" : code === "503" ? "var(--fail)" : "var(--ink)" }}>{code}</span>
                  <span>{text}</span>
                </div>
              ))}
            </div>
            <p className="dev-fine" style={{ marginTop: 8 }}>
              Every error has the same shape: <code>{"{ code, message, details }"}</code>. <a href={`${repo}/blob/main/docs/api/SECURITY.md`}>Limits and all error codes ↗</a>
            </p>
          </div>
        </div>
        <div className="dev-col" style={{ gap: 10 }}>
          <CodeBlock label="Request · cURL" value={ex.command} marks={needsKey ? marksFor(ex.command, [["X-API-Key", 1]]) : {}} />
          {output ? (
            <CodeBlock label={`Response · ${ex.status} · example`} value={output} json copy={false} />
          ) : (
            <p className="dev-note">The response for this endpoint is in the <a href={`${repo}/blob/main/docs/api/openapi.yaml`}>OpenAPI spec ↗</a>.</p>
          )}
          {needsKey && <Legend items={[<>Your API key. REST takes it only in the <code>X-API-Key</code> header.</>]} />}
        </div>
      </div>
    </section>
  );
}
