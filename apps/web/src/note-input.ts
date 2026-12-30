export function noteTitle(body:string, title:string) {
  if (title.trim()) return title;
  const line = body.split(/\r?\n/).find(row=>row.trim())?.trim() || "";
  return Array.from(line).slice(0,80).join("");
}

export function noteLimit(title:string,body:string,origin="") {
  if (Array.from(title).length>200) return "title";
  if (Array.from(body).length>16384) return "body";
  if (new TextEncoder().encode(origin).length>1024) return "origin";
  return "";
}
