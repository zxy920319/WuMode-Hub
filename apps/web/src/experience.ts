// The path is tab-local. Both views use the same session and business routes.
export const classic = location.pathname === "/app/classic/";
export const modern = location.pathname === "/app/";
export function comparePath(hash: string) {
  // The original UI has no aggregate queue. Its equivalent is the inbox.
  if (modern && hash.startsWith("#pending")) hash = "#notifications";
  return (modern ? "/app/classic/" : "/app/") + hash;
}
export function overviewLink(id: string) {
  return "#board?" + new URLSearchParams({ project: id, overview: "1" });
}
