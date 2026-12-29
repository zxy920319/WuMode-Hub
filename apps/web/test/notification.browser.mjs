import assert from "node:assert/strict";
export async function testNotices(page, project) {
  const dialog = page.locator(".notice-drawer[open]");
  const bell = page.locator(".notice-bell");
  const notices = ["a", "b", "c"].map((id, i) => ({
    id,
    revision: 1,
    project,
    ticket: "fixture",
    type: i === 2 ? "ticket.blocked" : "ticket.progress",
    source: "Hub",
    title: "更新 " + id,
    message: "测试摘要",
    actions: [],
    priority: i === 2 ? "high" : "low",
    state: "active",
    updated: 1773130200 - i * 60,
    expires_at: "2099-01-01T00:00:00Z",
    read: false,
    acknowledged: false,
  }));
  let stale = true;
  let prefs = {},
    devices = [];
  const route = "**/app/messenger/*";
  await page.route(route, async (r) => {
    const req = r.request(),
      path = req.url().split("/").pop();
    const body = req.postDataJSON();
    if (path === "state") {
      if (stale) {
        stale = false;
        return r.fulfill({ status: 409, json: {} });
      }
      const n = notices.find((n) => n.id === body.id);
      if (["read", "unread"].includes(body.action))
        n.read = body.action === "read";
      if (body.action === "dismissed") n.dismissed = true;
      if (body.action === "snooze") n.sleep = true;
    }
    if (path === "preferences" && body) prefs = body;
    if (path === "push" && body) {
      if (body.remove) devices = [];
      else
        devices = [
          (await import("node:crypto"))
            .createHash("sha256")
            .update(body.subscription.endpoint)
            .digest("hex"),
        ];
    }
    return r.fulfill({
      json:
        {
          active: notices.filter((n) => !n.dismissed && !n.sleep),
          history: notices,
          preferences: prefs,
          push: { devices, publicKey: "AQID" },
          state: { ok: true },
        }[path] || [],
    });
  });
  await page.evaluate(() => {
    let sub = null;
    Object.defineProperty(navigator, "serviceWorker", {
      configurable: true,
      value: {
        getRegistration: async () => ({
          active: true,
          pushManager: {
            getSubscription: async () => sub,
            subscribe: async () =>
              (sub = {
                endpoint: "https://fixture.invalid/push",
                toJSON: () => ({ endpoint: sub.endpoint }),
                unsubscribe: async () => {
                  sub = null;
                },
              }),
          },
        }),
      },
    });
    window.Notification = { requestPermission: async () => "denied" };
    window.dispatchEvent(new Event("online"));
  });
  const input = page.getByRole("textbox", { name: "新任务" });
  await input.fill("保留我的草稿");
  await bell.getByText("2").waitFor();
  await bell.locator("svg").waitFor();
  await bell.click();
  await dialog.getByText("全部已读").click();
  await dialog.getByText(/更改未确认/).waitFor();
  assert.ok(notices.every((n) => !n.read));
  await dialog.getByText("全部已读").click();
  await bell.locator("b").waitFor({ state: "detached" });
  assert.ok(notices.every((n) => n.read && !n.acknowledged));
  await dialog.getByText("待处理", { exact: true }).click();
  await dialog.getByText("标为未读").click();
  await bell.getByText("1").waitFor();
  await dialog.getByText("15 分钟后提醒").click();
  await dialog.getByText("暂无通知").waitFor();
  await dialog.getByText("全部", { exact: true }).click();
  await dialog.getByText("归档", { exact: true }).click();
  await dialog.getByText("暂无通知").waitFor();
  await dialog.getByText("历史", { exact: true }).click();
  await dialog.getByText("已归档").waitFor();
  await dialog.getByLabel("通知设置").click();
  await dialog.getByText("在本设备启用").click();
  await dialog.getByText(/权限未获批准/).waitFor();
  assert.equal(devices.length, 0);
  await page.evaluate(
    () => (window.Notification.requestPermission = async () => "granted"),
  );
  await dialog.getByText("在本设备启用").click();
  await dialog.getByText("取消本设备订阅").click();
  await dialog.getByText("已取消订阅").waitFor();
  assert.equal(devices.length, 0);
  await dialog.getByText(/每日定时摘要/).click();
  await dialog.getByText("保存设置").click();
  await dialog.getByText("已保存").waitFor();
  assert.equal(prefs.digest, 540);
  await page.keyboard.press("Escape");
  await dialog.waitFor({ state: "hidden" });
  assert.equal(await input.inputValue(), "保留我的草稿");
  assert.ok(await bell.evaluate((el) => document.activeElement === el));
  await input.fill("");
  await page.unroute(route);
  await page.reload();
  await page.getByText("检查日历同步").waitFor();
}
