// Resolve only the schema2 import/export graph from the bundled contract.
// Local Fastify schema IDs use "Name#" instead of OpenAPI document pointers.
import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";

const contract = new URL("../../../../AI-Collaboration-Board-Docs/contracts/openapi.json", import.meta.url);
const { schemas } = JSON.parse(readFileSync(contract, "utf8")).components;
export const exportSchemas: Record<string, object> = {};

function include(name: string) {
  if (Object.hasOwn(exportSchemas, name)) return;
  if (!Object.hasOwn(schemas, name)) throw Error("Missing offline schema " + name);
  exportSchemas[name] = schemas[name];
  resolveReferences(schemas[name]);
}

function resolveReferences(value: unknown) {
  if (!value || typeof value !== "object") return;
  if ("$ref" in value) {
    const match = /^#\/components\/schemas\/(\w+)$/.exec(String(value.$ref));
    if (!match) throw Error("Unexpected offline schema reference");
    include(match[1]);
    value.$ref = match[1] + "#";
  }
  for (const child of Object.values(value)) resolveReferences(child);
}

for (const name of [
  "ExportBundle", "ExportBundleResponse", "ImportPreviewRequest", "ImportApplyRequest",
  "ImportPreview", "ImportApplied", "ImportPreviewResponse", "ImportAppliedResponse",
]) include(name);

// A docs change must never silently change acceptance of historical exports.
// This digest covers the exact JSON, including the collection order used by export-read.
const expected = "99c3bed5e61ff24976051ae930183b9193cc881c52e69dd3bbd9fe8804ab9a1c";
if (createHash("sha256").update(JSON.stringify(exportSchemas)).digest("hex") !== expected)
  throw Error("Offline schema2 contract changed. Verify export and restore compatibility.");
