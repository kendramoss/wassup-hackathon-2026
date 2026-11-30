import type { Metadata } from "next";
import Link from "next/link";
import { copy } from "@/lib/copy";
import { McpSetup } from "./setup";
import { Crumb } from "../dev-ui";

export const metadata: Metadata = { title: "Developers: MCP server" };

const repo = copy.landing.repo;

export default function Page() {
  return (
    <>
      <div className="dev-head">
        <Crumb page="MCP server" />
        <h1>Connect your AI agent</h1>
        <p className="dev-sub">
          MCP is a standard way for AI agents to use outside tools. Add our server once, and your agent can use 22 UndeLabs tools by itself.
        </p>
      </div>
      <div className="dev-two">
        <div className="dev-col">
          <ol className="dev-steps">
            {["Choose your agent in the tabs.", "Copy the setup.", <>Put your API key where it says <code>op_...</code>.</>, "Run it, then ask your agent a question."].map((step, i) => (
              <li key={i}><span className="n" aria-hidden="true">{i + 1}</span><span>{step}</span></li>
            ))}
          </ol>
          <div className="dev-note">
            <b>Try this question</b>
            “What is the likely origin of a heat gun assembled in Thailand from a motor and control board made in China?”
          </div>
          <div className="dev-note">
            <b>No API key?</b>
            <span>Leave out the key. You can still use the tools, but keep the <code>case_access_key</code> that <code>predict_origin</code> returns and send it on later calls.</span>
          </div>
          <a href={`${repo}/blob/main/docs/MCP.md`} className="dev-fine" style={{ color: "var(--ok)" }}>Full MCP guide and tested transcripts ↗</a>
        </div>
        <div className="dev-col">
          <McpSetup />
          <div className="dev-card dev-tbl" style={{ padding: "8px 22px" }}>
            <div className="r kv" style={{ gridTemplateColumns: "160px 1fr" }}><b>Long tasks</b><span>A production plan can take a few minutes. Gemini CLI waits 10 minutes by default. In Google ADK, set <code>sse_read_timeout=900</code>.</span></div>
            <div className="r kv" style={{ gridTemplateColumns: "160px 1fr" }}><b>Retrying safely</b><span>Send the same <code>idempotency_key</code> when you retry a plan, so it does not run twice.</span></div>
            <div className="r kv" style={{ gridTemplateColumns: "160px 1fr" }}><b>File size</b><span>Up to 12 MB per request, about 8 MB of photos.</span></div>
            <div className="r kv" style={{ gridTemplateColumns: "160px 1fr" }}><b>Limits</b><span>Each tool call counts against its REST route’s limit. See each tool’s limit in <Link href="/technical/developers/tools">Pick a tool</Link>.</span></div>
          </div>
        </div>
      </div>
    </>
  );
}
