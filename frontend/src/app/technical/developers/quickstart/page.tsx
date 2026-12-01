import type { Metadata } from "next";
import Link from "next/link";
import { OldHashRedirect, QuickRequest } from "../quickstart";
import { CodeBlock, Legend } from "../dev-ui";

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
        <h1>Quickstart</h1>
        <p className="dev-sub">Create an API key, send one request and get the answer.</p>
      </div>
      <div className="dev-quick">
        <section className="dev-card" aria-labelledby="qs-key">
          <h2 id="qs-key">Get an API key</h2>
          <ol className="dev-fine dev-key-steps">
            <li>Sign in with Google at the top right</li>
            <li>Click on your profile</li>
            <li>Open <Link href="/settings">Settings</Link></li>
            <li>Go to <b>API keys</b></li>
          </ol>
          <p className="dev-fine">Note: Each key can make 200 requests a day.</p>
          <div className="dev-key">
            <span>Shown once. Copy it now.</span>
            <span className="m" aria-hidden="true">op_7f3c2e…b81a91e</span>
          </div>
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
