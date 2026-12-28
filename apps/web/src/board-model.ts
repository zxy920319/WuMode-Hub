import type { Card } from "./board-client";

export const stages = ["todo", "in_progress", "done"] as const;
export function unfinishedParents<T, P>(
  cards: T[],
  state: (card: T) => string,
  parent: (card: T) => P,
) {
  return new Set(
    cards
      .filter((card) => !["done", "cancelled"].includes(state(card)))
      .map(parent),
  );
}

export function childIndex<T extends {Parent:string|null}>(cards:T[]) {
  const children = new Map<string,T[]>();
  for (const card of cards) {
    const parent = card.Parent || "";
    const siblings=children.get(parent) ?? [];
    siblings.push(card);
    children.set(parent,siblings);
  }
  return children;
}

export function cardTrail(byID: Map<string, Card>, id?: string | null) {
  const path = new Set<Card>();
  for (let c = byID.get(id || ""); c && !path.has(c); c = byID.get(c.Parent || ""))
    path.add(c);
  return [...path].reverse();
}

export function scopedCards(
  cards: Card[], byID: Map<string, Card>, children: Map<string, Card[]>,
  scope: string, trail: Card[], history: boolean, aggregate: boolean,
) {
  const allowed = (c: Card) => history || (!c.Archived && c.State !== "cancelled");
  // A known parent above the top of a truncated trail means a cycle.
  if ((trail[0]?.Parent && byID.has(trail[0].Parent)) || !trail.every(allowed)) return [];
  const level = children.get(scope) ?? [];
  if (!aggregate) return level.filter(allowed);
  if (scope && !trail.length) return [];

  // Orphans are visible in the global aggregate. Cycles have no reachable root.
  const queue = scope ? [...level] : cards.filter(c => !c.Parent || !byID.has(c.Parent));
  const included = new Set<Card>();
  for (const c of queue) {
    if (!allowed(c) || included.has(c)) continue;
    included.add(c);
    for (const child of children.get(c.ID) ?? []) queue.push(child);
  }
  return cards.filter(c => included.has(c));
}

export function labelIndex<T extends { Name: string }>(labels: T[], cards: Card[]) {
  const index = new Map<string, { label?: T; cards: Card[] }>();
  for (const label of labels)
    if (!index.has(label.Name)) index.set(label.Name, { label, cards: [] });
  for (const card of cards) {
    for (const tag of new Set(card.Tags)) {
      if (!index.has(tag)) index.set(tag, { cards: [] });
      index.get(tag)!.cards.push(card);
    }
  }
  return index;
}

export function groupSnapshot<T extends { ID: string; Parent: string | null; Version: number; State: string }>(
  cards: T[], root: string,
) {
  const children = childIndex(cards);
  const versions: Record<string, number> = {};
  const queue = [root];
  let pending = 0;
  for (const id of queue) {
    for (const child of children.get(id) ?? []) {
      if (child.ID === root || Object.hasOwn(versions, child.ID)) continue;
      versions[child.ID] = child.Version;
      queue.push(child.ID);
      if (!["done", "cancelled"].includes(child.State)) pending++;
    }
  }
  return { versions, pending };
}
