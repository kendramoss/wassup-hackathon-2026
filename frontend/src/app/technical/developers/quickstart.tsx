"use client";

import { useRouter } from "next/navigation";
import { useEffect, useState } from "react";
import { CodeBlock, Legend, Tabs, marksFor } from "./dev-ui";
import { apiBase, keyHeader, setupExamples } from "./examples";

// Links from before the split (#mcp, #api, #tool-heading…) land on the
// matching page.
const oldHashes: Record<string, string> = {
  "#mcp": "/technical/developers/mcp",
  "#tool-heading": "/technical/developers/tools",
  "#api": "/technical/developers/rest",
  "#keys": "/technical/developers/rest",
  "#limits": "/technical/developers/rest",
};

export function OldHashRedirect() {
  const router = useRouter();
  useEffect(() => {
    const to = oldHashes[window.location.hash];
    if (to) router.replace(to);
  }, [router]);
  return null;
}

const rest = `curl -X POST ${apiBase}/v1/cases/predict \\
  -H "${keyHeader}" \\
  -H "Content-Type: application/json" \\
  -d '{"facts": "A heat gun assembled in Thailand
    from a motor and control board made in China."}'`;

const mcp = setupExamples.gemini.code.replace(" --header", " \\\n  --header").replace(" unde ", " \\\n  unde ");

export function QuickRequest() {
  const [mode, setMode] = useState<"mcp" | "rest">("rest");
  return (
    <>
      <Tabs
        label="How you connect"
        id="qs"
        items={[{ key: "mcp", label: "AI agent (MCP)" }, { key: "rest", label: "Your code (REST)" }]}
        active={mode}
        onSelect={setMode}
      />
      <div id="qs-panel" role="tabpanel" aria-labelledby={`qs-${mode}-tab`} style={{ display: "flex", flexDirection: "column", gap: 14 }}>
        {mode === "rest" ? (
          <>
            <CodeBlock label="Request · cURL" value={rest} letters marks={marksFor(rest, [["X-API-Key", 1], ['"facts"', 2]])} />
            <Legend letters items={["Your API key.", "Describe the product and where each part is made."]} />
          </>
        ) : (
          <>
            <CodeBlock label="Terminal · Gemini CLI" value={mcp} letters marks={marksFor(mcp, [["Bearer", 1], ["unde https", 2]])} />
            <Legend letters items={["Your API key.", "The UndeLabs MCP server. Then ask your agent about a product."]} />
          </>
        )}
      </div>
    </>
  );
}
