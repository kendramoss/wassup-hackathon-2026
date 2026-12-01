"use client";

import { useState } from "react";
import { CodeBlock, Tabs, lineOf } from "../dev-ui";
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
        {/* Plain labels on the two lines that matter, not numbers (1 Dec). */}
        <CodeBlock
          key={client}
          label={setup.where}
          value={code}
          tags={tagsFor(code, [
            ["op_...", client === "claude" ? "Your API key. The relay sends it for you." : "Your API key goes here"],
            [mcpEndpoint.replace("https://", ""), "Server address. Do not change it."],
            ["@undelabs/mcp", "Our relay, run with npx"],
          ])}
        />
        <p className="dev-fine">{setup.note}</p>
      </div>
    </>
  );
}

// The line index for each needle, with the words to show on it.
function tagsFor(code: string, pairs: [string, string][]) {
  const tags: Record<number, string> = {};
  for (const [needle, words] of pairs) {
    const at = lineOf(code, needle);
    if (at >= 0 && tags[at] === undefined) tags[at] = words;
  }
  return tags;
}
