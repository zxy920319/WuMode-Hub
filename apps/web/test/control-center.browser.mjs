import assert from "node:assert/strict";
import {previewFixture} from "./handoff-preview.browser.mjs";

export async function checkControlCenter(page, projects, rows) {
  const home = "https://fixture.invalid/app/#home";
  const center = page.locator(".cc-work");
  const path = (i) => "/app/board/" + projects[i].ID + "/" + rows[i][0].ID;
  const currentID = crypto.randomUUID(),
    pc = crypto.randomUUID();
  let reads = 0;
  let fail = true;
  const detail = async (route) => {
    reads++;
    if (fail) {
      fail = false;
      return route.fulfill({ status: 503 });
    }
    const session = {
      ID: currentID,
      Device: pc,
      Provider: "codex",
      Native: crypto.randomUUID(),
      Directory: "fixture",
      Live: true,
      Last: "2026-03-11T13:40:00Z",
    };
    return route.fulfill({
      json: [
        {
          ...rows[0][0],
          Reason: "需要核对日历来源",
          Attention: "decision",
          Progress: "已完成同步测试，等待确认。",
          Sessions: [
            session,
            { ...session, ID: crypto.randomUUID(), Ended: true },
          ],
        },
      ],
    });
  };
  await page.route("**" + path(0), detail);
  await page.goto(home);
  await center.locator(".cc-switch").click();
  assert.equal(await center.locator(".cc-entry").count(), 2);
  assert.equal(reads, 0);
  assert.equal(
    await center.locator("a").first().getAttribute("href"),
    "#board?project=" + projects[0].ID + "&ticket=" + rows[0][0].ID,
  );
  await center.getByText(rows[0][0].Title).click();
  await center.getByText("重试", { exact: true }).click();
  await center.getByText("等待决定").waitFor();
  await center.getByText("已完成同步测试，等待确认。").waitFor();
  assert.equal(await center.getByText("在终端打开").count(), 1);
  assert.equal(await center.getByText("复制交接说明").count(), 2);
  await page.route("**/launch",r=>r.fulfill({status:503}));
  await center.getByText("在终端打开").click();
  await center.getByText(/无法启动，请刷新或复制交接说明/).waitFor();
  assert.equal(await center.getByText(/已请求在这台电脑上打开终端/).count(),0);
  await page.evaluate(()=>Object.defineProperty(navigator,"clipboard",{configurable:true,value:{writeText:async text=>{window.manual=text}}}));
  await center.getByText("手动交接",{exact:true}).first().click();
  await center.getByText("复制交接说明",{exact:true}).first().click();
  await page.waitForFunction(()=>!!window.manual);
  assert.ok((await page.evaluate(()=>window.manual)).includes(rows[0][0].Key));
  const preview=await previewFixture(page,center,projects,rows,currentID);
  await preview.sessions();
  await center.locator("select").selectOption(projects[2].ID);
  assert.equal(await center.locator(".cc-entry").count(), 1);
  assert.equal(await center.getByText("在终端打开").count(), 0);
  await page.route("**" + path(2), (r) => r.fulfill({ json: [rows[2][0]] }));
  await center.getByText(rows[2][0].Title).click();
  await center.getByText("暂无关联会话。").waitFor();
  await center.getByText("暂无进度汇报。").waitFor();
  await preview.noSession();

  // A slow detail must never follow the user to another project.
  await center.locator("select").selectOption("");
  const { promise, resolve } = Promise.withResolvers();
  await page.route("**" + path(0), (r) => resolve(r), { times: 1 });
  await center.getByText(rows[0][0].Title).click();
  const late = await promise;
  await center.getByText(rows[2][0].Title).click();
  await center.getByText("暂无关联会话。").waitFor();
  await late.fulfill({ json: [{ ...rows[0][0], Progress: "迟到的结果" }] });
  assert.equal(await center.getByText("迟到的结果").count(), 0);

  await checkActivity(page, center, projects, rows, currentID, pc);
  await page.setViewportSize({ width: 390, height: 820 });
  await page.evaluate(() => localStorage.setItem("witchup-language", "en"));
  await page.reload();
  await center.locator('.cc-switch[aria-expanded="true"]').waitFor();
  await center.getByRole("button",{name:"Tickets",exact:true}).click();
  await center.getByText(rows[0][0].Title).click();
  await center.getByText("Open in Terminal").waitFor();
  await preview.english();
  assert.ok(await center.evaluate((el) => el.scrollWidth <= el.clientWidth));
  await page.context().setOffline(true);
  await center.waitFor({ state: "detached" });
  await page.goto("about:blank");
  await page.context().setOffline(false);
  await page.route("**/app/board/home/**", (r) => r.fulfill({ json: [] }));
  await page.goto(home);
  await center.locator(".cc-switch").click();
  await center.getByText("No in-progress or blocked tickets.").waitFor();
  await page.unroute("**/app/board/home/**");
  await page.evaluate(() => localStorage.removeItem("witchup-language"));
  await page.setViewportSize({ width: 1280, height: 720 });
  await page.unroute("**" + path(0), detail);
  await page.unroute("**" + path(2));
  await page.goto("about:blank");
}

async function checkActivity(page, center, projects, rows, currentID, pc) {
  const panel = center.locator(".cc-activity");
  const streams = panel.locator(".cc-stream");
  const spare = crypto.randomUUID();
  const at = new Date().toISOString();
  const binding = (n, session_id) => ({
    project_id: projects[n].ID,
    session_id,
    tickets: [
      {
        ticket_id: rows[n][0].ID,
        current: true,
        ticket_state: rows[n][0].State,
        last_report: { at },
        last_verified_at: at,
      },
    ],
  });
  const first = {
    device_id: pc,
    agent: "codex",
    activity: "running",
    connection: "connected",
    availability: "available",
    last_activity: at,
    last_contact: at,
    bindings: [binding(0, currentID), binding(2, crypto.randomUUID())],
  };
  const observations = [
    first,
    {
      ...first,
      activity: "waiting",
      waiting_for: "approval",
      bindings: [binding(2, crypto.randomUUID())],
    },
    {
      ...first,
      agent: "dsh",
      device_id: spare,
      activity: "unknown",
      availability: "offline",
      connection: "disconnected",
      bindings: [{ ...binding(0, crypto.randomUUID()), tickets: [] }],
    },
  ];
  let deny = false;
  const route = "**/app/board/activity?*";
  await page.route(route, (r) => {
    if (deny) return r.fulfill({ status: 403 });
    const q = new URL(r.request().url()).searchParams;
    const project = q.get("project_id");
    const filtered = observations
      .map((i) => ({
        ...i,
        bindings: i.bindings.filter(
          (b) => !project || b.project_id === project,
        ),
      }))
      .filter(
        (i) =>
          i.bindings.length &&
          ["device_id", "agent", "state"].every(
            (k) => !q.has(k) || q.get(k) === i[k === "state" ? "activity" : k],
          ),
      );
    const counts = {};
    for (const i of filtered)
      counts[i.activity] = (counts[i.activity] || 0) + 1;
    const offset = Number(q.get("offset"));
    return r.fulfill({
      json: {
        as_of: new Date().toISOString(),
        devices: { [pc]: "Studio", [spare]: "Laptop" },
        agents: ["codex", "dsh"],
        counts,
        registered: observations.length,
        total: filtered.length,
        items: filtered.slice(offset, offset + Number(q.get("limit"))),
      },
    });
  });
  const healthPath = "**/app/board/home-health";
  const health = panel.locator(".cc-health");
  let source = "up";
  let stalePi = false;
  await page.route(healthPath, (r) => {
    const now = new Date().toISOString();
    return r.fulfill({
      json:
        source === "up"
          ? {
              service: source,
              as_of: now,
              devices: ["rp4", "pc", "rp5"].map((id, i) => ({
                id,
                state: "up",
                collection: "fresh",
                sample_at:
                  stalePi && !i
                    ? new Date(Date.parse(now) - 76000).toISOString()
                    : now,
                cpu_percent: 12 + i,
              })),
            }
          : { service: source },
    });
  });
  const savedSessions=observations.splice(0);
  source="disabled";
  await center.getByRole("button", { name: "Agent 会话" }).click();
  await health.getByText("未接入",{exact:true}).waitFor();
  await panel.getByText(/尚未收到会话观察/).waitFor();
  assert.equal(await health.getByText(/关机|故障/).count(),0);
  await center.getByRole("button", { name:"圆屏模拟器" }).click();
  const neutral=center.locator(".badge-dial");
  await neutral.getByText("HA · 未接入").waitFor();
  assert.equal(await neutral.getAttribute("data-tone"),"normal");
  await neutral.getByText("总览").waitFor();
  observations.push(...savedSessions);
  source="up";
  await center.getByRole("button", { name: "Agent 会话" }).click();
  await health.getByText("CPU 13%").waitFor();
  const refreshHealth = health.getByRole("button", { name: "刷新健康状态" });
  source = "unreachable";
  await refreshHealth.click();
  await health.getByText("来源不可达").waitFor();
  assert.equal(await health.getByText(/最后采样/).count(), 3);
  assert.equal(await health.getByText(/CPU|在线|关机/).count(), 0);
  source = "denied";
  await refreshHealth.click();
  await health.getByText("无权访问").waitFor();
  assert.equal(await health.getByText(/最后采样/).count(), 0);
  source = "up";
  await refreshHealth.click();
  await health.getByText("CPU 12%").waitFor();
  await health.getByText("CPU 14%").waitFor();
  await panel.getByText("会话 · 3").waitFor();
  await panel.getByText("等待审批").waitFor();
  await panel.getByText("已断开", { exact: true }).waitFor();
  assert.equal(await streams.count(), 3);
  const one = streams.first();
  await one.locator("summary").click();
  assert.equal(await one.locator(".cc-linked").count(), 2);
  await one.getByText("进度与交接").first().click();
  await one.getByText("已完成同步测试，等待确认。").waitFor();
  assert.equal(await one.getByText("复制交接说明").count(), 1);
  await page.setViewportSize({ width: 390, height: 820 });
  assert.ok(await center.evaluate((el) => el.scrollWidth <= el.clientWidth));
  // A matching session ID from a different device cannot offer a launch.
  const link = one.getByText("进度与交接").first();
  await link.click();
  await page.route(
    "**/app/board/" + projects[0].ID + "/" + rows[0][0].ID,
    (r) =>
      r.fulfill({
        json: [
          {
            ...rows[0][0],
            Sessions: [
              { ID: currentID, Device: spare, Provider: "codex", Live: true },
            ],
          },
        ],
      }),
    { times: 1 },
  );
  await link.click();
  await one.getByText("工单或会话已变化。").waitFor();
  assert.equal(await one.getByText("复制交接说明").count(), 0);
  const select = (name, value) =>
    panel.getByRole("combobox", { name, exact: true }).selectOption(value);
  await select("项目", projects[2].ID);
  await panel.getByText("会话 · 2").waitFor();
  assert.equal(await streams.getByText(projects[0].Name).count(), 0);
  await select("设备", pc);
  await panel.locator(".cc-totals").waitFor();
  await select("Agent", "codex");
  await panel.locator(".cc-totals").waitFor();
  await select("状态", "waiting");
  await panel.getByText("会话 · 1").waitFor();
  await panel.getByText("等待审批").waitFor();
  for (let n = 3; n < 51; n++)
    observations.push({
      ...first,
      bindings: [binding(0, crypto.randomUUID())],
    });
  await panel.getByText("重置").click();
  await panel.getByText("会话 · 51").waitFor();
  assert.equal(await streams.count(), 5);
  await select("显示", "10");
  await streams.nth(9).waitFor();
  assert.equal(await streams.count(), 10);
  await select("显示", "50");
  await panel.getByText("下一页").click();
  await panel.getByText("2 / 2").waitFor();
  assert.equal(await streams.count(), 1);
  deny = true;
  await panel.getByRole("button", { name: "刷新会话" }).click();
  await panel.getByText(/会话状态未知/).waitFor();
  assert.equal(await streams.count(), 0);
  assert.equal(await panel.locator(".cc-totals").count(), 0);

  // Same observations and grants as the session view. Only the aggregate
  // and public tool names may reach the dial.
  deny = false;
  observations.splice(2, Infinity, {
    ...first,
    activity: "error",
    bindings: [binding(0, crypto.randomUUID())],
  });
  first.agent = "Long-provider-name-".repeat(3);
  first.private = "not-for-display";
  source = "unreachable";
  await center.getByRole("button", { name: "圆屏模拟器" }).click();
  const badge = center.locator(".badge-preview");
  const dial = badge.locator(".badge-dial");
  const refresh = badge.getByRole("button", { name: "刷新圆屏" });
  const screen = (name) =>
    badge.getByRole("button", { name, exact: true }).click();
  await dial.getByText("1 等待 · 1 异常").waitFor();
  await dial.getByText("请检查系统健康").waitFor();
  const { width, height } = await dial.boundingBox();
  assert.deepEqual([width, height], [240, 240]);
  await screen("AI 工作");
  await dial.getByText(first.agent).waitFor();
  assert.ok(
    await dial.evaluate(
      (el) =>
        el.scrollWidth === el.clientWidth &&
        el.scrollHeight === el.clientHeight,
    ),
  );
  for (const secret of [
    first.private,
    pc,
    currentID,
    projects[0].Name,
    rows[0][0].Title,
  ])
    assert.ok(!(await badge.textContent()).includes(secret));
  await screen("系统健康");
  await dial.getByText("HA · 来源不可达").waitFor();
  await screen("总览");
  assert.ok(await center.evaluate((el) => el.scrollWidth <= el.clientWidth));
  observations.splice(1);
  await refresh.click();
  await dial.getByText("HA · 来源不可达").waitFor();
  source = "up";
  await refresh.click();
  await dial.getByText("总览").waitFor();
  await screen("系统健康");
  await dial.getByText("电脑 · CPU 13%").waitFor();
  stalePi = true;
  await refresh.click();
  await dial.getByText("树莓派 4 · 已过期").waitFor();
  assert.equal(await dial.getByText("电脑 · CPU 13%").count(), 1);
  assert.equal(await dial.getByText("树莓派 5 · CPU 14%").count(), 1);
  stalePi = false;
  await page.context().setOffline(true);
  await page.locator(".badge-dial").getByText("等待重新连接").waitFor();
  assert.equal(await page.locator(".badge-dial").getByText(/CPU/).count(), 0);
  observations.length = 0;
  await page.context().setOffline(false);
  await dial.getByText("总览").waitFor();
  await screen("AI 工作");
  await dial.getByText("暂无运行任务").waitFor();
  deny = true;
  await refresh.click();
  await dial.getByText("会话来源不可达").waitFor();
  assert.equal(await dial.locator("strong").count(), 0);
  await page.unroute(route);
  await page.unroute(healthPath);
}
