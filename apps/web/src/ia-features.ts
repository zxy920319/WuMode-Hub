// Per-browser rollback, applied on reload so an active editor is never replaced.
export function enabled(feature: "memory" | "projects" | "history" | "quickNote" | "recent" | "previews" | "search") {
  try { return localStorage.getItem("wumode.ia." + feature) !== "off"; }
  catch { return true; }
}
