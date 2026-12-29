import test from "node:test";
import assert from "node:assert/strict";
import { createPlan } from "../../../deploy/install/plan.mjs";
import preview from "../../../deploy/install/preview.json" with { type: "json" };

const choices = [false, true];
// Exercise the full command matrix with a compatible release, even before
// the first public Hub kit exists. Live gaps are tested separately.
const available = structuredClone(preview);
available.components.hub = { selected: { tag: "hub-test", files: choices.flatMap(notifications =>
  ["amd64","arm64"].map(arch => ({ arch, notifications, sha256: "a".repeat(64),
    url: "https://example.invalid/" + arch + (notifications ? "-messages" : "") + ".zip" }))) } };

for (const language of ["zh", "en"]) {
  test(language + " · one scoped prompt per participating device", () => {
    for (const mode of ["local", "split", "existing", "desktop"]) {
      for (const network of mode === "split" ? ["lan", "tailscale"] : [null]) {
        for (const cli of choices) for (const deck of choices) for (const notifications of choices) {
          const input = { language, mode, network, cli, deck, notifications };
          const { steps, error } = createPlan(input, available);
          if ((mode === "desktop" && (cli || !deck || notifications)) ||
              (mode === "existing" && (notifications || !(cli || deck)))) {
            assert.ok(error);
            assert.deepEqual(steps, []);
            continue;
          }
          assert.equal(error, null);
          const targets = {
            local: ["local"], existing: ["computer"], desktop: ["computer"],
            split: cli || deck ? ["server", "computer"] : ["server"],
          };
          assert.deepEqual(steps.map(s => s.target), targets[mode]);
          for (const { target, services, text } of steps) {
            const computer = target !== "server";
            const host = target !== "computer";
            assert.equal(text.includes("bash setup-server.sh"), target === "server");
            assert.equal(text.includes(" --notifications"), target === "server" && notifications);
            const command = text.split("\n").find(line => line.startsWith(".\\setup.ps1 "));
            assert.equal(!!command, computer);
            if (computer) {
              const role = mode === "local" ? "Local" : mode === "desktop" ? "Desktop" : "Existing";
              assert.ok(command.startsWith(".\\setup.ps1 -Mode " + role));
              assert.equal(command.includes(" -Cli"), cli);
              assert.equal(command.includes(" -Deck"), deck);
              assert.equal(command.includes(" -Notifications"), host && notifications);
              assert.equal(command.includes(" -Kit "), host);
              assert.equal(command.includes(" -Origin "), role === "Existing");
            }
            assert.equal(text.includes("PostgreSQL"), host);
            assert.equal(text.includes("Git Memory"), host);
            assert.equal(text.includes("Messenger"), host && notifications);
            assert.equal(text.includes("MQTT"), host && notifications);
            assert.equal(services.includes("Messenger + MQTT"), host && notifications);
            assert.equal(text.includes("Tailscale"), network === "tailscale");
            assert.equal(text.includes("wumode.exe"), computer && cli);
            assert.equal(text.includes(".msi"), computer && deck);
            assert.equal(text.match(/SHA-256 [a-f0-9]{64}/g)?.length || 0,
              (computer ? Number(cli) + Number(deck) : 0) + (host ? 2 : 0));
            assert.equal(text.includes("arm64-messages.zip"), host && notifications);
            assert.equal(text.includes("amd64.zip"), host && !notifications);
            assert.doesNotMatch(text, /Supervisor|--insecure|curl .*\|/i);
            assert.match(text, /TLS/);
            if (target === "computer" && mode !== "desktop") {
              assert.match(text, /不安装或启动服务器|Do not install or start a server/);
              assert.doesNotMatch(text, /WuMode-Hub\/releases/);
            }
            if (host) assert.match(text, /只有源码时报告缺包|only source is available/);
          }
        }
      }
    }
  });
}

test("do not interpolate private input or guess a deployment", () => {
  const valid = { mode: "split", network: "lan", language: "zh", cli: true, deck: false, notifications: false };
  for (const override of [{mode: "other"}, {network: null}, {network: "public"}, {cli: "false"},
    {mode: "local"}, {language: "fr"}, {host: "injected address"}, {password: "secret"}]) {
    const plan = createPlan({ ...valid, ...override });
    assert.ok(plan.error);
    assert.deepEqual(plan.steps, []);
    assert.doesNotMatch(JSON.stringify(plan), /injected|secret/);
  }
});
