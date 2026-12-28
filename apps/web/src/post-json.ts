// Retried commands carry their original serialized payload. Each caller
// decides how to handle its own receipt, conflict or denial.
export function postJSON(path: string, csrf: string, data: object | string, signal?: AbortSignal) {
  return fetch(path, {
    method: "POST",
    cache: "no-store",
    redirect: "error",
    headers: { "Content-Type": "application/json", "X-CSRF-Token": csrf },
    body: typeof data === "string" ? data : JSON.stringify(data),
    signal,
  });
}
