export const states = ["running", "waiting", "idle", "ended", "error", "unknown"] as const;
type Counts = Record<(typeof states)[number], number>;
export type ActivitySummary = { as_of: string; total: number; counts: Counts };

export function summary(page: any, project?: string, limit = 5, offset = 0): ActivitySummary {
  const counts = {} as Counts;
  let total = 0;
  for (const state of states) {
    const n = page.counts[state] ?? 0;
    if (!Number.isSafeInteger(n) || n < 0) throw Error("invalid count");
    counts[state] = n;
    total += n;
  }
  if (!Number.isFinite(Date.parse(page.as_of)) || total !== page.total ||
      page.items.length !== Math.min(Math.max(0, total - offset), limit) ||
      (project && page.items.some((item: any) => !item.bindings.length ||
        item.bindings.some((binding: any) => binding.project_id !== project)))) {
    throw Error("invalid activity page");
  }
  return { as_of: page.as_of, total, counts };
}

// Standalone small displays use the owner gateway. A cursor is only a wakeup,
// never a grant or an ordered event. The Hub projects generations + sequences.
export async function* activityFeed(
  project: string | undefined, signal: AbortSignal, read = fetch,
): AsyncGenerator<ActivitySummary | null> {
  const query = new URLSearchParams({ limit: "5" });
  if (project !== undefined) {
    if (!project) throw Error("empty project");
    query.set("project_id", project);
  }
  let cursor = "", deadline = 0, latest = -Infinity, retry = 500;
  while (!signal.aborted) {
    let denied = false;
    const get = async (path: string, token = "") => {
      const res = await read(path, {
        signal: AbortSignal.any([signal, AbortSignal.timeout(6000)]),
        cache: "no-store", mode: "same-origin", redirect: "error",
        headers: token ? { "X-Messenger-Cursor": token } : {},
      });
      denied = res.status === 401 || res.status === 403;
      if (!res.ok) throw Error("unavailable");
      return res.json();
    };
    try {
      // Read the cursor before the first snapshot to close the subscribe race.
      // Skip long polling when the display must expire during the next wait.
      if (cursor && deadline - performance.now() < 4000) {
        await pause(deadline - performance.now(), signal);
      } else {
        const { board, notices } = await get("/app/messenger/changes", cursor);
        if (![board, notices].every(v => typeof v === "string" && /^[0-9a-f]{32}$/.test(v)))
          throw Error("invalid cursor");
        const changed = board !== cursor.slice(0, 32);
        cursor = board + notices;
        if (!changed && performance.now() < deadline) continue;
      }
      if (signal.aborted) return;
      const start = performance.now();
      const page = await get("/app/board/activity?" + query);
      const value = summary(page, project);
      const version = Date.parse(value.as_of);
      const ttl = page.valid_until ? Date.parse(page.valid_until) - version : 30000;
      if (version < latest || !(ttl > 0)) throw Error("stale snapshot");
      latest = version;
      deadline = start + Math.min(ttl, 30000);
      retry = 500;
      if (!signal.aborted) yield performance.now() < deadline ? value : null;
    } catch {
      if (signal.aborted) return;
      cursor = "";
      yield null;
      if (denied) return;
      await pause(retry, signal);
      retry = Math.min(15000, retry * 2);
    }
  }
}

function pause(ms: number, signal: AbortSignal) {
  return new Promise<void>(resolve => {
    const timer = setTimeout(finish, Math.max(0, ms));
    function finish() {
      clearTimeout(timer);
      signal.removeEventListener("abort", finish);
      resolve();
    }
    signal.addEventListener("abort", finish, { once: true });
    if (signal.aborted) finish();
  });
}
