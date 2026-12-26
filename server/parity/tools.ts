/**
 * Writes the MCP server's tool registry to internal/mcp/tools.json:
 * `bun --tsconfig-override=server/parity/tools.tsconfig.json server/parity/tools.ts` (in the repository root).
 * The schemas are the ones the server itself answers tools/list with.
 */
import { WebStandardStreamableHTTPServerTransport } from "@modelcontextprotocol/sdk/server/webStandardStreamableHttp.js";
import { version } from "../../package.json";
import { API_SCOPES } from "../../src/lib/api-tokens";
import type { Grant } from "../../src/lib/server/auth/grant";
import {
  createMcpServer,
  MCP_INSTRUCTIONS,
} from "../../src/lib/server/mcp/server";
import { TOOLS } from "../../src/lib/server/mcp/tools/index";

const grant = {
  userId: "-",
  scopes: [...API_SCOPES],
  accountIds: null,
  categoryIds: null,
  hiddenFields: [],
} as unknown as Grant;

const server = createMcpServer(grant, "http://localhost");
const transport = new WebStandardStreamableHTTPServerTransport({
  sessionIdGenerator: undefined,
  enableJsonResponse: true,
});
await server.connect(transport);
const response = await transport.handleRequest(
  new Request("http://localhost/api/mcp", {
    method: "POST",
    headers: {
      accept: "application/json, text/event-stream",
      "content-type": "application/json",
    },
    body: JSON.stringify({ jsonrpc: "2.0", id: 1, method: "tools/list" }),
  }),
);
const { result } = (await response.json()) as {
  result: { tools: { name: string }[] };
};
const listed = new Map(result.tools.map((t) => [t.name, t]));
const tools = TOOLS.map((t) => {
  const wire = listed.get(t.name);
  if (!wire) throw new Error(`${t.name} is not listed`);
  return {
    scopes: t.scopes,
    unavailableWhen: t.unavailableWhen ?? [],
    tool: wire,
  };
});

await Bun.write(
  new URL("../internal/mcp/tools.json", import.meta.url),
  JSON.stringify({ version, instructions: MCP_INSTRUCTIONS, tools }, null, 1) +
    "\n",
);
process.exit(0);
