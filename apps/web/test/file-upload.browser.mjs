import assert from "node:assert/strict";

export async function checkUploads(page, drop, ticket) {
  const requests = [], versions = [];
  let unavailable = false;
  const path = "**/app/board/files";
  const handle = r => {
    const body = r.request().postDataJSON();
    const {kind,object_id:file_id,task} = body;
    if(unavailable && kind==="list" && file_id)return r.fulfill({status:503,json:{code:"volume_unavailable"}});
    if(kind==="list"&&task.name==="unavailable")return r.fulfill({status:503,json:{code:"volume_unavailable"}});
    if(kind==="list"&&task.name==="page"&&!body.offset)return r.fulfill({json:{context:Array.from({length:50},(_,i)=>({
      file_id:crypto.randomUUID(),version_id:crypto.randomUUID(),name:"file-"+i,mime:"text/plain",bytes:1,refs:[]
    }))}});
    if (kind === "list") return r.fulfill({json:{context:versions.filter(v=>!file_id || v.file_id===file_id)}});
    if (kind !== "put") return r.fallback();
    requests.push(body);
    if(unavailable && task.name==="retry.txt")return r.fulfill({status:503,json:{code:"volume_unavailable"}});
    if (task.name==="offline.txt" && requests.filter(x=>x.task.name===task.name).length===1) return r.abort();
    const {name,version_id} = task;
    versions.push({file_id,version_id,name,current_version:version_id,mime:"text/plain",bytes:1,refs:[]});
    if (name==="lost.txt") return r.abort();
    return r.fulfill({json:{context:{file_id,version_id}}});
  };
  await page.route(path,handle);
  const shelf=drop.locator("xpath=ancestor::details[1]");
  const results=shelf.locator(".upload-results");
  const search=shelf.getByLabel("搜索文件");
  await search.fill("unavailable");
  await shelf.getByRole("alert").waitFor();
  assert.equal(await shelf.getByText(/尚未添加附件/).count(),0);
  await search.fill("missing");
  await shelf.getByText("清除文件筛选").click();
  await shelf.getByText(/尚未添加附件/).waitFor();
  await search.fill("page");
  await shelf.getByText("下一页",{exact:true}).click();
  await shelf.getByText("当前页没有文件。").waitFor();
  await shelf.getByText("返回首页文件").click();
  await shelf.getByText("下一页",{exact:true}).waitFor();
  await search.fill("");
  await shelf.getByText(/尚未添加附件/).waitFor();
  const file=name=>({name,mimeType:"text/plain",buffer:Buffer.from(name)});
  await drop.locator("input").setInputFiles([file("one.txt"),file("two.txt")]);
  await results.getByText(/成功 2 · 失败 0/).waitFor();
  assert.deepEqual(requests.map(x=>x.task.name),["one.txt","two.txt"]);
  assert(requests.every(x=>x.task.target===ticket));
  for (const action of ["paste","drop"]) {
    await drop.evaluate((el,action)=>{
      const data=new DataTransfer();
      data.items.add(new File(["a"],action+"-a.txt"));
      if(action==="drop")data.items.add(new File([new Uint8Array(8388609)],"large.bin"));
      data.items.add(new File(["b"],action+"-b.txt"));
      el.dispatchEvent(action==="paste"?new ClipboardEvent("paste",{bubbles:true,clipboardData:data}):
        new DragEvent("drop",{bubbles:true,dataTransfer:data}));
    },action);
    await results.getByText(action+"-b.txt · 已上传").waitFor();
    assert.deepEqual(requests.slice(-2).map(x=>x.task.name),[action+"-a.txt",action+"-b.txt"]);
  }
  await results.getByText(/成功 2 · 失败 1/).waitFor();
  assert.equal(requests.length,6);
  assert.equal(new Set(requests.map(x=>x.request_id)).size,6);
  await drop.locator("input").setInputFiles([file("lost.txt"),file("offline.txt"),file("ok.txt")]);
  await results.getByText(/成功 1 · 失败 0 · 待核对 2/).waitFor();
  const result=name=>results.locator("li").filter({hasText:name});
  await result("lost.txt").getByText("核对结果").click();
  await result("lost.txt").getByText(/已上传/).waitFor();
  await result("offline.txt").getByText("核对结果").click();
  await result("offline.txt").getByText("重试").click();
  await results.getByText(/成功 3 · 失败 0 · 待核对 0/).waitFor();
  assert.equal(requests.length,10);
  assert.deepEqual(requests[9],requests[7]);
  const first=shelf.locator("section").filter({hasText:"one.txt"}).first();
  await first.locator('input[type="file"]').setInputFiles(file("one-v2.txt"));
  await results.getByText("one-v2.txt · 已上传").waitFor();
  assert.equal(requests.at(-1).object_id,requests[0].object_id);
  assert.equal(requests.at(-1).task.base_version,requests[0].task.version_id);
  assert.notEqual(requests.at(-1).task.version_id,requests[0].task.version_id);
  unavailable=true;
  const before=requests.length;
  await drop.locator("input").setInputFiles([file("saved.txt"),file("retry.txt"),file("lost.txt")]);
  await results.getByText(/共 3 份 · 成功 1 · 失败 0 · 待核对 2/).waitFor();
  await results.getByText(/文件存储暂不可用，上传未确认/).waitFor();
  await results.getByText("检查存储").click();
  await results.getByText(/检查服务器文件目录/).waitFor();
  const retry=result("retry.txt");
  assert.ok(await retry.locator("code").isHidden());
  await retry.getByText("技术详情").click();
  await retry.getByText("volume_unavailable").waitFor();
  await retry.getByText("核对结果").click();
  await retry.getByText("核对结果").waitFor();
  assert.equal(await results.getByRole("button",{name:"重试",exact:true}).count(),0);
  assert.equal(requests.length,before+3);
  assert.match(await page.locator("dialog[open] #reader-overview").last().textContent(),/上传失败时保留的任务正文/);
  unavailable=false;
  await results.getByText("核对全部待确认文件").click();
  await result("lost.txt").getByText(/已上传/).waitFor();
  await retry.getByText("重试").click();
  await results.getByText(/成功 3 · 失败 0 · 待核对 0/).waitFor();
  assert.equal(requests.length,before+4);
  assert.deepEqual(requests.at(-1),requests[before+1]);
  assert.equal(await results.getByText("检查存储").count(),0);
  await page.unroute(path,handle);
}
