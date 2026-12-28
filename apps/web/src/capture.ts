type Capture = { ID: string; Project: string; Title: string };

// A committed capture already carries its key. A missing or ambiguous receipt
// only authorizes a read of the original ticket, never a new write.
export async function savedCapture(
  { ID, Project, Title }: Capture, logout: () => void, response?: Response,
) {
  if (response?.status === 204) {
    const current = response.headers.get("WuMode-Ticket-Key");
    const legacy = response.headers.get("Witchup-Ticket-Key");
    const Key = current || legacy;
    if (Key && /^[A-Z][A-Z0-9]{1,15}-[0-9]{3,}$/.test(Key) &&
        (current === null || legacy === null || current === legacy)) return { ID, Key };
  }
  const read = await fetch("/app/board/" + encodeURIComponent(Project) + "/" + encodeURIComponent(ID),
    { cache: "no-store", redirect: "error" });
  if (read.status === 401) logout();
  if (!read.ok) throw Error([401, 403].includes(read.status) ? "denied" : String(read.status));
  const rows = await read.json();
  if (!Array.isArray(rows) || rows.length > 1 || (rows.length && rows[0]?.ID !== ID)) throw Error("invalid receipt");
  if (!rows.length) return;
  if (rows[0].Title !== Title) throw Error("changed");
  return { ID, Key: rows[0].Key as string };
}
