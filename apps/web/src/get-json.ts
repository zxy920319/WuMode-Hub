// Keep the raw status available for reads that handle session expiry or denial.
export function getResponse(path: string, signal?: AbortSignal) {
  return fetch(path, { cache: "no-store", redirect: "error", signal });
}

export async function getJSON<T>(path: string, signal?: AbortSignal): Promise<T> {
  const response = await getResponse(path, signal);
  if (!response.ok) throw Error();
  return response.json();
}

// Return the effect cleanup. A response can finish parsing after cancellation.
export function loadJSON<T>(path: string, apply: (data: T) => void, fail: () => void) {
  const controller = new AbortController();
  const { signal } = controller;
  getJSON<T>(path, signal)
    .then(data => { if (!signal.aborted) apply(data); })
    .catch(() => { if (!signal.aborted) fail(); });
  return () => controller.abort();
}
