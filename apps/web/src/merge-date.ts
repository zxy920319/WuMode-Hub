// Change history uses the repository's London business date.
export function mergeDate(iso:string|null, chinese:boolean) {
  return iso ? new Date(iso).toLocaleDateString(chinese?"zh-CN":"en-GB",{timeZone:"Europe/London"}) : "";
}
