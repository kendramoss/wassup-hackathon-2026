import type { Metadata } from "next";
import Link from "next/link";
import { copy } from "@/lib/copy";
import { OldHashRedirect, QuickRequest } from "./quickstart";
import { CodeBlock, Legend } from "./dev-ui";

export const metadata: Metadata = { title: "Developers: Quickstart" };

const answer = `{ "prediction": {
    "origin_country": "China",
    "calibrated_confidence": 0.96,
    "cited_rulings": ["N328954"] },
  "disclaimer": "Not a ruling. …" }`;

export default function Page() {
  return (
    <>
      <OldHashRedirect />
      <div className="dev-head">
        <p className="dev-eyebrow">Quickstart</p>
        <h1>Use UndeLabs from your own code</h1>
        <p className="dev-sub">
          This page shows you how to check a product from your own software or AI agent, in 3 steps: make an API key, send one request, then read the answer.
        </p>
      </div>
      <div className="dev-quick">
        <section className="dev-card" aria-labelledby="qs-key">
          <h2 id="qs-key">Get an API key</h2>
          <p className="dev-fine">
            Sign in, open <b>Settings</b>, then <b>API keys</b>. Each key can make 200 requests a day.
          </p>
          <div className="dev-key">
            <span>Shown once. Copy it now.</span>
            <span className="m" aria-hidden="true">op_7f3c2e…b81a91e</span>
          </div>
          <p className="dev-fine">
            {copy.developers.keyLead}{" "}
            <Link href="/settings">{copy.developers.keyLink}</Link>
          </p>
        </section>
        <section className="dev-card" aria-labelledby="qs-send">
          <h2 id="qs-send">Send one request</h2>
          <p className="dev-fine">Use MCP if you work with an AI agent. Use REST if you write your own code.</p>
          <QuickRequest />
        </section>
        <section className="dev-card" aria-labelledby="qs-read">
          <h2 id="qs-read">Read the answer</h2>
          <p className="dev-fine">You get back a case. These four fields are all you need to start.</p>
          <CodeBlock
            label="Response · example"
            value={answer}
            json
            copy={false}
            marks={{ 1: 1, 2: 2, 3: 3, 4: 4 }}
          />
          <Legend
            items={[
              "The likely origin.",
              <span key="sure">How sure, from 0 to 1. Use this, not <code>confidence</code>.</span>,
              "Past official decisions the answer is based on.",
              "Always show this to your users.",
            ]}
          />
        </section>
      </div>
      <p className="dev-fine">
        Call from your server or a terminal, not from a web page: browsers block calls to our API from other sites. Local examples only. The answer is a likely result, not an official ruling.
      </p>
    </>
  );
}
