import assert from "node:assert/strict";
import {readFile} from "node:fs/promises";
import {request} from "playwright-core";
import {randomUUID} from "node:crypto";
export async function testApp(browser, origin, password,access,ticket) {
  const context = await browser.newContext({
    locale: "en-GB",
    ignoreHTTPSErrors: true,
    viewport: { width: 390, height: 844 },
    hasTouch: true,
  });
  const page = await context.newPage();
  const app = origin + "/app/";
  page.setDefaultTimeout(9000);
  page.on("pageerror", (e) => console.error(e.message));
  await page.goto(origin + "/owner/#access");
  assert.equal(
    await page.evaluate(async () => (await fetch("/app/board")).status),
    401,
  );
  assert.equal(await page.evaluate(async () =>
    (await fetch("/app/data/agenda/2026-03-12")).status), 401);
  await page.evaluate(async () => {
    const cache = await caches.open("witchup-shell-v1");
    await cache.put("/app/classic/",new Response("obsolete"));
  });
  await page.getByLabel("Owner password").fill(password);
  await page.getByRole("button", { name: "Sign in" }).click();
  await page.getByText("Open board").click();
  async function history() {
    await page.locator(".board-refine summary").click();
    await page.getByLabel("Archived & cancelled").check();
    await page.getByLabel("Include descendants").check();
    await page.locator(".board-refine summary").click();
    await page.locator(".stages button").nth(2).click();
  }
  await page.getByText("Parent item", { exact: true }).waitFor();
  async function checkDrawer(target){
    const before=target.url();
    const bell=target.locator(".notice-bell");
    await bell.click();
    await target.locator(".notice-drawer[open]").waitFor();
    await target.keyboard.press("Escape");
    await target.locator(".notice-drawer").waitFor({state:"hidden"});
    assert.equal(target.url(),before);
    assert.ok(await bell.evaluate(el=>document.activeElement===el));
  }
  const pocket = await context.newPage();
  pocket.setDefaultTimeout(9000);
  const bookmarkProject=new URLSearchParams(new URL(page.url()).hash.split("?")[1]).get("project");
  const deepLink="#board?project="+bookmarkProject+"&ticket="+ticket;
  await pocket.goto(app+"classic/"+deepLink);
  await pocket.locator(".task-reader[open]").waitFor();
  assert.equal(pocket.url(),app+deepLink);
  const bookmark="#home";
  await pocket.goto(app+"classic/"+bookmark);
  assert.equal(pocket.url(),app+bookmark);
  await pocket.getByRole("button",{name:"My memories"}).click();
  const memories = pocket.getByRole("dialog",{name:"My memories"});
  const memoryAction = name => memories.getByRole("button",{name,exact:true}).click();
  await memoryAction("New memory");
  await memories.getByLabel("Title",{exact:true}).fill("Reading order");
  await memories.getByLabel("Content",{exact:true}).fill("Summary first");
  await memoryAction("Save note");
  const savedMemory = memories.locator("article").filter({hasText:"Reading order"});
  await savedMemory.getByText("Edit",{exact:true}).click();
  await memories.getByLabel("Content",{exact:true}).fill("Examples first");
  await memoryAction("Save note");
  await savedMemory.getByText("Examples first").waitFor();
  await savedMemory.getByText("History",{exact:true}).click();
  await memoryAction("Review restore");
  await memoryAction("Save note");
  await savedMemory.getByText("Summary first").waitFor();
  const exported = pocket.waitForEvent("download");
  await savedMemory.getByText("Export JSON",{exact:true}).click();
  assert.match((await exported).suggestedFilename(), /-v3\.json$/);
  await memoryAction("Settings");
  await memories.getByText(/do not change device access/).waitFor();
  await memories.getByLabel("Automatic capture").selectOption("candidate");
  const actions = [];
  const track = req => {
    if (req.url().endsWith("/owner/personal-memory")) actions.push(req.postDataJSON().Action);
  };
  pocket.on("request",track);
  await memoryAction("Save settings");
  await memories.getByRole("status").filter({hasText:"Saved"}).waitFor();
  const file={name:"sample.md",mimeType:"text/markdown",buffer:Buffer.from("Text only")};
  await memories.locator('input[type="file"]').setInputFiles(file);
  await memories.getByText("Text only").waitFor();
  pocket.off("request",track);
  assert.deepEqual(actions, ["settings","preview"]);
  await memoryAction("Cancel");
  assert.equal(await memories.getByText("Text only").count(),0);
  await memories.locator('input[type="file"]').setInputFiles(file);
  await memories.getByText("Text only").waitFor();
  await memories.getByLabel("Add",{exact:true}).check();
  await memories.getByText("Apply selected · 1").click();
  await memories.getByText(/Import preview/).waitFor({state:"hidden"});
  await memories.getByText("Text only").waitFor();
  await memoryAction("Review duplicates");
  await memories.getByText("Disable exact duplicates · 0").waitFor();
  await memoryAction("Cancel");
  await memoryAction("Activity");
  await memories.getByText("Check receipt").first().click();
  await memoryAction("Activity");
  assert.ok(await memories.evaluate(el => el.scrollWidth <= el.clientWidth));
  await pocket.keyboard.press("Escape");
  await memories.waitFor({state:"hidden"});
  for(const width of [390,1280]){
    await pocket.setViewportSize({width,height:844});
    await pocket.goto(app+"#ideas");
    const title="Tomorrow "+width;
    await pocket.getByLabel("New idea").fill(title);
    await pocket.locator(".pocket .primary").click();
    await pocket.getByRole("button",{name:title,exact:true}).click();
    const detail=pocket.locator(".idea-detail");
    await detail.locator("summary").filter({hasText:"Advanced"}).click();
    await detail.getByLabel("Section",{exact:true}).selectOption("resume");
    await detail.getByLabel("Note",{exact:true}).fill("**Continue here**");
    await detail.getByText("Save note",{exact:true}).click();
    await detail.locator("strong").filter({hasText:"Continue here"}).waitFor();
    await detail.getByText("Timeline",{exact:true}).click();
    await detail.getByText("Compare",{exact:true}).last().click();
    await detail.locator("pre").first().waitFor();
    const download=pocket.waitForEvent("download");
    await detail.getByRole("button",{name:"Download Markdown",exact:true}).click();
    assert.match((await download).suggestedFilename(),/v2\.md$/);
    await pocket.keyboard.press("Escape");
  }
  await pocket.close();
  await responsiveBoard(page, app);
  await checkDrawer(page);
  await page.locator(".next-bottom").getByRole("link",{name:"Projects",exact:true}).click();
  const catalog=page.locator(".library");
  const sourceCard=catalog.locator("article").filter({has:page.getByRole("link",{name:"Home",exact:true})});
  await checkDrawer(page);
  await sourceCard.getByRole("button",{name:"Favorite Home"}).click();
  await catalog.getByRole("button",{name:"List",exact:true}).click();
  await page.reload();
  await catalog.getByText("Favorites · 1").waitFor();
  await catalog.getByRole("button",{name:"Cards",exact:true}).click();
  await catalog.getByLabel("Search projects").fill("Home");
  await sourceCard.locator(".catalog-actions summary").click();
  await sourceCard.getByRole("button",{name:"Copy",exact:true}).click();
  const copy=page.locator(".workspace-panel");
  const copyName=copy.getByLabel("Project name");
  await copyName.waitFor();
  assert.equal(await copyName.inputValue(),"Home copy");
  assert.equal(await copy.getByLabel("Primary repository URL").inputValue(),"");
  assert.equal(await copy.getByLabel("Choose an agent and permissions after creation").count(),0);
  await copyName.fill("ZZ Library copy");
  await copy.getByLabel("Project key").fill((await page.evaluate(async ()=>(await (await fetch("/app/board/workspace")).json()).find(p=>p.name==="Home").project_key)));
  await copy.getByText("This project key is already in use.").waitFor();
  assert.ok(await copy.getByText("Save project").isDisabled());
  await copy.getByLabel("Project key").fill("ZLIB");
  await copy.getByText("Save project").click();
  await copy.waitFor({state:"hidden"});
  await catalog.getByLabel("Search projects").fill("ZZ Library");
  await catalog.getByRole("link",{name:"ZZ Library copy"}).waitFor();
  assert.deepEqual(await page.evaluate(async()=>{
    const root="/app/board";
    const projects=await (await fetch(root+"/workspace")).json();
    const item=projects.find(x=>x.project_key==="ZLIB");
    return Promise.all(["/","/workspace/"].map(async path=>(await (await fetch(root+path+item.id)).json()).length));
  }),[0,0]);
  await catalog.getByLabel("Search projects").fill("");
  await catalog.getByLabel("Template project").selectOption({label:"Home"});
  await catalog.getByText("Create from template",{exact:true}).click();
  await copyName.waitFor();
  assert.equal(await copyName.inputValue(),"Home copy");
  assert.equal(await copy.getByLabel("Primary repository URL").inputValue(),"");
  await copyName.fill("ZZ Template project");
  await copy.getByLabel("Project key").fill("ZTMP");
  await copy.getByText("Save project").click();
  await copy.waitFor({state:"hidden"});
  await catalog.getByRole("link",{name:"ZZ Template project"}).waitFor();
  const templateCard=catalog.locator("article").filter({hasText:"ZZ Template project"});
  await templateCard.locator(".catalog-actions summary").click();
  await templateCard.getByText("Edit / archive").click();
  page.once("dialog",d=>d.accept());
  await copy.getByText("Archive project").click();
  await copy.getByText("Restore project").waitFor();
  await copy.getByRole("button",{name:"Close",exact:true}).click();
  await catalog.getByRole("button",{name:"Show archived projects",pressed:false}).click();
  await templateCard.getByText("Manage / restore").click();
  await copy.getByText(/available to authorized agents/).waitFor();
  await copy.getByText("Restore project").click();
  await copy.getByText("Archive project").waitFor();
  await copy.getByRole("button",{name:"Close",exact:true}).click();
  await catalog.getByRole("button",{name:"Show archived projects",pressed:true}).click();
  await templateCard.locator(".catalog-actions summary").click();
  await templateCard.getByText("Edit / archive").waitFor();
  await templateCard.locator(".catalog-actions summary").press("Escape");
  await page.setViewportSize({width:320,height:780});
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  await page.setViewportSize({width:390,height:844});
  await sourceCard.getByRole("link",{name:"Home",exact:true}).click();
  await page.locator(".work:visible .columns").waitFor();
  assert.equal(await page.locator(".next-overview").count(),0);
  assert.equal(await page.locator(".next-tabs").getByText("Board",{exact:true}).getAttribute("aria-pressed"),"true");
  await page.getByText("Parent item",{exact:true}).waitFor();
  // One owner-authorized exception, with a stale revision replay.
  const deliveryProject = await page.evaluate(async () => {
    const {csrf}=await (await fetch("/owner/sessions")).json();
    const projects=await (await fetch("/app/board")).json();
    const project=projects.find(p=>p.Name==="Home").ID;
    const cards=await (await fetch("/app/board/"+project)).json();
    const id=cards.find(c=>c.Title==="Parent item").ID;
    async function set(Revision,Change){
      return (await fetch("/app/board/delivery",{method:"POST",
        headers:{"Content-Type":"application/json","X-CSRF-Token":csrf},
        body:JSON.stringify({Project:project,Request:crypto.randomUUID(),Revision,Change})})).status;
    }
    const plan={Action:"plan",Version:"v1",Tickets:[id],Targets:{Skill:{Kind:"install",Environment:"test laptop"}}};
    if(await set(0,plan)!==204||await set(0,plan)!==409)throw Error("delivery revision");
    return project;
  });
  await page.reload();
  const summary=page.locator(".delivery-summary");
  await summary.locator("summary").first().click();
  await summary.locator(".queue-row").filter({hasText:"Parent item"}).click();
  page.once("dialog", d=>{assert.match(d.message(),/test laptop/);return d.accept()});
  await page.locator("#tab-delivery").click();
  await page.getByRole("button",{name:"Permanently waive"}).click();
  await page.locator(".delivery-exception textarea").fill("browser fixture");
  await page.getByRole("button",{name:"Review decision"}).click();
  await page.locator("#reader-delivery").getByText(/Skill · 已豁免/).first().waitFor();
  await page.keyboard.press("Escape");
  assert.equal(await page.evaluate(async id=>(await (await fetch("/app/board/"+id+"/delivery")).json()).Revision,deliveryProject),2);
  await page.reload();
  await page.locator(".card-title").filter({hasText:"Parent item"}).first().waitFor();
  await page.getByRole("button", { name: "Menu", exact: true }).click();
  const propertyPanel = page.locator("dialog.properties-dialog[open]");
  for (const [label, expected] of [["Labels", "Proof label · 0"], ["Custom fields", "Proof field · text"], ["Archived items", "No matches"], ["Project activity", ""]]) {
    await page.locator(".pop").getByText(label, {exact:true}).click();
    if (label === "Labels") {
      await propertyPanel.getByPlaceholder("Name", {exact:true}).fill("Proof label");
      await propertyPanel.getByRole("button", {name:"Save",exact:true}).click();
    }
    if (label === "Custom fields") {
      await propertyPanel.getByLabel("Field name").fill("Proof field");
      await propertyPanel.getByText("Add field").click();
    }
    if (expected) await propertyPanel.getByText(expected).waitFor();
    else await page.locator("dialog[open] .activity-log li").first().waitFor();
    await page.locator("dialog.settings-dialog[open]").getByText("Close", {exact:true}).click();
    await page.getByRole("button", {name:"Menu",exact:true}).click();
  }
  await page.getByText("Projects & documents").click();
  const panel = page.locator(".workspace-panel");
  await panel.getByText("Archive project").waitFor();
  await panel.getByRole("button", { name: "New project", exact: true }).click();
  await panel.getByLabel("Describe this project in one sentence").fill("Sample project");
  assert.equal(await panel.getByLabel("Project key").inputValue(), "SP");
  assert.equal(
    await panel.getByLabel("Project name").inputValue(),
    "Sample project",
  );
  const address = panel.getByLabel("Primary repository URL"),
    branch = panel.getByLabel("Integration branch");
  await panel.locator(".project-repo-options summary").click();
  await address.fill("https://github.com/zxy920319/WuMode-Hub.git");
  await branch.fill("release/test");
  const aliases=panel.getByLabel(/Repository aliases/), strategy=panel.getByLabel("Preferred merge method");
  await aliases.fill("hub, legacy");
  await strategy.selectOption("squash");
  await panel.getByLabel("Project category").fill("Research");
  await panel.locator(".project-appearance-options summary").click();
  await panel.getByLabel("Board background").selectOption("forest");
  await panel.getByLabel(/Dimming/).fill("25");
  await panel.getByLabel("Project key").fill("demo");
  await panel.getByLabel("Project name").fill("Sample project");
  await panel.getByText("Save project").click();
  await panel.getByText("Archive project").waitFor();
  await panel.getByText("No matching records",{exact:true}).first().waitFor();
  await panel.getByRole("button",{name:"Manage sources and import PRs"}).click();
  await panel.getByText(/Import a merged PR/).waitFor();
  assert.equal(await branch.inputValue(), "release/test");
  assert.equal(await panel.getByLabel("Project category").inputValue(),"Research");
  assert.equal(await panel.getByLabel("Board background").inputValue(),"forest");
  assert.equal(await panel.getByLabel(/Dimming/).inputValue(),"25");
  assert.equal(await aliases.inputValue(),"hub, legacy");
  assert.equal(await strategy.inputValue(),"squash");
  assert.equal(
    await address.inputValue(),
    "https://github.com/zxy920319/WuMode-Hub.git",
  );
  const pixel="iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=";
  await panel.getByLabel(/Background photo/).setInputFiles({name:"test.png",mimeType:"image/png",buffer:Buffer.from(pixel,"base64")});
  await panel.getByLabel("Board background").locator("option[value=photo]").waitFor({state:"attached"});
  await branch.fill("main");
  await Promise.all([
    page.waitForResponse(
      (r) =>
        r.request().method() === "POST" &&
        r.url().endsWith("/workspace") &&
        r.ok(),
    ),
    panel.getByText("Save project").click(),
  ]);
  const managePRs=panel.getByRole("button",{name:"Manage sources and import PRs"});
  if(await managePRs.isVisible())await managePRs.click();
  await panel.getByText(/Import a merged PR/).waitFor();
  const savedPhoto=await page.evaluate(async ()=>(await (await fetch("/app/board/workspace")).json()).find(p=>p.category==="Research").background);
  assert.equal(savedPhoto,"data:image/png;base64,"+pixel);
  await page.evaluate(async src=>{const img=new Image();img.src=src;await img.decode()},savedPhoto);
  const resourcesPanel=panel.getByText("Resources, tools and follow-ups");
  await resourcesPanel.click();
  await panel.getByLabel("Record type").selectOption("attachment");
  await panel.getByLabel("Source or verification evidence").fill("fixture");
  await panel.getByLabel(/File up to/).setInputFiles({name:"notes.txt",mimeType:"text/plain",buffer:Buffer.from("proof")});
  await panel.getByText("Save record",{exact:true}).click();
  await panel.getByText(/notes.txt · Attachment/).click();
  assert.equal(await panel.getByText("Download file",{exact:true}).getAttribute("href"),"data:application/octet-stream;base64,cHJvb2Y=");
  await resourcesPanel.click();
  const link = await panel.getByText("Export Markdown").getAttribute("href");
  assert.equal(
    await page.evaluate(async (path) => (await fetch(path)).text(), link),
    "# Change Log\n",
  );
  if (process.env.WUMODE_LIVE_PR72 === "yes") {
    const changes = panel.locator(".project-changes");
    await changes.getByLabel(/GitHub owner/).fill("zxy920319/WuMode-Hub");
    await changes.getByRole("button", { name: "Connect", exact: true }).click();
    for (let i = 0; i < 2; i++) {
      await changes
        .getByLabel("GitHub pull request")
        .fill("https://github.com/zxy920319/WuMode-Hub/pull/72");
      await changes
        .getByRole("button", { name: "Import", exact: true })
        .click();
      await changes.locator("summary").filter({ hasText: "#72" }).waitFor();
      await page.locator('.project-changes[aria-busy="false"]').waitFor();
    }
    const item = changes.locator("summary").filter({ hasText: "#72" });
    assert.equal(await item.count(), 1);
    await item.click();
    await changes
      .getByLabel("Context, verification or follow-up")
      .fill("Continue with the recorded original.");
    await changes.getByText("Append", { exact: true }).click();
    await changes
      .locator("pre")
      .filter({ hasText: "Continue with the recorded original." })
      .waitFor();
    const md = await page.evaluate(
      async (path) => (await fetch(path)).text(),
      link,
    );
    assert.equal(md.split("### [PR #72]").length, 2);
    assert.ok(md.includes("f9f0cbc4bdefa4c993e0a71bd4ebbac43c44b536"));
    assert.ok(md.includes("Continue with the recorded original."));
    await changes.getByText("Draft spec from delivery").click();
    const draftSource = await panel.getByLabel("Markdown source").inputValue();
    assert.ok(
      draftSource.includes("/pull/72") && draftSource.includes("&change="),
    );
    page.once("dialog", (d) => d.accept());
    await panel.getByRole("button", { name: "Sample project", exact: true }).click();
  }
  page.once("dialog", (d) => d.accept());
  await panel.getByText("Archive project").click();
  await panel.getByText("Restore project").waitFor();
  await panel.getByText(/available to authorized agents/).waitFor();
  await panel.getByText("Restore project").click();
  await panel.getByText("Archive project").waitFor();
  await panel
    .getByLabel("Manage project")
    .selectOption({ label: "HOME · Home" });
  const projectKey = panel.getByLabel("Project key");
  await panel.getByRole("heading", { name: "Home", exact: true }).waitFor();
  await projectKey.fill("demo");
  await panel.getByText("This project key is already in use.").waitFor();
  assert.ok(await panel.getByText("Save project").isDisabled());
  await projectKey.fill("hq");
  assert.equal(await projectKey.inputValue(), "HQ");
  await panel.getByText("Save project").click();
  await panel.getByLabel("Manage project").locator("option").filter({hasText:"HQ · Home"}).waitFor({state:"attached"});
  const oldKey = await page.evaluate(async (id) => {
    const response = await fetch("/app/board/" + id + "/HOME-001");
    return (await response.json())[0].Key;
  }, await panel.getByLabel("Manage project").inputValue());
  assert.equal(oldKey, "HOME-001");
  await panel.getByText(/Retrospectives/).click();
  await panel.getByText("New retrospective").click();
  await panel.getByLabel("Report title").fill("Notes");
  await panel.getByLabel("Markdown source").fill("Keep evidence");
  await panel.getByText("Record revision").click();
  await panel.getByText(/Retrospectives · 1/).waitFor();
    // Follow an existing ticket through implementation and an independent observation.
  await panel.getByText("Resources, tools and follow-ups").click();
  await panel.getByLabel("Record type").selectOption("candidate");
  await panel.getByLabel("Record name").fill("Delivery review");
  await panel.getByLabel("Link original").selectOption({index:1});
  await panel.getByLabel("Applicable scope").fill("Releases");
  await panel.getByLabel("Proposal and evidence").fill("Verify package before merge");
  async function advanceRecord(version,next) {
    await panel.getByText("Save record",{exact:true}).click();
    const entry=panel.locator("summary").filter({hasText:"Delivery review"}).filter({hasText:"v"+version});
    await entry.click();
    if(next)await entry.locator("..").getByRole("button",{name:next,exact:true}).click();
  }
  await advanceRecord(1,"Approved");
  await panel.getByLabel("Target type").selectOption("Instructions");
  await panel.getByLabel("Target reference").fill("Delivery policy");
  await panel.getByLabel("Details or decision reason").fill("Accepted for releases");
  await advanceRecord(2,"Follow-up");
  await panel.getByLabel("Existing action ticket").selectOption({index:1});
  await panel.getByLabel("Details or decision reason").fill("Use existing work");
  await advanceRecord(3,"Implemented · awaiting verification");
  await panel.getByLabel("Change version or URL").fill("Instructions v4");
  await panel.getByLabel("Expected improvement").fill("Catch missing packages early");
  // A delayed focus after choosing the next state must not steal typing.
  assert.equal(await panel.getByLabel("Change version or URL").inputValue(), "Instructions v4");
  assert.equal(await panel.getByLabel("Expected improvement").inputValue(), "Catch missing packages early");
  await advanceRecord(4,"Verified effective");
  await panel.getByLabel("Later case").selectOption({index:1});
  await panel.getByLabel("Observed evidence").fill("Review caught missing installer before merge");
  await advanceRecord(5);
  await panel.getByText("Review caught missing installer before merge").waitFor();
  await panel.getByText("Resources, tools and follow-ups").click();
  await panel.getByRole("button", { name: "Instructions", exact: true }).click();
  await panel.getByLabel("Markdown source").fill("Read requirements");
  await panel.getByLabel("Change note").fill("Initial");
  await panel.getByText("Publish version").click();
  await panel.getByText("Published text").waitFor();
  await panel.getByRole("button", { name: "Home", exact: true }).click();
  await panel.getByRole("button", { name: "Spec", exact: true }).click();
  await panel.getByLabel("Spec title").fill("Decision record");
  await panel.getByLabel("Markdown source").fill("# First revision");
  await panel.getByLabel("Change note").fill("Initial");
  await panel.getByText("Publish version").click();
  await panel.getByText("Published text").waitFor();
  await panel.getByRole("button", { name: "Home", exact: true }).click();
  await panel.getByText(/Charter & sync/).click();
  await panel.getByLabel("Sharing scope").selectOption("wumode");
  await panel.getByLabel("Published spec").selectOption({label:"Decision record v1"});
  await panel.getByLabel("Reason for sharing with the space").fill("Common principles");
  page.once("dialog", dialog=>dialog.dismiss());
  await panel.getByRole("button",{name:"Share latest with space"}).click();
  assert.equal(await panel.getByLabel("Reason for sharing with the space").inputValue(),"Common principles");
  page.once("dialog", dialog=>dialog.accept());
  await panel.getByRole("button",{name:"Share latest with space"}).click();
  await panel.locator("summary").filter({hasText:/Memory Space · wumode.*Decision record v1/}).waitFor();
  await panel.getByRole("button", { name: "Close" }).click();
  await page.getByText("Parent item", { exact: true }).click();
  {
    await page.locator("#tab-delivery").click();
    const shelf = page.locator(".file-library").filter({hasText:"Attachments"}).first();
    await shelf.locator("summary").first().click();
    await shelf.locator(".file-drop input").setInputFiles({name:"proof.png",mimeType:"image/png",buffer:Buffer.from(pixel,"base64")});
    await shelf.getByText("proof.png",{exact:true}).waitFor();
    await shelf.getByText("Preview / download",{exact:true}).click();
    await shelf.locator("img").evaluate(img=>img.decode());
    const [download]=await Promise.all([page.waitForEvent("download"),shelf.getByText("Download original").click()]);
    assert.equal(download.suggestedFilename(),"proof.png");
    for(const action of ["paste","drop"]){
      await shelf.locator(".file-drop").evaluate((el,{action,pixel})=>{
        const dt=new DataTransfer();
        dt.items.add(new File([Uint8Array.from(atob(pixel),c=>c.charCodeAt(0))],action+".png",{type:"image/png"}));
        el.dispatchEvent(action==="paste"?new ClipboardEvent("paste",{bubbles:true,clipboardData:dt}):new DragEvent("drop",{bubbles:true,dataTransfer:dt}));
      },{action,pixel});
      await shelf.getByText(action+".png",{exact:true}).waitFor();
    }
    await shelf.getByText("Set cover",{exact:true}).first().click();
    await page.locator(".file-cover").first().evaluate(img=>img.decode());
    const client=await request.newContext({ignoreHTTPSErrors:true});
    const invoke=async(kind,task,object_id)=>{
      const result=await client.post(origin+"/remote/v1/files",{headers:{Origin:origin,Authorization:"Bearer "+access,"WuMode-Version":"1"},data:{project_id:deliveryProject,native_id:"file-fixture",request_id:randomUUID(),object_id,kind,task}});
      assert.equal(result.status(),200);
      return (await result.json()).context;
    };
    const source=(await invoke("list",{target:ticket})).find(x=>x.name==="paste.png");
    const original=await invoke("get",{version_id:source.version_id},source.file_id);
    assert.equal(original.data,pixel);
    const edited=await page.evaluate(async data=>{
      const img=new Image();img.src="data:image/png;base64,"+data;await img.decode();
      const canvas=document.createElement("canvas");canvas.width=2;canvas.height=1;
      const ctx=canvas.getContext("2d");ctx.drawImage(img,0,0);ctx.fillStyle="green";ctx.fillRect(1,0,1,1);
      return canvas.toDataURL().split(",")[1];
    },original.data);
    await invoke("put",{target:ticket,kind:"delivery",name:"result.png",data:edited,version_id:randomUUID(),base_version:source.version_id},source.file_id);
    const diagram=randomUUID(),file=randomUUID(),version=randomUUID(),artifact=randomUUID();
    const createIdea=await client.post(origin+"/remote/v1/manage",{headers:{Origin:origin,Authorization:"Bearer "+access,"WuMode-Version":"1"},data:{project_id:deliveryProject,native_id:"file-fixture",request_id:randomUUID(),object_id:diagram,kind:"idea_write",task:{original:"Service topology"}}});
    assert.equal(createIdea.status(),200);
    const hostile="<script>window.__unsafe=true</script><svg onload='window.__unsafe=true'></svg>";
    await invoke("put",{name:"prototype.html",data:Buffer.from(hostile).toString("base64"),version_id:version},file);
    await invoke("artifact",{idea_id:diagram,content_version:1,ticket_id:ticket,type:"prototype",description:"Service topology",source:{file_id:file,version_id:version}},artifact);
    await page.getByText("Editable artifacts",{exact:true}).click();
    await page.getByRole("button",{name:/^source ·/i}).click();
    const sourceEditor=page.getByLabel("Artifact source");
    assert.equal(await sourceEditor.inputValue(),hostile);
    assert.equal(await page.evaluate(()=>window.__unsafe),undefined);
    await sourceEditor.fill("second version");
    await page.getByText("Save new version",{exact:true}).click();
    await page.getByText("preview not regenerated",{exact:true}).waitFor();
    await page.getByText("Editable artifacts",{exact:true}).click();
    const versions=await invoke("artifacts",{history:true},artifact);
    assert.equal(versions.length,2);
    assert.equal((await invoke("get",{version_id:version},file)).data,Buffer.from(hostile).toString("base64"));
    const ideaTab=await context.newPage();
    ideaTab.setDefaultTimeout(9000);
    await ideaTab.goto(app+"#ideas?project="+deliveryProject+"&id="+diagram);
    await ideaTab.getByText("Editable artifacts",{exact:true}).click();
    await ideaTab.getByRole("button",{name:/^source ·/i}).click();
    assert.equal(await ideaTab.getByLabel("Artifact source").inputValue(),"second version");
    await ideaTab.close();
    await client.dispose();
    await shelf.locator("summary").first().click();
    await shelf.locator(".file-drop").waitFor({state:"detached"});
    await shelf.locator("summary").first().click();
    const result=shelf.locator("section").filter({hasText:"result.png"});
    await result.getByText("Preview / download",{exact:true}).click();
    assert.equal(await result.locator("img").evaluate(async img=>{await img.decode();return img.naturalWidth}),2);
    for(const name of ["proof.png","paste.png","drop.png","result.png"]){
      const row=shelf.locator("section").filter({hasText:name});
      await row.getByText("Unlink",{exact:true}).click();
      await row.waitFor({state:"detached"});
    }
    await page.locator(".file-cover").waitFor({state:"detached"});
    await shelf.locator(".file-drop").evaluate(el=>{
      const data=new DataTransfer();
      data.items.add(new File(["first"],"batch-first.txt"));
      data.items.add(new File([new Uint8Array(8388609)],"too-large.bin"));
      data.items.add(new File(["second"],"batch-second.txt"));
      el.dispatchEvent(new DragEvent("drop",{bubbles:true,dataTransfer:data}));
    });
    await shelf.getByText("3 files · 2 uploaded · 1 failed · 0 unconfirmed").waitFor();
    for (const word of ["first","second"]) {
      const row=shelf.locator("section").filter({hasText:"batch-"+word+".txt"});
      await row.getByText("Preview / download",{exact:true}).click();
      const link=row.locator("a[download]");
      const [copy]=await Promise.all([page.waitForEvent("download"),link.click()]);
      assert.equal(copy.suggestedFilename(),"batch-"+word+".txt");
      assert.equal(await readFile(await copy.path(),"utf8"),word);
      await row.getByText("Unlink",{exact:true}).click();
      await row.waitFor({state:"detached"});
    }
    for(const [name,bytes,selector] of [
      ["manual.pdf","%PDF-1.4\n%%EOF","iframe"],
      ["video.webm","\x1a\x45\xdf\xa3","video"],
      ["notes.docx","PK\x03\x04","a[download]"]
    ]){
      await shelf.locator(".file-drop input").setInputFiles({name,mimeType:"application/octet-stream",buffer:Buffer.from(bytes,"latin1")});
      const row=shelf.locator("section").filter({hasText:name});
      await row.getByText("Preview / download",{exact:true}).click();
      await row.locator(selector).waitFor({state:"attached"});
      await row.getByText("Unlink",{exact:true}).click();
      await row.waitFor({state:"detached"});
    }
    await shelf.locator("summary").first().click();
  }
  // Owner settings use real disposable directories. Lose only the response
  // after a committed copy, then reconcile from a fresh read.
  const settings=await context.newPage();
  settings.setDefaultTimeout(9000);
  await settings.goto(app+"#projects?settings=services");
  const storage=settings.locator(".file-storage");
  const action=name=>storage.getByRole("button",{name,exact:true}).click();
  await action("Manage storage");
  const active=storage.locator("p").filter({hasText:"Active location"});
  await active.filter({hasText:"Existing directory"}).waitFor();
  await storage.getByLabel(/Custom directory/).check();
  await action("Test access");
  await storage.getByText(/Read and write test passed/).waitFor();
  await action("Cancel");
  await action("Manage storage");
  await active.filter({hasText:"Existing directory"}).waitFor();
  await settings.route("**/owner/file-storage",async route=>{
    await route.continue({headers:{...route.request().headers(),"x-csrf-token":"invalid"}});
  },{times:1});
  await action("Test access");
  await storage.getByRole("alert").filter({hasText:"owner access"}).waitFor();
  await action("Refresh location");
  for(const label of ["Custom directory","NAS · mounted directory","Existing directory"]){
    await storage.getByLabel(new RegExp(label)).check();
    await action("Test access");
    await storage.getByText(/Read and write test passed/).waitFor();
    if(label==="Custom directory")await settings.route("**/owner/file-storage",async route=>{
      const response=await route.fetch();
      assert.equal(response.status(),200);
      await route.abort();
    },{times:1});
    await action("Copy and switch");
    if(label==="Custom directory"){
      await storage.getByRole("alert").filter({hasText:"unconfirmed"}).waitFor();
      await action("Refresh location");
    }else await storage.getByText(/All versions verified/).waitFor();
    await active.filter({hasText:label}).waitFor();
    assert.ok(await storage.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
  }
  await settings.close();
  const observer = await context.newPage();
  observer.setDefaultTimeout(9000);
  const frames = [];
  observer.on("websocket", ws => {
    if (ws.url().endsWith("/app/board/stream"))
      ws.on("framereceived", ({payload}) => frames.push(payload));
  });
  await observer.goto(page.url());
  await observer.getByText("Add subtask").waitFor();
  await page.locator("#tab-overview").click();
  await page.getByText("Add subtask").click();
  const prepare = page.getByLabel(/Prepare task for agents/);
  assert.equal(await prepare.isVisible(), false);
  await page.getByText("Additional settings",{exact:true}).click();
  await page.locator(".task-plan > summary").click();
  assert.equal((await prepare.boundingBox()).width, 18);
  assert.equal((await prepare.boundingBox()).height, 18);
  await page.getByLabel("Task title").fill("Nested capture");
  const goalField = page.getByRole("textbox", { name: "Goal (optional)", exact:true });
  await goalField.fill("Family can read shared files");
  await page.getByLabel(/Requirements \(one/).fill("Check visible output");
  await page
    .getByRole("textbox", { name: "Description", exact: true })
    .fill("Do work");
  await page.getByLabel(/References ·/).fill("docs/requirements.md");
  await page.getByLabel(/Skills and MCP/).fill("Local editor");
  await page.getByLabel("Task type").selectOption("code");
  assert.equal(await goalField.inputValue(), "Family can read shared files");
  await page.getByLabel("Work branch", {exact:true}).fill("feature/demo");
  await page.getByLabel("Target branch").fill("release");
  await page.getByLabel("Task type").selectOption("general");
  await page.getByLabel(/Prepare task/).check();
  await page
    .getByLabel("Linked specs")
    .selectOption({ label: "Decision record" });
  await page.getByLabel("Due date").fill("2026-12-15");
  await page.getByRole("button", { name: "Create task" }).click();
  // The parent already has one child. Wait for the observer to receive
  // the new total before it chooses the first populated mobile lane.
  const subboard = observer.getByRole("button", {name: /Sub-board/});
  await subboard.getByText(/\/ 2 completed/).waitFor();
  await subboard.click();
  await observer.locator(".cards .card").filter({hasText:"Nested capture"}).first().waitFor();
  assert.ok(frames.includes("sync") && frames.includes("board"), JSON.stringify(frames));
  await observer.close();
  await page.getByText("Nested capture", { exact: true }).click();
  await page.reload();
  await page
    .locator("dialog[open]")
    .getByText("Nested capture", { exact: true })
    .waitFor();
  await page.locator("dialog[open]").getByText("Family can read shared files", {exact:true}).waitFor();
  await page.getByRole("button", { name: "Edit task" }).click();
  assert.equal(await goalField.inputValue(), "Family can read shared files");
  await page.setViewportSize({width:1280,height:900});
  await goalField.fill("Discard this goal");
  page.once("dialog", d => d.accept());
  await page.getByRole("button", {name:"Cancel",exact:true}).click();
  await page.locator("dialog[open]").getByText("Family can read shared files", {exact:true}).waitFor();
  await page.setViewportSize({width:390,height:844});
  await page.getByRole("button", { name: "Edit task" }).click();
  assert.equal(await goalField.inputValue(), "Family can read shared files");
  await page.getByLabel("Task title").fill("Reopen draft");
  await page.reload();
  await page.getByRole("button", { name: "Edit task" }).click();
  await page.getByText(/Draft restored/).waitFor();
  assert.equal(
    await page.getByLabel("Task title").inputValue(),
    "Reopen draft",
  );
  await page.getByLabel("Task title").fill("Nested capture");
  await page
    .getByRole("combobox", { name: "Parent", exact: true })
    .selectOption("");
  await page.getByRole("button", { name: "Save changes" }).click();
  await page.locator("dialog[open]").waitFor({ state: "hidden" });
  await page.getByText("Nested capture", { exact: true }).waitFor();
  // A dialog can close before the board has reconciled the new parent.
  const moved = page.locator(".cards .card").filter({ hasText: "Nested capture" });
  await moved.waitFor();
  await page.waitForURL(url => {
    const params = new URLSearchParams(url.hash.split("?")[1]);
    return url.hash.startsWith("#board?") && params.has("project") &&
      !params.has("scope") && !params.has("ticket") && !params.has("history");
  });
  // The new route must survive a reload after the native close event.
  await page.reload();
  await moved.waitFor();
  assert.equal(await page.locator("dialog[open]").count(), 0);
  assert.equal(await page.evaluate(() => !!history.state?.boardDetail), false);
  const projectID = new URLSearchParams(new URL(page.url()).hash.split("?")[1]).get("project");
  // Milestone conversion uses the same editor and mutation receipt.
  {
    await moved.locator(".card-title").click();
    const edit = page.getByRole("button",{name:"Edit task"});
    const save = page.getByRole("button",{name:"Save changes"});
    const kind = page.getByLabel("Task type");
    const panel = page.locator("dialog[open] .milestone-panel");
    await edit.click();
    await page.locator(".task-plan > summary").click();
    await kind.selectOption("milestone");
    page.once("dialog", d=>d.dismiss());
    await save.click();
    assert.equal(await kind.inputValue(),"milestone");
    for(const code of [403,409]) {
      await page.route("**/app/board/edit", r=>r.fulfill({status:code}), {times:1});
      page.once("dialog", d=>d.accept());
      await save.click();
      await page.locator(".edit-ticket [role=alert]:focus").waitFor();
      assert.equal(await kind.inputValue(),"milestone");
    }
    let key;
    await page.route("**/app/board/edit",async r=>{
      key=r.request().postDataJSON().Request;
      const committed=await r.fetch();
      assert.equal(committed.status(),204);
      await r.abort();
    },{times:1});
    page.once("dialog", d=>d.accept());
    await save.click();
    const retry=page.getByRole("button",{name:"Retry save"});
    await retry.waitFor();
    const replay=page.waitForRequest(r=>r.url().endsWith("/app/board/edit"));
    await retry.click();
    assert.equal((await replay).postDataJSON().Request,key);
    for(const width of [390,1280]){
      await page.setViewportSize({width,height:844});
      await panel.getByText(/Implemented 0.0/).waitFor();
      await panel.getByText("Family can read shared files").waitFor();
      const summary=panel.locator("summary").first();
      await summary.focus();
      await summary.press("Enter");
      // Re-reading the board must not detach the focused disclosure.
      const progressRead=page.waitForResponse(r=>r.url().endsWith("/milestone") && r.ok());
      await page.evaluate(()=>window.dispatchEvent(new Event("pageshow")));
      await progressRead;
      await panel.getByText(/Implemented 0.0/).waitFor();
      assert.ok(await summary.evaluate(el=>el.parentElement.open));
      assert.ok(await summary.evaluate(el=>document.activeElement===el));
      assert.ok(await panel.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
      await summary.press("Enter");
    }
    await page.reload();
    await panel.getByText(/Implemented 0.0/).waitFor();
    await edit.click();
    await page.locator(".task-plan > summary").click();
    await kind.selectOption("general");
    page.once("dialog", d=>d.accept());
    await save.click();
    await edit.waitFor();
    await page.keyboard.press("Escape");
    await page.locator("dialog[open]").waitFor({state:"hidden"});
    await page.setViewportSize({width:390,height:844});
    console.log("milestone journey 390 and desktop passed");
  }
  // Archive and unarchive an already cancelled task through the manual editor.
  for (const [status, archived] of [["cancelled", false], ["cancelled", true], ["cancelled", false], ["todo", false]]) {
    await moved.locator(".card-title").click();
    await page.getByRole("button", {name:"Edit task"}).click();
    const editor = page.locator(".edit-ticket");
    const state = editor.locator("label").filter({hasText:/^Status/}).locator("select");
    if (await state.inputValue() !== status) await state.selectOption(status);
    await editor.getByRole("checkbox", {name:"Archived",exact:true}).setChecked(archived);
    const saved = page.waitForResponse(r => r.url().endsWith("/app/board/edit"));
    await page.getByRole("button", {name:"Save changes"}).click();
    assert.equal((await saved).status(), 204);
    await page.locator("dialog.detail[open]").waitFor({state:"hidden"});
    const item = await page.evaluate(async id =>
      (await (await fetch("/app/board/"+id)).json()).find(x=>x.Title==="Nested capture"), projectID);
    assert.deepEqual([item.State,item.Archived],[status,archived]);
  }
  const statuses = await page.evaluate(async projectID => {
    const { csrf } = await (await fetch("/owner/sessions")).json();
    const projects = await (await fetch("/app/board")).json();
    const p = projects.find(row => row.ID === projectID);
    const other = projects.find(row => row.ID !== projectID);
    const path = "/app/board/" + p.ID;
    const cards = async () => await (await fetch(path)).json();
    const current = async () =>
      (await cards()).find((c) => c.Title === "Nested capture");
    const mutate = async (change) => {
      const c = await current();
      return (
        await fetch("/app/board/edit", {
          method: "POST",
          headers: { "X-CSRF-Token": csrf, "Content-Type": "application/json" },
          body: JSON.stringify({
            ID: c.ID,
            Project: p.ID,
            Request: crypto.randomUUID(),
            Version: c.Version,
            Title: c.Title,
            Description: c.Description,
            Priority: c.Priority,
            Tags: c.Tags,
            ...change,
          }),
        })
      ).status;
    };
    const before = await current();
    const invalid = await mutate({ Move: true, Parent: other.ID });
    const self = await mutate({ Move: true, Parent: before.ID });
    const results = [
      invalid,
      self,
      await mutate({ Archived: true }),
      (await current()).Archived,
      await mutate({ Archived: false }),
      await mutate({ State: "cancelled" }),
      (await current()).Restorable,
      await mutate({ State: "todo" }),
      (await current()).State,
    ];
    const restored = await current();
    return [...results, !!restored.Parent, !!restored.Archived];
  }, projectID);
  assert.deepEqual(statuses, [
    409,
    400,
    204,
    true,
    204,
    204,
    true,
    204,
    "todo",
    false,
    false,
  ]);
  for (let attempt = 0; attempt < 2; attempt++) {
    await page.reload();
    try {
      await moved.waitFor();
    } catch (error) {
      console.error("Nested reload", await page.evaluate(() => ({
        route: location.hash,
        cards: document.querySelectorAll(".cards .card").length,
        stage: document.querySelector(".stages [aria-pressed=true]")?.textContent,
        alerts: [...document.querySelectorAll('[role=alert]')].map(el => el.textContent),
      })));
      throw error;
    }
  }
  const lane = page.locator(".column .cards").filter({hasText: "Nested capture"});
  const titles = () => lane.locator(".card-title").allTextContents();
  const initial = await titles();
  const at = initial.indexOf("Nested capture");
  assert.ok(at >= 0 && initial.length > 1);
  const step = at > 0 ? -1 : 1;
  const [response] = await Promise.all([
    page.waitForResponse((r) => r.url().endsWith("/board/edit")),
    moved.press(step < 0 ? "Alt+ArrowUp" : "Alt+ArrowDown"),
  ]);
  assert.equal(response.status(), 204);
  await page.reload();
  await moved.waitFor();
  assert.equal((await titles()).indexOf("Nested capture"), at + step);
  await page.getByText("Edit original", { exact: true }).click();
  await page.getByRole("button", { name: "Edit task" }).click();
  await page.getByLabel("Task title").fill("Revised ticket");
  await page
    .getByRole("textbox", { name: "Description", exact: true })
    .fill("Retain evidence");
  await page
    .getByRole("combobox", { name: "Priority", exact: true })
    .selectOption("P1");
  await page.getByLabel(/Tags \(one/).fill("UI\nAccess");
  await page.locator(".task-plan > summary").click();
  await page.getByLabel("Scope",{exact:true}).fill("Board scope");
  await page.getByLabel("Resource scopes",{exact:true}).fill("apps/web");
  const saveEdit = page.getByRole("button", { name: "Save changes" });
  await page.route("**/app/board/edit", (r) => r.fulfill({ status: 409 }), {
    times: 1,
  });
  await saveEdit.click();
  await page.getByText(/Task changed/).waitFor();
  assert.equal(
    await page.getByLabel("Task title").inputValue(),
    "Revised ticket",
  );
  // The first attempt never reaches the server.
  await page.route("**/app/board/edit", r => r.abort(), {times: 1});
  await saveEdit.click();
  await page.getByText(/Retry uses the same request/).waitFor();
  let editBody;
  await page.route(
    "**/app/board/edit",
    async (r) => {
      editBody = r.request().postData();
      const res = await r.fetch();
      assert.equal(res.status(), 204);
      await r.abort();
    },
    { times: 1 },
  );
  await page.getByRole("button", { name: "Retry save" }).click();
  await page.getByText(/Retry uses the same request/).waitFor();
  await page.getByRole("button", { name: "Retry save", disabled: false }).waitFor();
  await page.reload();
  await page.getByRole("button", { name: "Edit task" }).click();
  const replay = page.waitForRequest((r) => r.url().endsWith("/board/edit"));
  await page.getByRole("button", { name: "Retry save" }).click();
  assert.equal((await replay).postData(), editBody);
  await page.getByRole("button", { name: "Edit task" }).waitFor();
  await page.getByRole("dialog").getByText("Retain evidence", {exact:true}).waitFor();
  await page.getByRole("button", { name: "Edit task" }).click();
  await page.getByLabel("Task title").fill("Intermediate edit");
  await page.route("**/app/board/edit", async route => {
    const edit = route.request().postDataJSON();
    assert.equal((await route.fetch()).status(), 204);
    const later = await route.fetch({ postData: {
      ...edit, Request: crypto.randomUUID(), Version: edit.Version + 1,
      Title: "Revised ticket", Description: "Later revision",
    }});
    assert.equal(later.status(), 204);
    await route.abort();
  }, { times: 1 });
  await saveEdit.click();
  await page.getByText(/Retry uses the same request/).waitFor();
  await page.reload();
  await page.getByRole("button", { name: "Edit task" }).click();
  await page.getByRole("button", { name: "Retry save" }).click();
  await page.getByText(/Saved, then changed again/).waitFor();
  await page.getByRole("dialog").getByText("Later revision").waitFor();
  // Exercise the real optimistic version and replay checks, including attempts
  // to edit a group and its cancelled descendant.
  const refused = await page.evaluate(async (raw) => {
    const edit = JSON.parse(raw);
    const { csrf } = await (await fetch("/owner/sessions")).json();
    const cards = await (await fetch("/app/board/" + edit.Project)).json();
    async function send(change, withToken = true) {
      const response = await fetch("/app/board/edit", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          ...(withToken ? { "X-CSRF-Token": csrf } : {}),
        },
        body: JSON.stringify({ ...edit, ...change }),
      });
      return response.status;
    }
    const result = [
      await send({}, false),
      await send({ Request: crypto.randomUUID() }),
      await send({ Title: "Different request" }),
    ];
    for (const title of ["Parent item", "Child item"]) {
      const target = cards.find((c) => c.Title === title);
      result.push(
        await send({
          Request: crypto.randomUUID(),
          Title: title,
          Description: "Group revised",
          Tags: target.Tags,
          Priority: target.Priority,
          Plan: undefined,
          ID: target.ID,
          Version: target.Version,
        }),
      );
    }
    return result;
  }, editBody);
  assert.deepEqual(refused, [403, 409, 409, 204, 204]);
  await page.keyboard.press("Escape");
  // Closing the native dialog schedules a React update to the deep link.
  // Reload only once the route no longer asks to reopen the edited card.
  await page.getByRole("dialog").waitFor({ state: "hidden" });
  await page.waitForURL((url) => !/[?&]ticket=/.test(url.hash));
  await page.reload();
  await page
    .getByRole("button", { name: /Revised ticket.*Access.*P1/ })
    .waitFor();
  await history();
  // Fixture only the local sessions and clipboard. No OS protocol is opened.
  const linked = await page.evaluate(() => {
    const original = window.fetch;
    const sessions = [false,false,true].map(Ended=>({
      ID:crypto.randomUUID(), Native:crypto.randomUUID(), Device:crypto.randomUUID(),
      Last:new Date().toISOString(), Provider:"codex", Directory:"C:\\Example", Live:!Ended, Ended,
    }));
    window.fetch = async (input,init) => {
      const response = await original(input,init);
      if (!/^\/app\/board\/[\da-f-]+\/[\da-f-]+$/.test(input)) return response;
      const rows = await response.json();
      window.ticketPointer=input.split("/")[3]+" · "+rows[0].Key+" · handoff · 请按自身权限读取当前 context。";
      rows[0].Sessions=sessions;
      rows[0].Activity=["decision recorded","password=test-placeholder"];
      return Response.json(rows);
    };
    Object.defineProperty(navigator,"clipboard",{configurable:true,value:{writeText:async text=>{window.note=text;}}});
    window.restoreSessionTest=()=>{window.fetch=original; delete navigator.clipboard;};
    return sessions;
  });
  await page.getByText("Child item", { exact: true }).click();
  await page.locator("#tab-activity").click();
  await page.getByText(/Linked sessions · 3/).click();
  const commands=page.getByRole("button",{name:"Copy Command"});
  assert.equal(await commands.count(),2);
  for(const i of [1,0]){
    await commands.nth(i).click();
    assert.ok((await page.evaluate(()=>window.note)).endsWith("/"+linked[i].ID+"/"+linked[i].Native));
  }
  // The sessions injected into the UI are absent from the actual Hub.
  const beforeHandoff=await page.evaluate(()=>window.note);
  await page.getByText("Manual handoff",{exact:true}).last().click();
  const rejected=page.waitForResponse(r=>r.url().endsWith("/context-preview"));
  await page.getByRole("button",{name:"Copy Handoff Note"}).click();
  assert.equal((await rejected).status(),404);
  await page.getByText("Ticket or session unavailable. Nothing was copied.").waitFor();
  assert.equal(await page.evaluate(()=>window.note),beforeHandoff);
  // A real ticket, independently of any session, exports only its pointer.
  await page.getByRole("button",{name:"Handoff preview",exact:true}).first().click();
  await page.getByRole("button",{name:"Copy ticket pointer only"}).click();
  await page.waitForFunction(()=>window.note===window.ticketPointer);
  await page.getByRole("button",{name:"Close preview",exact:true}).click();
  await page.evaluate(()=>window.restoreSessionTest());
  await page.getByText(/Linked sessions · 3/).click();
  await page.locator("#tab-overview").click();
  await page
    .getByRole("dialog")
    .getByText(/Cancelled/)
    .waitFor();
  await page.getByText("Group revised").waitFor();
  await page.getByRole("button", { name: "Edit task" }).click();
  await page.getByLabel("Task title").fill("Child item");
  await page.getByRole("textbox", { name: "Description", exact: true }).fill("Cancelled correction");
  await saveEdit.click();
  await page.getByRole("dialog").getByText("Cancelled correction", {exact:true}).waitFor();
  await page.getByRole("dialog").getByText("Cancelled", {exact:true}).first().waitFor();
  await page.locator("#tab-checks").click();
  await page.getByRole("dialog").getByText("Show detail", {exact:true}).first().waitFor();
  await page.getByText("No criterion evidence on file").waitFor();
  await page.locator("#tab-overview").click();
  await page.getByRole("dialog").getByText("Design", { exact: true }).waitFor();
  await page
    .getByRole("dialog")
    .getByRole("button", { name: /Parent item/ })
    .click();
  await page
    .getByRole("dialog")
    .getByRole("heading", { name: "Parent item" })
    .waitFor();
  await page.getByRole("button", { name: "Close", exact: true }).click();
  await page.waitForFunction(() =>
    document.activeElement?.getAttribute("aria-label")?.includes("Child item"),
  );
  assert.equal(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
    true,
  );
  assert.equal(
    await page.evaluate(
      async () =>
        (await fetch("/app/board", { method: "POST", body: "{}" })).status,
    ),
    403,
  );
  await page.locator(".project-picker h1 button").click();
  await page.locator("#project-options").getByText("Second",{exact:true}).click();
  await page.locator(".next-tabs").getByText("Board",{exact:true}).click();
  await page.locator(".stages button").nth(1).click();
  await page.locator(".column").nth(1).getByText("Backfilled collection", {exact:true}).waitFor();
  await page.locator(".stages button").first().click();
  await page.locator(".column").first().getByText("Owner override", {exact:true}).waitFor();
    const review = page.locator(".review-dialog");
  await page.locator(".column").first().getByText("Owner override", {exact:true}).click();
  await page.locator(".task-tools").getByRole("button",{name:"Retrospective",exact:true}).click();
  await review.getByLabel("Title",{exact:true}).fill("One review per ticket");
  await review.getByLabel("Findings").fill("Keep the delivery evidence");
  await review.getByText("Save retrospective").click();
  await review.waitFor({state:"hidden"});
  await page.locator(".task-tools").getByRole("button",{name:"Retrospective",exact:true}).click();
  await review.getByLabel("Revision").waitFor();
  assert.equal(await review.getByLabel("Findings").inputValue(),"Keep the delivery evidence");
  await review.getByText("Close",{exact:true}).click();
  await page.keyboard.press("Escape");
  await page.locator(".next-tabs").getByText("Reviews",{exact:true}).click();
  await page.locator(".next-reviews").getByText("One review per ticket").waitFor();
  await page.locator(".next-tabs").getByText("Board",{exact:true}).click();
  await page.locator(".next-bottom").getByRole("button",{name:"More"}).click();
  await page.locator('.next-dialog[open] a[href="#board?reviews=1"]').click();
  await review.getByLabel("Search reports").fill("delivery evidence");
  await review.getByText("One review per ticket").waitFor();
  await review.getByText("Close",{exact:true}).click();
  await page
    .getByText("Child item", { exact: true })
    .waitFor({ state: "detached" });
  await page.locator(".project-picker h1 button").click();
  await page.locator("#project-options").getByText("Home",{exact:true}).click();
  await page.locator(".next-tabs").getByText("Board",{exact:true}).click();
  await history();
  await page.getByText("Child item", { exact: true }).waitFor();
  await page.evaluate(() => {
    const event = new Event("beforeinstallprompt", { cancelable: true });
    event.prompt = async () => {
      document.body.dataset.prompt = "requested";
    };
    window.dispatchEvent(event);
  });
  await page.getByRole("button", { name: "Menu", exact: true }).click();
  await page.getByRole("button", { name: "Install WuMode Hub" }).click();
  await page.getByRole("button", { name: "Add task" }).click();
  await page.waitForFunction(
    () => document.activeElement?.getAttribute("aria-label") === "New ticket",
  );
  assert.equal(
    await page.locator("body").getAttribute("data-prompt"),
    "requested",
  );
  const post = "**/app/board";
  for (const status of [401, 403, 409]) {
    await page.route(post, (r) => r.fulfill({ status }));
    await page.getByLabel("New ticket").fill("Keep my title");
    await page.getByLabel("New ticket").press("Enter");
    await page.getByRole("alert").waitFor();
    assert.equal(
      await page.getByLabel("New ticket").inputValue(),
      "Keep my title",
    );
    await page.unroute(post);
  }
  await page.route(post, (r) => r.abort(), { times: 1 });
  await page.getByLabel("New ticket").press("Enter");
  await page.getByRole("button", { name: "Discard draft" }).waitFor();
  page.once("dialog", (dialog) => dialog.accept());
  // The old rows remain visible while abandon() refreshes the project.
  const refreshed = page.waitForResponse((response) =>
    response.request().method() === "GET" &&
    /^\/app\/board\/[a-f0-9-]{36}$/.test(new URL(response.url()).pathname) &&
    response.ok()
  );
  await page.getByRole("button", { name: "Discard draft" }).click();
  await refreshed;
  // Cancelling a quick capture restores the previously selected Done tab.
  assert.equal(await page.locator(".stages button").nth(2).getAttribute("aria-pressed"),"true");
  await page.locator(".stages button").first().click();
  await page.locator('input[aria-label="New ticket"]:read-write').waitFor();
  await page.getByText("Parent item", { exact: true }).waitFor();
  assert.equal(await page.getByLabel("New ticket").inputValue(), "");
  assert.ok(await page.getByLabel("New ticket").isEditable());
  let posts = 0;
  page.on("request", (r) => {
    if (r.method() === "POST" && new URL(r.url()).pathname === "/app/board")
      posts++;
  });
  await page.route(post, async (route) => {
    if (route.request().method() !== "POST") return route.continue();
    const response = await route.fetch();
    assert.equal(response.status(), 204);
    await route.abort();
  });
  await page.getByLabel("New ticket").fill("Confirm shipment");
  await page.getByRole("button", { name: "Add", exact: true }).click();
  await page
    .getByRole("alert")
    .filter({ hasText: /Save unconfirmed/ })
    .waitFor();
  await page.unroute(post);
  await page.getByRole("button", { name: "Retry", exact: true }).click();
  await page.getByText("Confirm shipment", { exact: true }).waitFor();
  assert.equal(posts, 1);
  const shipmentKey = await page.locator(".cards .card").filter({hasText:"Confirm shipment"}).locator(".task-key").innerText();
  assert.match(shipmentKey, /^HQ-[0-9]{3,}$/);
  await page.reload();
  await page.getByText("Confirm shipment", { exact: true }).waitFor();
  assert.equal(
    await page.getByText("Confirm shipment", { exact: true }).count(),
    1,
  );
  await page.setViewportSize({width:1280,height:900});
  const shipment=page.locator(".cards .card").filter({hasText:"Confirm shipment"});
  assert.equal(await shipment.locator(".task-key").innerText(), shipmentKey);
  const search = page.getByLabel("Search tickets");
  await search.fill(shipmentKey.toLowerCase());
  assert.equal(await page.locator(".cards .card").count(), 1);
  await search.fill("");
  const destination=i=>page.locator(".column").nth(i);
  const verifyLane=async i=>destination(i).getByText("Confirm shipment",{exact:true}).waitFor();
  for (const title of ["Finished group", "Open group", "Manual group"]) {
    const alreadyDone = title === "Finished group";
    const subtask = title + " member";
    await page.getByLabel("New ticket").fill(title);
    await page.getByRole("button", { name: "Add", exact: true }).click();
    await destination(0).getByText(title, { exact: true }).click();
    await page.getByText("Add subtask").click();
    await page.getByLabel("Task title").fill(subtask);
    await page.getByRole("button", { name: "Create task" }).click();
    await destination(0).getByText(subtask, { exact: true }).waitFor();
    const drag = (name, lane) => page.locator(".cards .card")
      .filter({hasText:name}).dragTo(destination(lane), {targetPosition:{x:12,y:12}});
    if (title === "Manual group") {
      // Move the parent directly before any child or agent starts work.
      await page.getByRole("button", { name: /Up one level/ }).click();
      await destination(0).getByText(title, {exact:true}).waitFor();
      const confirmGroup = page.waitForEvent("dialog").then(async dialog => {
        assert.equal(dialog.type(), "confirm");
        assert.match(dialog.message(), /Subtasks keep their states/);
        await dialog.accept();
      });
      await drag(title, 1);
      await confirmGroup;
      await destination(1).getByText(title, {exact:true}).waitFor();
      assert.equal(await page.locator("dialog[open], [role=dialog]:visible").count(), 0);
      await page.reload();
      await destination(1).getByText(title, {exact:true}).waitFor();
      const states = await page.evaluate(async ({project,title,subtask}) => {
        const cards = await (await fetch("/app/board/" + project)).json();
        return [title,subtask].map(name => cards.find(c => c.Title === name)?.State);
      }, {project:deliveryProject,title,subtask});
      assert.deepEqual(states, ["in_progress","todo"]);
      continue;
    }
    await drag(subtask, 1);
    await destination(1).getByText(subtask, {exact:true}).waitFor();
    if (alreadyDone) {
      await drag(subtask, 0);
      await destination(0).getByText(subtask, {exact:true}).waitFor();
      await drag(subtask, 2);
      await destination(2).getByText(subtask, { exact:true }).waitFor();
    }
    await page.getByRole("button", { name: /Up one level/ }).click();
    await destination(1).getByText(title, {exact:true}).waitFor();
    if (!alreadyDone) {
      const cancelled = page.waitForEvent("dialog").then(async dialog => {
        assert.match(dialog.message(), /Subtasks are still in progress/);
        await dialog.dismiss();
      });
      await drag(title, 0);
      await cancelled;
      await page.reload();
      await destination(1).getByText(title, {exact:true}).waitFor();
      page.once("dialog", async dialog => {
        assert.match(dialog.message(), /Subtasks are still in progress/);
        await dialog.accept();
      });
    }
    await drag(title, 0);
    await destination(0).getByText(title, {exact:true}).waitFor();
    const childState = await page.evaluate(async ({ project, subtask }) => {
      const cards = await (await fetch("/app/board/" + project)).json();
      return cards.find(card => card.Title === subtask)?.State;
    }, { project: deliveryProject, subtask });
    assert.equal(childState, alreadyDone ? "done" : "in_progress");
    if (!alreadyDone) page.once("dialog", async dialog => {
      assert.match(dialog.message(), /close 1 open subtask/);
      await dialog.accept();
    });
    await drag(title, 2);
    await destination(2).getByText(title, { exact:true }).waitFor();
    await page.reload();
    await destination(2).getByText(title, { exact:true }).waitFor();
    if (alreadyDone) {
      await destination(2).getByText(title, {exact:true}).click();
      await page.getByRole("button", {name:/Sub-board/}).click();
      for (const accept of [false, true]) {
        const warning = page.waitForEvent("dialog").then(async dialog => {
          assert.match(dialog.message(), /Finished group · .* v[0-9]+ .*Previous acceptance becomes historical/);
          if (accept) await dialog.accept();
          else await dialog.dismiss();
        });
        await drag(subtask, 0);
        await warning;
        await destination(accept ? 0 : 2).getByText(subtask, {exact:true}).waitFor();
        const states = await page.evaluate(async ({project,title,subtask}) => {
          const cards = await (await fetch("/app/board/" + project)).json();
          return [title,subtask].map(name => cards.find(c => c.Title === name).State);
        }, {project:deliveryProject,title,subtask});
        assert.deepEqual(states, accept ? ["in_progress","todo"] : ["done","done"]);
      }
      await drag(subtask, 2);
      await destination(2).getByText(subtask, {exact:true}).waitFor();
      await page.getByRole("button", { name: /Up one level/ }).click();
      await page.locator("dialog[open] .subboard-link").waitFor();
      await page.keyboard.press("Escape");
      await page.locator("dialog[open]").waitFor({state:"hidden"});
      await destination(1).getByText(title, {exact:true}).waitFor();
      await drag(title, 2);
      await destination(2).getByText(title, {exact:true}).waitFor();
      const history = await page.evaluate(async ({project,title}) => {
        const path = "/app/board/" + project;
        const cards = await (await fetch(path)).json();
        const parent = cards.find(c => c.Title === title);
        const [detail] = await (await fetch(path + "/" + parent.ID)).json();
        return detail.Activity;
      }, {project:deliveryProject,title});
      assert.equal(history.filter(line => line.includes("Owner ·") && line.includes(" · done")).length, 2);
    }
  }
  // Simulate the conflict response only. The real move follows cancellation.
  await page.route("**/app/board/edit", route => route.fulfill({
    status: 422, json: {Warnings:[route.request().postDataJSON().ID + ":defect:blocked:2"]},
  }),{times:1});
  const cancelled = page.waitForEvent("dialog").then(async dialog => {
    assert.match(dialog.message(), /blocked #2/);
    await dialog.dismiss();
  });
  await shipment.dragTo(destination(1),{targetPosition:{x:12,y:12}});
  await cancelled;
  await verifyLane(0);
  await shipment.dragTo(destination(1),{targetPosition:{x:12,y:12}});
  await verifyLane(1);
  await page.reload();
  await verifyLane(1);
  await shipment.dragTo(destination(2),{targetPosition:{x:12,y:12}});
  await verifyLane(2);
  page.once("dialog", async dialog => {
    assert.match(dialog.message(), /Reopen a completed task/);
    await dialog.accept();
  });
  await shipment.press("Alt+ArrowLeft");
  await verifyLane(1);
  await shipment.press("Alt+ArrowLeft");
  await verifyLane(0);
  await page.setViewportSize({width:390,height:844});
  const touch = await page.context().newCDPSession(page);
  await shipment.scrollIntoViewIfNeeded();
  const grip = await shipment.boundingBox();
  const sendTouch=(type,box)=>touch.send("Input.dispatchTouchEvent",{type,touchPoints:box?[{x:box.x+box.width/2,y:box.y+box.height/2}]:[]});
  await sendTouch("touchStart",grip);
  await sendTouch("touchMove",{...grip,x:grip.x-105});
  await sendTouch("touchEnd");
  await page.locator('.stages button[aria-pressed=true]').filter({hasText:"In progress"}).waitFor();
  await page.locator(".stages button").first().click();
  await verifyLane(0);
  await page.getByRole("button",{name:"Card menu "+shipmentKey,exact:true}).click();
  await page.locator(".card-sheet").getByText("Move",{exact:true}).click();
  await page.locator(".move-dialog select").first().selectOption("1");
  await page.locator(".move-dialog button.primary").click();
  await verifyLane(1);
  await touch.detach();
  await shipment.press("Alt+ArrowLeft");
  await verifyLane(0);
  await page.getByRole("button", { name: "Menu", exact: true }).click();
  await page.getByRole("button", { name: "Install WuMode Hub" }).click();
  await page.locator(".pop .steps").waitFor();
  assert.equal(
    await page
      .locator(".pop .steps")
      .evaluate((e) => getComputedStyle(e).paddingLeft),
    "12px",
  );
  async function accountLink() {
    await page.locator(".next-bottom").getByRole("button", { name: "More" }).click();
    const more = page.locator(".next-dialog[open]");
    await more.waitFor();
    assert.equal(await more.locator("a[href*='/classic/']").count(),0);
    return more.getByRole("link", { name: "Access management" });
  }
  await (await accountLink()).click();
  await page.getByText("Install WuMode Hub", { exact: true }).click();
  await page.getByText(/Chrome or Edge/).waitFor();
  assert.equal(
    await page
      .locator(".steps")
      .evaluate((e) => getComputedStyle(e).paddingLeft),
    "12px",
  );
  await (await accountLink()).click();
  await page.getByText("Open calendar").click();
  await (await accountLink()).waitFor();
  await page.keyboard.press("Escape");

  await page.waitForFunction(() => navigator.serviceWorker.controller);
  if (process.env.WUMODE_TEST_INSTALL === "1") {
    const client = await browser.newBrowserCDPSession();
    const manifestId = app;
    await client.send("PWA.install", {
      manifestId,
      installUrlOrBundleUrl: app,
    });
    try {
      const result = await client.send("PWA.getOsAppState", { manifestId });
      assert.ok(result);
      console.error("Desktop PWA installed");
    } finally {
      await client.send("PWA.uninstall", { manifestId });
      console.error("Desktop PWA removed");
    }
  }
  const cdp = await page.context().newCDPSession(page);
  const manifest = await cdp.send("Page.getAppManifest");
  assert.equal(manifest.errors.length, 0);
  assert.equal(JSON.parse(manifest.data).start_url, "/app/#home");
  assert.deepEqual(
    await page.evaluate(async () => {
      if (await caches.has("witchup-shell-v1")) throw new Error("Old workspace cache survived activation");
      const cache = await caches.open("wumode-shell-v2");
      return (await cache.keys())
        .map((req) => new URL(req.url).pathname)
        .sort();
    }),
    [
      "/app/",
      "/app/192.png",
      "/app/512.png",
      "/app/calendar.css",
      "/app/calendar.js",
      "/app/manifest.webmanifest",
      "/app/runtime.js",
    ],
  );
  assert.equal(
    await page.evaluate(
      async () =>
        (await fetch("/app/data", { method: "POST", body: "{}" })).status,
    ),
    403,
  );
  const button = (name) => page.getByRole("button", { name, exact: true });
  const {checkCreateRecovery}=await import("../../apps/web/test/calendar-create-receipts.browser.mjs");
  await checkCreateRecovery(page);
  await page.locator("button.primary").click();
  await page.getByLabel("Title").fill("Initial walk");
  let sent;
  await page.route("**/app/data", async route => {
    sent = route.request().postDataJSON();
    assert.ok(sent.RequestID);
    const response = await route.fetch();
    assert.equal(response.status(), 204);
    await route.abort();
  }, {times: 1});
  await button("Save").click();
  await page.getByText(/Save not confirmed/).first().waitFor();
  await page.reload();
  await button("Review draft").click();
  let releaseReplay;
  const replayGate = new Promise(resolve => { releaseReplay = resolve; });
  await page.route("**/app/data", async route => {
    const response = await route.fetch();
    await replayGate;
    await route.fulfill({response});
  }, {times: 1});
  const calendarReplay = page.waitForRequest(r => r.method() === "POST" && r.url().endsWith("/app/data"));
  await button("Save").click();
  assert.deepEqual((await calendarReplay).postDataJSON(), sent);
  await page.getByLabel("Title").fill("Walking");
  releaseReplay();
  await page.getByText(/New changes are unsaved/).waitFor();
  const update = page.waitForRequest(r => r.method() === "POST" && r.url().endsWith("/app/data"));
  await button("Save").click();
  assert.equal((await update).postDataJSON().Action, "edit");
  await page.getByText("Walking", {exact:true}).waitFor();
  assert.equal(await page.getByText("Initial walk", {exact:true}).count(), 0);
  await button("Review draft").waitFor({state:"detached"});
  await page.reload();
  await page.getByText("Walking", { exact: true }).click();
  await page.getByRole("dialog").getByRole("button", {name:"Edit",exact:true}).click();
  await page.getByLabel("Title").fill("Draft title");
  await page.context().setOffline(true);
  await page.getByText(/Offline ·/).waitFor();
  await button("Save").click();
  await page.getByText(/Unsynced draft/).waitFor();
  assert.ok(!new URLSearchParams(new URL(page.url()).hash.split("?")[1]).has("entry"));
  await page.reload();
  await page.getByText(/Hub unavailable. Reconnecting/).waitFor();
  await page.context().setOffline(false);

  await button("Review draft").waitFor();
  const other = await browser.newPage({
    locale: "en-GB",
    ignoreHTTPSErrors: true,
    viewport: { width: 1440, height: 920 },
  });
  other.setDefaultTimeout(6000);
  await other.goto(origin + "/owner/#access");
  await other.getByLabel("Owner password").fill(password);
  await other.getByRole("button", { name: "Sign in" }).click();
  await other.getByText("Open board").click();
  await other.getByText("Confirm shipment", { exact: true }).waitFor();
  await other.getByRole("link", { name: "Calendar", exact: true }).click();
  await other.getByText("Walking", { exact: true }).waitFor();
  await checkDrawer(other);
  await other.getByText("Walking", { exact: true }).click();
  await other.getByRole("dialog").getByRole("button", {name:"Edit",exact:true}).click();
  await other.getByLabel("Title").fill("Changed");
  await other.getByRole("button", { name: "Save", exact: true }).click();
  await other.getByText("Changed", { exact: true }).waitFor();
  await other.close();
  await button("Review draft").click();
  await button("Save").click();
  await page.getByText(/Changed on another device/).waitFor();
  await button("Close").click();
  await page.getByText(/Unsynced draft/).waitFor();
  await page.getByText("Changed", { exact: true }).waitFor();
  assert.ok(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  );
  const id = await page.evaluate(() => {
    const id = window.wumodeDrafts.current();
    sessionStorage.setItem("wumode-draft::" + id + ":project:edit:1", "pending");
    sessionStorage.setItem("wu-recent:" + id, "recent");
    sessionStorage.setItem("wumode-draft::other:project:create:2", "keep");
    localStorage.setItem("wumode-calendar:other", "keep");
    sessionStorage.setItem("unrelated", "keep");
    return id;
  });
  assert.ok(id);
  await (await accountLink()).click();
  const sibling = await page.context().newPage();
  await sibling.goto(origin + "/owner/");
  await sibling.getByText("Open board").waitFor();
  await sibling.evaluate(id => sessionStorage.setItem("wumode-draft::" + id + ":project:quick:", "draft"), id);
  assert.ok(await page.evaluate(async () => {
    const drafts = window.wumodeDrafts;
    return !(await drafts.hasDraft("absent"));
  }));
  await page.locator('.access-tabs [aria-controls="browsers"]').click();
  const signOut = async accept => {
    await button("Sign out").click();
    const prompt = page.locator("#session-confirm[open]");
    await prompt.waitFor();
    assert.match(await prompt.innerText(), /pending retries/);
    await prompt.locator(accept ? "[data-revoke]" : "[data-cancel]").click();
  };
  await signOut(false);
  assert.equal(await page.evaluate(id => sessionStorage.getItem("wumode-draft::" + id + ":project:edit:1"),id),"pending");
  assert.ok(await page.evaluate(id => localStorage.getItem("wumode-calendar:" + id),id));
  await signOut(true);
  await page.getByLabel("Owner password").waitFor();
  await sibling.getByLabel("Owner password").waitFor();
  assert.equal(await sibling.evaluate(id => sessionStorage.getItem("wumode-draft::" + id + ":project:quick:"),id),null);
  await sibling.close();
  assert.deepEqual(await page.evaluate(id => [
    sessionStorage.getItem("wumode-draft::" + id + ":project:edit:1"),
    sessionStorage.getItem("wu-recent:" + id),
    localStorage.getItem("wumode-calendar:" + id),
    sessionStorage.getItem("wumode-draft::other:project:create:2"),
    localStorage.getItem("wumode-calendar:other"),
    sessionStorage.getItem("unrelated"),
  ],id), [null,null,null,"keep","keep","keep"]);
  assert.equal(
    await page.evaluate(async () => (await fetch("/app/board")).status),
    401,
  );
  assert.equal(
    await page.evaluate(() => caches.has("wumode-shell-v2")),
    false,
  );
  await context.close();
}

async function responsiveBoard(page, app) {
  const route = "**/app/board/*";
  const rows = [
    "Prepare release notes",
    "Check migration evidence",
    "Confirm deployment",
    "Review browser behavior",
    "Reconcile changes",
    "Publish the project guide",
    "Test the calendar",
    "核对工作区权限",
    "Review execution history",
    "Verify the installation",
  ].map((Title, i) => ({
    ID: String(i),
    Title,
    Key: "TEST-" + (101 + i),
    State:
      i < 4 ? "todo" : i < 6 ? "in_progress" : i === 6 ? "blocked" : "done",
    Assignee: ["", "Codex", "Owner"][i % 3],
    Tags: i % 2 ? ["UI"] : [],
    Description: "",
    Parent: null,
    Attention: i === 4 ? "awaiting_human" : "",
    Reason:
      i === 4 ? "Evidence submitted" : i === 6 ? "Waiting for connection" : "",
  }));
  rows[6].Parent = rows[4].ID;
  await page.route(route, (r) => {
    const params = new URL(r.request().url()).searchParams;
    if (params.has("q")) {
      const term = params.get("q").toLowerCase();
      return r.fulfill({json:rows.filter(c => [c.Key,c.Title,c.Description]
        .join(" ").toLowerCase().includes(term)).map(c => c.ID)});
    }
    if (params.has("page")) {
      return r.fulfill({json:params.get("page").split(",").map(ID=>({ID,FileCount:0}))});
    }
    return r.fulfill({json:rows});
  });
  await page.goto(app + "#board");
  await page.reload();
  await page.locator(".queue-row").first().waitFor();
  await page.locator(".stages button").nth(1).click();
  await page.locator(".cards .card").filter({hasText:"Reconcile changes"})
    .getByText("Blocked subtask").waitFor();
  rows[6].Parent = null;
  rows[1].Parent=rows[0].ID;
  rows[2].Parent=rows[1].ID;
  rows[3].Parent=rows[2].ID;
  const path=page.locator(".project-path");
  for(const width of [1440,320]){
    await page.setViewportSize({width,height:844});
    await page.evaluate(()=>{const q=new URLSearchParams(location.hash.split("?")[1]);q.set("scope","2");history.replaceState(null,"","#board?"+q)});
    await page.reload();
    await path.getByText(rows[2].Title,{exact:true}).waitFor();
    assert.equal(await path.locator("[aria-current]").textContent(),rows[2].Title);
    await path.getByText(rows[0].Title,{exact:true}).click();
    await page.waitForURL(u=>new URLSearchParams(u.hash.split("?")[1]).get("scope")==="0");
    await path.locator("button").first().click();
    await page.waitForURL(u=>!new URLSearchParams(u.hash.split("?")[1]).has("scope"));
  }
  rows[1].Parent=rows[2].Parent=rows[3].Parent=null;
  await page.setViewportSize({width:390,height:844});
  await page.reload();
  await page.locator(".queue-row").first().waitFor();
  assert.equal(await page.locator(".queue-row").count(), 2);
  for (const width of [1440, 768, 320, 390]) {
    await page.setViewportSize({ width, height: width === 1440 ? 900 : 844 });
    assert.equal(
      await page
        .locator(".heading .primary")
        .evaluate((e) => getComputedStyle(e).backgroundColor),
      "rgb(97, 66, 184)",
    );
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
    assert.equal(
      await page.locator(".column:visible").count(),
      width <= 660 ? 1 : 3,
    );
    if (process.env.WUMODE_BOARD_SHOTS)
      await page.screenshot({
        path: process.env.WUMODE_BOARD_SHOTS + "/" + width + ".png",
      });
    const bottom = await page.locator(".cards .card").first().evaluate(e => e.getBoundingClientRect().bottom);
    const navigation = await page.locator(".next-bottom").boundingBox();
    const available = navigation?.y ?? page.viewportSize().height;
    assert.ok(bottom <= available, "First card should fit above navigation at width " + width + ", bottom " + bottom + ", available " + available);
  }
  await page
    .getByRole("button", {
      name: /TEST-101.*Prepare release notes.*Unassigned.*To do/,
    })
    .waitFor();
  assert.ok(
    await page.evaluate(() =>
      [...document.styleSheets].every((s) =>
        [...s.cssRules].every(
          (r) => !r.cssText.includes("@scope") && !r.cssText.includes(":has("),
        ),
      ),
    ),
  );
  await page.keyboard.press("/");
  await page.getByLabel("Search tickets").pressSequentially("TEST-101");
  assert.equal(await page.locator(".cards .card").count(), 1);
  await page.getByLabel("Search tickets").fill("No results 12345");
  await page.locator(".empty:visible").waitFor();
  await page.getByLabel("Search tickets").fill("");
  await page.getByLabel("All owners").selectOption({ label: "Codex" });
  assert.equal(await page.locator(".cards .card").count(), 3);
  await page.unroute(route);
  await page.route(route, (r) => r.fulfill({ status: 403 }));
  await page.getByRole("button", { name: "Refresh" }).click();
  await page.getByText("Access denied").waitFor();
  assert.equal(await page.locator(".attention-count").innerText(), "—");
  await page.unroute(route);
  const projects = await page.evaluate(
    async () => await (await fetch("/app/board")).json(),
  );
  await page.route("**/app/board", (r) =>
    r.fulfill({ json: projects.filter((p) => p.Name === "Second") }),
  );
  await page.getByRole("button", { name: "Refresh" }).click();
  await page.getByText(/Project archived or no longer visible/).waitFor();
  await page.waitForFunction(
    () =>
      document.querySelector(".project-picker h1 span")?.textContent === "Second",
  );
  await page.unroute("**/app/board");
  // Start a fresh document before restoring Home so the old board's
  // pending URL updates cannot overwrite the project selection.
  await page.goto("about:blank");
  const home = projects.find((p) => p.Name === "Home");
  await page.goto(app + "#board?project=" + home.ID);
  await page.getByText("Parent item", { exact: true }).waitFor();
}
