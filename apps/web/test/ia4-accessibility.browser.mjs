import assert from "node:assert/strict";

export async function check(page,projects,rows){
  const task=rows[0][0];
  Object.assign(task,{Editable:true,Version:3,State:"todo",Key:"AC-123456789012345",
    Title:"确认项目的长标题".repeat(7)+" /source/"+ "WorkspaceTemplate".repeat(5),
    Description:"正文对比度 · Body contrast"});
  const board="https://fixture.invalid/app/#board?project="+projects[0].ID;
  let submits=0;
  await page.route("**/app/board/edit",r=>{submits++;return r.fulfill({status:403})});
  const reader=page.locator("dialog.task-reader[open]");
  const dialog=page.locator("dialog.detail[open]");
  const card=page.locator(".cards [data-card]").first();
  const press=key=>page.keyboard.press(key);
  const enter=async item=>{await item.focus();await press("Enter")};
  const fits=async label=>assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1),label);
  const widthList=[1440,1366,1280,1060,820,768,641,640,390,320];
  await page.goto(board);
  await card.waitFor();
  await card.focus();
  for(const width of widthList){
    await page.setViewportSize({width,height:width===1366?768:844});
    await fits("board "+width);
    await card.waitFor();
    assert.ok(await card.evaluate(e=>document.activeElement===e),String(width));
    await press("Enter");
    await reader.waitFor();
    await fits("reader "+width);
    assert.ok(await reader.evaluate(e=>e.scrollWidth<=e.clientWidth+1),"reader content "+width);
    const edit=reader.getByRole("button",{name:"编辑任务",exact:true});
    await edit.waitFor();
    if(width<=390){
      const size=await edit.boundingBox();
      console.log("D4-04 edit",width,size.width,size.height);
      assert.ok(size.width>=44&&size.height>=44);
    }
    await press("Escape");
    await page.waitForURL(u=>!u.hash.includes("ticket="));
    await page.waitForFunction(()=>document.activeElement?.hasAttribute("data-card"));
    console.log("D4-03 board and dialog",width);
  }
  await page.setViewportSize({width:1366,height:768});
  const menu=page.locator('.project-board button[aria-label="菜单"]');
  await enter(menu);
  await page.locator("#project-menu").waitFor();
  await press("Escape");
  await page.locator("#project-menu").waitFor({state:"hidden"});
  await page.waitForFunction(()=>document.activeElement?.getAttribute("aria-label")==="菜单");
  for(const english of [false,true]){
    if(english){
      await page.evaluate(()=>localStorage.setItem("witchup-language","en"));
      await page.reload();
      // Equivalent CSS viewport of 1440 × 900 at 200% page zoom.
      const cdp=await page.context().newCDPSession(page);
      await cdp.send("Emulation.setDeviceMetricsOverride",{width:720,height:450,deviceScaleFactor:2,mobile:false});
      assert.deepEqual(await page.evaluate(()=>[innerWidth,innerHeight,devicePixelRatio]),[720,450,2]);
    }
    await page.locator(".next-find").focus();
    await press("Control+k");
    const finder=page.locator(".next-finder input");
    await finder.fill(task.Key);
    await page.locator("#finder-results [role=option]").first().waitFor();
    await fits("search");
    await press("Enter");
    await reader.waitFor();
    const edit=reader.getByRole("button",{name:english?"Edit task":"编辑任务",exact:true});
    await enter(edit);
    const form=dialog.locator(".edit-ticket");
    const input=form.getByLabel(english?"Task title":"任务标题");
    await input.waitFor();
    assert.equal(await input.inputValue(),task.Title+(english?"X":""));
    for(const key of ["Tab","Tab","Shift+Tab","Shift+Tab","Shift+Tab"]){
      await press(key);
      assert.ok(await dialog.evaluate(e=>e.contains(document.activeElement)));
    }
    const save=form.getByRole("button",{name:english?"Save changes":"保存修改",exact:true});
    const contrast=await save.evaluate(e=>{
      const rgb=c=>c.match(/[\d.]+/g).slice(0,3).map(Number);
      const lum=c=>rgb(c).reduce((s,v,i)=>{
        const x=v/255;
        return s+[.2126,.7152,.0722][i]*(x<=.04045?x/12.92:((x+.055)/1.055)**2.4);
      },0);
      const style=getComputedStyle(e);
      const [a,b]=[lum(style.color),lum(style.backgroundColor)].sort((a,b)=>a-b);
      return (b+.05)/(a+.05);
    });
    console.log("D4-02 submit contrast",contrast);
    assert.ok(contrast>=4.5);
    await input.fill(task.Title+(english?"Y":"X"));
    await save.focus();
    await fits("editor");
    await save.scrollIntoViewIfNeeded();
    assert.ok(await save.evaluate(e=>document.activeElement===e));
    assert.ok(await save.evaluate(e=>{
      const b=e.getBoundingClientRect();
      return e.contains(document.elementFromPoint(b.x+b.width/2,b.y+b.height/2));
    }));
    await press("Enter");
    const alert=form.getByRole("alert");
    await alert.waitFor();
    assert.equal(await alert.count(),1);
    assert.ok((await alert.ariaSnapshot()).includes("alert"));
    await fits("error");
    await press("Escape");
    await dialog.waitFor({state:"hidden"});
    await page.waitForURL(u=>!u.hash.includes("ticket="));
    console.log("D4-01 N23 keyboard and error",english?"en":"zh");
  }
  assert.equal(submits,2);
}
