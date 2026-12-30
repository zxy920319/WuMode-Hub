import assert from "node:assert/strict";

export async function checkCollections(page, projects, mobile) {
  const base = "https://fixture.invalid/app/";
  const catalog = [
    ["Deck", "WI", "在桌面管理 AI 实例、工作目录与本地工具。", 8, 1, 3],
    ["Home", "SMARTHOME", "负责管理家庭设备和物理环境。", 0, 0, 0],
    ["Hub", "AICOLLABORATION", "管理所有计划、项目、任务和 AI 协作。", 12, 1, 5],
    ["Memory", "MEMORY", "记录家庭知识、经验和历史决定。", 0, 0, 0],
    ["Messenger", "MESSENGER", "负责在各个服务之间传递消息和事件。", 0, 1, 0],
    ["Archive", "PAST", "", 0, 0, 0],
  ].map(([name, project_key, description, running, agents, attention], i) => ({
    id: projects[i]?.ID || String(i), name:"WuMode "+name, project_key, description, running, agents, attention,
    updated:"2026-12-26T04:30:00Z", category:i===1?"家庭":"工具", archived:i===5, background:["mist","forest","","dusk",""][i]
  }));
  const prompts = [
    ["Prune", "Act as a senior product engineer. Review the current spec and acceptance criteria, then reduce them to the smallest version we can build and ship.\n\nKeep the core workflow intact.\n\n1. Identify the user's goal and the minimum result that satisfies it.\n2. Keep the essential states and the most important failure case.\n3. List the decisions that can wait until the next iteration.\n\nOutput\n\nCore goal (one sentence)\nAcceptance criteria (up to five testable items)\nWhat changed and why"],
    ["交互走查", "检查当前页面最常用的操作，标出容易误解或中断的步骤。"],
    ["拆分实现任务", "按用户能独立验证的结果划分任务，保留依赖关系和验收条件。"],
    ["Review", "Review the recent changes and explain any risk to the current workflow."],
    ["发布前核对", "对照已确认的发布范围，逐项检查版本、环境和回滚条件。"]
  ].map(([title, body],i)=>({id:String(i),title,body,version:1}));
  await page.addInitScript(()=>{
    Object.defineProperty(navigator,"clipboard",{value:{writeText:async text=>{window.copied=text}}});
  });
  await page.route("**/app/board/workspace/catalog", r=>r.fulfill({json:catalog}));
  await page.route("**/app/board/waza", r=>{
    const {query,kind} = r.request().postDataJSON();
    if(kind==="effect_list")return r.fulfill({json:[]});
    return r.fulfill({json:prompts.filter(p=>(p.title+p.body).includes(query))});
  });
  await page.clock.setFixedTime(new Date("2026-12-26T03:00:00Z"));
  const events = [
    {Title:"垃圾收集 · 普通垃圾、有机垃圾",Start:"2026-12-27",AllDay:true, Delivery:"pending",DeliveryDetail:{channel:"messenger"}},
    {Title:"项目进展回顾",Start:"2026-12-28T10:30:00",Zone:"Asia/Shanghai", Project:true},
    {Title:"整理本周复盘",Start:"2026-12-28T15:00:00",Zone:"Asia/Shanghai",Kind:"personal_task"},
    {Title:"垃圾收集 · 垃圾类别待确认（新年改期）",Start:"2027-01-03",AllDay:true},
    ...Array.from({length:42},(_,i)=>({Title:"项目规划 "+i,Kind:"ticket",Start:"",Project:true})),
  ].map((e,i)=>({ID:String(i),Version:1,Status:"pending",Kind:"event", ...e}));
  await page.route("**/app/data/*",r=>r.fulfill({json:events}));
  const click = locator => mobile ? locator.tap() : locator.click();
  const button = name => page.getByRole("button",{name,exact:true});
  for(const width of mobile?[390,320,768]:[1440,1060]) {
    const capture = async name=>{
      const size=await page.evaluate(()=>[document.documentElement.scrollWidth,innerWidth]);
      assert.equal(size[0],size[1],name+width);
      if(process.env.WUMODE_COLLECTION_SHOTS) await page.screenshot({
        path:process.env.WUMODE_COLLECTION_SHOTS+"/"+name+"-"+width+".png"
      });
    };
    await page.setViewportSize({width,height:width<500?844:960});
    await page.goto(base+"#projects");
    const deck=page.locator(".project-grid article").first();
    await deck.waitFor();
    await capture("projects");
    await click(deck.locator(".catalog-actions summary"));
    await deck.getByText("复制").waitFor();
    await click(deck.getByText("置顶",{exact:true}));
    await deck.getByLabel("已置顶").waitFor();
    await click(deck.locator(".catalog-actions summary"));
    await click(deck.getByText("取消置顶",{exact:true}));
    await click(deck.locator(".catalog-actions summary"));
    await page.keyboard.press("Escape");
    assert.equal(await deck.getByText("复制").isVisible(),false);
    await click(button("收藏 WuMode Deck"));
    await page.getByText("收藏 · 1").waitFor();
    await click(button("收藏 WuMode Deck"));
    await click(button("列表"));
    await capture("project-list");
    await click(button("卡片"));
    await page.getByLabel("搜索项目",{exact:true}).fill("历史决定");
    assert.equal(await page.locator(".project-grid article").count(),1);
    await click(button("显示已归档项目"));
    assert.equal(await page.getByLabel("搜索项目",{exact:true}).inputValue(),"历史决定");
    await page.getByLabel("搜索项目",{exact:true}).fill("");
    await button("管理与恢复").waitFor();
    await page.goto(base+"#waza");
    const list=page.locator(".waza-index");
    await list.waitFor();
    await capture("waza");
    await click(list.getByText("交互走查",{exact:true}));
    await page.locator(".waza-body").getByText(/最常用/).waitFor();
    await click(page.locator(".waza-browser article").getByRole("button",{name:"复制",exact:true}));
    assert.equal(await page.evaluate(()=>window.copied),prompts[1].body);
    if(width<=760) {
      await click(button("返回列表"));
      await click(list.getByText("Prune",{exact:true}));
      await capture("waza-read");
    }
    await page.locator(".waza-library input[type=search]").fill("最常用");
    await page.locator(".waza-browser[data-single=true]").waitFor();
    await page.locator(".waza-body").getByText(/最常用/).waitFor();
    await capture("waza-single");
    await page.goto(base+"#calendar");
    await page.locator(".entry-reminder").waitFor();
    assert.equal(await page.locator(".next-bottom:visible").count(),width<=1000?1:0);
    assert.equal(await page.locator(".next-rail:visible").count(),width<=1000?0:1);
    assert.match(await page.locator(".period h2").innerText(),/2027/);
    await capture("calendar");
    await click(page.locator(".entry-reminder summary"));
    await page.getByText(/手机是否显示未知/).waitFor();
    await click(page.locator(".undated summary"));
    await page.getByLabel("搜索未排期任务").fill("规划 41");
    assert.equal(await page.locator(".undated article").count(),1);
    await click(page.locator(".undated summary"));
    await page.evaluate(()=>window.scrollTo(0,0));
    await click(button("月"));
    await page.locator(".month").waitFor();
    await capture("month");
    await click(button("周"));
    await page.locator(".week").waitFor();
    await capture("week");
    await page.goto("about:blank");
    console.log("Collections passed",width);
  }
}
