"use client";

import { useState } from "react";
import { CodeBlock, Legend, Tabs, marksFor } from "../dev-ui";
import { mcpEndpoint, setupExamples } from "../examples";

type Client = keyof typeof setupExamples;
const clients = Object.entries(setupExamples).map(([key, s]) => ({ key: key as Client, label: s.label }));

// Break the one-line commands at their flags so the labels sit on their own lines.
const pretty = (code: string) => (code.includes("\n") ? code : code.replace(/ (--header|unde https)/g, " \\\n  $1"));

export function McpSetup() {
  const [client, setClient] = useState<Client>("gemini");
  const setup = setupExamples[client];
  const code = pretty(setup.code);
  return (
    <>
      <Tabs label="Your agent" id="mcp" items={clients} active={client} onSelect={setClient} />
      <div id="mcp-panel" role="tabpanel" aria-labelledby={`mcp-${client}-tab`} className="dev-col" style={{ gap: 12 }}>
        <CodeBlock
          key={client}
          label={setup.where}
          value={code}
          marks={marksFor(code, [["op_...", 1], [mcpEndpoint.replace("https://", ""), 2], ["@undelabs/mcp", 2]])}
        />
        <Legend
          items={[
            client === "claude"
              ? <>Your API key. The relay sends it to the server for you.</>
              : <>Your API key. On MCP it goes in an <code>Authorization: Bearer</code> header.</>,
            client === "claude" ? "Our relay, run with npx. It connects to the UndeLabs server." : "The UndeLabs server address. Do not change it.",
          ]}
        />
        <p className="dev-fine">{setup.note}</p>
      </div>
    </>
  );
}
