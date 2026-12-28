import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

// Keep failure messages free of matched addresses and other configuration.
const root = fileURLToPath(new URL("../../../", import.meta.url));
const fixedDefaults = [
  /https?:\/\/github\.com\/zxy920319\//i,
  /Europe\/Dublin/,
  /\b[\w-]+\.tail[\da-f]+\.ts\.net\b/i,
  /\b(?!100\.64\.0\.0\/10\b)(?:10\.\d+|192\.168|172\.(?:1[6-9]|2\d|3[01])|100\.(?:6[4-9]|[7-9]\d|1[01]\d|12[0-7]))\.\d+\.\d+\b/,
];

function check(file) {
  const contents = readFileSync(join(root, file), "utf8");
  for (const [index, rule] of fixedDefaults.entries()) {
    assert.ok(!rule.test(contents), `${file}: check fixed default ${index + 1}`);
  }
}

test("Hub, PWA and installation defaults exclude personal destinations", () => {
  for (const file of [".env.example", "compose.yaml"]) check(file);
  for (const dir of ["cmd/core", "apps/web/src", "deploy/pi", "deploy/local", "integrations"]) {
    for (const name of readdirSync(join(root, dir), { recursive: true })) {
      if (!/\.(go|tsx?|js|mjs|ya?ml|sh|service|timer|html|sql)$/.test(name)) continue;
      if (/(?:_test\.go|\.(test|browser)\.mjs|^test-)/.test(name)) continue;
      check(join(dir, name));
    }
  }
});
