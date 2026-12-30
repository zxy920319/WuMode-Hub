import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";
import { chromium } from "playwright-core";

const browser = await chromium.launch({ channel: process.platform === "win32" ? "msedge" : "chrome" });
try {
  for (const width of [1280, 360]) {
    const page = await browser.newPage({ viewport: { width, height: 900 } });
    const errors = [];
    page.on("pageerror", e => errors.push(e.message));
    page.on("request", r => { if (!r.url().startsWith("file:")) errors.push("external request"); });
    page.setDefaultTimeout(5000);
    // Keep tests away from the user's clipboard. Simulate both outcomes.
    await page.addInitScript(() => Object.defineProperty(navigator, "clipboard", {
      value: { writeText: async text => { if (window.deny) throw Error(); window.copied = text; } },
    }));
    await page.goto(pathToFileURL(process.argv[2]).href);
    const prompts = page.locator("textarea");
    const mode = page.locator("#mode");
    const noOverflow = async () => assert.ok(await page.evaluate(() =>
      document.documentElement.scrollWidth <= innerWidth));
    await prompts.first().waitFor();
    assert.equal(await prompts.count(), 2);
    await noOverflow();
    if (process.argv[3]) await page.screenshot({path: process.argv[3] + "/" + width + ".png", fullPage:true});
    await page.locator("#notifications").focus();
    await page.keyboard.press("Space");
    await page.selectOption("#access", "tailscale");
    assert.match(await prompts.first().inputValue(), /Tailscale.*[\s\S]*Messenger/);
    const copy = page.locator("article button");
    await copy.first().click();
    assert.equal(await page.evaluate(() => window.copied), await prompts.first().inputValue());
    await page.evaluate(() => { window.deny = true; });
    await copy.last().click();
    assert.ok(await prompts.last().evaluate(f => f.selectionStart === 0 && f.selectionEnd === f.value.length));
    await page.click("#language");
    assert.equal(await page.locator("html").getAttribute("lang"), "en");
    assert.match(await prompts.last().inputValue(), /existing Hub/);
    await noOverflow();
    await mode.selectOption("existing");
    assert.equal(await prompts.count(), 1);
    assert.doesNotMatch(await prompts.first().inputValue(), /MQTT|Messenger|Tailscale/);
    await page.uncheck("#deck");
    await page.uncheck("#cli");
    assert.equal(await prompts.count(), 0);
    assert.match(await page.innerText("#status"), /Select CLI/);
    await mode.selectOption("desktop");
    assert.match(await prompts.first().inputValue(), /\.msi/);
    await page.locator("article details summary").click();
    const evidence = await page.innerText("article details");
    assert.match(evidence, /\.msi.*SHA-256 [a-f0-9]{64}/);
    assert.match(evidence, /self-signed certificate/);
    assert.doesNotMatch(evidence, /wumode\.exe/);
    await noOverflow();
    await mode.selectOption("local");
    assert.equal(await prompts.count(), 1);
    assert.doesNotMatch(await prompts.first().inputValue(), /\.msi|wumode\.exe/);
    await page.uncheck("#notifications");
    assert.doesNotMatch(await prompts.first().inputValue(), /MQTT/);
    await noOverflow();
    assert.deepEqual(errors, []);
    console.log("PASS", width, browser.version());
    await page.close();
  }
} finally {
  await browser.close();
}
