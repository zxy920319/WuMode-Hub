import { readFileSync } from "node:fs";
import assert from "node:assert/strict";
import { chromium } from "playwright-core";

const { url, project, name, value } = JSON.parse(readFileSync(0, "utf8"));
const browser = await chromium.launch({ channel: "msedge", headless: true });
try {
  const context = await browser.newContext({ locale: "zh-CN", ignoreHTTPSErrors: true, serviceWorkers: "block" });
  await context.addCookies([{ name, value, url, secure: true, httpOnly: true }]);
  const page = await context.newPage();
  page.setDefaultTimeout(7500);
  const errors = [];
  page.on("pageerror", e => errors.push(e.name));
  const click = (root, name) => root.getByRole("button", { name, exact: true }).click();
  await page.goto(url + "/app/#board?project=" + project);
  await click(page, "菜单");
  await click(page.locator("#project-menu"), "关于此项目");
  const panel = page.locator("dialog.workspace-panel[open]");
  await click(panel.locator(".workspace-jumps"), "项目设置");
  const spaces = panel.locator(".memory-spaces");
  await spaces.locator("summary").click();
  await click(spaces, "允许本次会话读取");
  const current = name => spaces.getByText("当前归属 · " + name, { exact: true }).waitFor();
  await current("WuMode");
  await spaces.getByLabel("迁出空间").selectOption("wumode");
  await spaces.getByLabel("加入空间").selectOption("other");
  await click(spaces, "预览影响");
  await spaces.getByText(/失去访问.*WuMode.*1 份/).waitFor();
  await click(spaces, "取消");
  await current("WuMode");
  await click(spaces, "预览影响");
  const writes = [];
  await page.route("**/owner/personal-memory", async route => {
    const body = route.request().postDataJSON();
    if (body.Action === "space_apply") {
      writes.push(body.RequestID);
      if (writes.length === 1) {
        const saved = await route.fetch();
        assert.ok(saved.ok());
        return route.abort();
      }
    }
    await route.continue();
  });
  await click(spaces, "确认变更");
  await click(spaces, "核对原请求");
  await current("Other");
  assert.equal(writes.length, 2);
  assert.equal(writes[0], writes[1]);
  await page.setViewportSize({ width: 375, height: 812 });
  await click(spaces, "预览撤销");
  await spaces.getByText(/确认后归属.*WuMode/).waitFor();
  assert.ok(await spaces.evaluate(el => el.scrollWidth <= el.clientWidth + 1));
  await click(spaces, "确认变更");
  await current("WuMode");
  assert.deepEqual(errors, []);
} finally {
  await browser.close();
}
