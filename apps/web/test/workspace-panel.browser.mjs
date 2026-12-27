import assert from "node:assert/strict";

export async function checkPanel(page, projects, rows, mobile) {
  const id = projects[0].ID;
  const ticket = rows[0][0];
  const at = "2026-03-29T04:00:00Z";
  const sessions = [false, true].map((ended, i) => ({
    session:"session-"+i, bound:!ended, ended:ended ? at : null, provider:"Agent", profile:"local",
    started:at, tickets:[ticket.ID], ticket_keys:{[ticket.ID]:ticket.Key},
    path:"/example/"+"directory".repeat(12)+"/"+i, branch:"branch-"+i,
  }));
  const files = [{id:"example", type:"image/png", size:1536, sha:"a3fe".repeat(16)}];
  const tools = [[{name:"Editor", version:"v42"}, {name:"Lint"}], null];
  const repos = [{name:"example/app", branch:"release/main", revision:5, method:"squash", success:at}];
  const empty = {sessions:[], repos:[], tools:[], reports:[], files:[], feeds:[]};
  const feeds = [];
  let writes = 0;
  await page.route("**/app/board/workspace", r => r.fulfill({json:projects.map((p,i) => ({
    id:p.ID, name:p.Name, project_key:"APP"+i, description:"Test", row_version:1,
    repository:{Branch:"main", Strategy:"merge", URL:"", Version:0},
  }))}));
  await page.route("**/app/board/workspace/activity/*", r => r.fulfill({
    json:r.request().url().endsWith(id) ? {...empty, sessions, repos, tools, files, feeds} : empty,
  }));
  await page.route("**/app/board/workspace/overview/*", r => r.fulfill({json:{Principles:[],Spaces:[],Repository:{}}}));
  await page.route("**/app/board/workspace/records/*", r => r.fulfill({json:{items:[],tasks:[]}}));
  await page.route("**/owner/feeds", r => {
    const data = r.request().postDataJSON();
    writes++;
    if (data.Revoke) {
      assert.equal(data.Revoke, feeds[0].id);
      feeds.shift();
    } else {
      assert.equal(data.Project, id);
      feeds.push({at, id:crypto.randomUUID()});
    }
    return r.fulfill({json:{token:crypto.randomUUID()}});
  });
  const button = (root,name) => root.getByRole("button",{name,exact:true});
  await page.addInitScript(() => {
    if (location.hostname !== "fixture.invalid") return;
    Object.defineProperty(navigator,"clipboard",{value:{writeText:async()=>{}}});
    localStorage.setItem("witchup-language", location.search.includes("en") ? "en" : "zh");
  });
  for (const width of mobile ? [320,390] : [768,1060,1440]) {
    for (const edition of ["","classic/"]) {
      for (const en of [false,true]) {
        feeds.length = 0;
        const t = (a,b) => en ? a : b;
        await page.setViewportSize({width,height:820});
        await page.goto("about:blank");
        await page.goto("https://fixture.invalid/app/"+edition+"?"+t("en","zh")+"#board?project="+id);
        await page.locator(".card").first().waitFor({state:"attached"});
        await button(page,t("Menu","菜单")).click();
        await button(page.locator("#project-menu"),t("About this project","关于此项目")).click();
        const panel = page.locator("dialog.workspace-panel[open]");
        await panel.locator("[data-area=about][open]").waitFor();
        if (!edition) await button(panel.locator(".workspace-jumps"),t("All","全部")).click();
        async function section(name) {
          const label = panel.locator("summary").filter({hasText:name}).first();
          const details = label.locator("..");
          if (await details.getAttribute("open") === null) await label.click();
          return details;
        }
        const agents = await section(t("Agents & checkouts","Agent 与工作区"));
        const search = agents.locator("input[type=search]");
        await agents.locator("select").selectOption("bound");
        await search.fill("BRANCH-0");
        assert.equal(await agents.locator("article").count(),1);
        assert.equal(await agents.getByRole("link").getAttribute("href"),"/app/#board?project="+id+"&ticket="+ticket.ID);
        await search.fill("session-1");
        await agents.getByText(t("No matching sessions.","没有匹配的会话。")).waitFor();
        await agents.locator("select").selectOption("unbound");
        assert.equal(await agents.locator("time").count(),2);
        await search.fill(ticket.Key);
        await agents.getByText("branch-1").waitFor();
        const repo = await section(t("Repositories & tools","仓库与工具"));
        for (const text of ["v5","release/main","squash","Lint"]) await repo.getByText(text,{exact:true}).waitFor();
        await repo.getByText("Editor",{exact:true}).click();
        await repo.locator("pre").filter({hasText:"v42"}).waitFor();
        const archive = await section(t("Imported files","历史附件"));
        const filter = archive.locator("input");
        await filter.fill("PNG");
        await archive.getByText("1.5 KiB").waitFor();
        await filter.fill("missing");
        await archive.getByText(t("No matching files.","没有匹配的附件。")).waitFor();
        await filter.fill("A3FE");
        await archive.getByText(files[0].sha,{exact:true}).waitFor();
        assert.equal(await archive.getByRole("link").getAttribute("href"),"/app/board/workspace/file/"+id+"/example");
        assert.ok(await archive.getByRole("link").evaluate(a => a.hasAttribute("download")));
        const feed = await section(t("Calendar subscriptions","日历订阅"));
        const issue = button(feed,t("Issue project calendar password","生成项目日历订阅密码"));
        await feed.getByText(/calendar.ics/).waitFor();
        const before = writes;
        page.once("dialog", d=>d.accept());
        await issue.click();
        await button(feed,t("Copy and hide","复制并隐藏")).click();
        await feed.getByText(t("Copied and hidden","已复制并隐藏")).waitFor();
        assert.equal(await feed.locator("input").count(),0);
        const revoke = button(feed,t("Revoke","撤销"));
        page.once("dialog", d=>d.dismiss());
        await revoke.click();
        assert.equal(writes,before+1);
        page.once("dialog", d=>d.accept());
        await revoke.click();
        await revoke.waitFor({state:"detached"});
        page.once("dialog", d=>d.accept());
        await issue.click();
        await button(feed,t("Show for manual copy","显示以手动复制")).click();
        await feed.locator("input[type=text]").waitFor();
        assert.ok(await panel.evaluate(el => el.scrollWidth <= el.clientWidth + 1 &&
          [...el.querySelectorAll(".workspace-list")].every(x=>x.scrollWidth<=x.clientWidth+1)));
        await panel.getByLabel(t("Manage project","管理项目"),{exact:true}).selectOption(projects[1].ID);
        await feed.locator("input").waitFor({state:"detached"});
        for (const label of [t("No sessions in this project.","此项目还没有会话。"),t("No repository binding","尚无仓库绑定"),
          t("No tool requirements recorded.","尚未记录工具要求。"),t("No imported files in this project.","此项目还没有历史附件。"),
          t("No active subscriptions in this project.","此项目暂无有效订阅。")]) {
          await panel.getByText(label,{exact:true}).waitFor({state:"attached"});
        }
        assert.equal(writes,before+3);
        console.log(width,edition || "modern",t("en","zh"),"panel OK");
      }
    }
  }
}
