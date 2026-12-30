export function noteTitle(body:string, title:string) {
  if (title.trim()) return title;
  const start=body.search(/\S/);
  if(start<0)return "";
  // At most two UTF-16 code units per code point. Never scan a long line twice.
  const line=body.slice(start,start+160).split(/\r?\n/,1)[0].trimEnd();
  return Array.from(line).slice(0,80).join("");
}

export function noteLimit(title:string,body:string,origin="") {
  if (title.length>200 && Array.from(title).length>200) return "title";
  if (body.length>16384 && Array.from(body).length>16384) return "body";
  if (origin && new TextEncoder().encode(origin).length>1024) return "origin";
  return "";
}
