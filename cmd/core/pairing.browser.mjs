import { chromium } from "playwright-core";
import { readFileSync } from "node:fs";
import assert from "node:assert/strict";

const { password, link, fingerprint, spki } = JSON.parse(readFileSync(0, "utf8"));
const browser = await chromium.launch({
  channel: process.platform === "win32" ? "msedge" : "chrome",
  args: ["--ignore-certificate-errors-spki-list=" + spki],
});
try {
  const page = await browser.newPage({ locale: "en-GB" });
  page.setDefaultTimeout(8000);
  await page.goto(link);
  await page.getByLabel("Owner password").fill(password);
  await page.getByRole("button", {name: "Sign in"}).click();
  const consent = page.locator("[data-consent]");
  assert.equal(await consent.locator("strong").innerText(), fingerprint);
  await consent.getByPlaceholder("Device name").fill("Deck pairing test");
  await consent.getByRole("button", {name:"Fingerprints match, authorize"}).click();
  await page.getByText("Approval recorded. Return to the initiating app to verify connection.").waitFor();
} finally {
  await browser.close();
}
