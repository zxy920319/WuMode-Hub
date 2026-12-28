export function boardRoute(
  project: string,
  filters: Record<string, string | boolean | undefined>,
) {
  const params = new URLSearchParams({ project });
  for (const [key, value] of Object.entries(filters))
    if (value) params.set(key, value === true ? "1" : value);
  return "#board?" + params;
}

export function overviewLink(id: string) {
  return boardRoute(id, { overview: true });
}
