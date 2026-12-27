export function language() {
  let preferred="";
  try { preferred=localStorage.getItem("witchup-language") || "" } catch {}
  const locale=/^(zh|en)(-|$)/i.test(preferred)?preferred:navigator.language;
  return /^zh(-|$)/i.test(locale) ? "zh-CN" : "en-GB";
}
export const zh = language().startsWith("zh");
export const t = (en: string, cn: string) => (zh ? cn || en : en || cn);
