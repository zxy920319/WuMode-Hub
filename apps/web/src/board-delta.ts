import type { Card } from "./board-client";

// A ticket version is only a cursor for this ticket. An absent result
// requests the ordinary authorized snapshot, including after a version gap.
export function applyDue(cards: Card[], project: string, event: string) {
  const match = /^due:([0-9a-f-]{36}):([0-9a-f-]{36}):([1-9]\d*):(\d{4}-\d{2}-\d{2}|)$/.exec(event);
  if (!match) return;
  const [, target, id, revision, Due] = match;
  if (target !== project) return cards;
  const Version = Number(revision);
  const card = cards.find(c => c.ID === id);
  if (!card || !Number.isSafeInteger(Version)) return;
  if (card.Version === Version && (card.Due || "") === Due) return cards;
  if (card.Version + 1 !== Version || !["todo", "backlog"].includes(card.State) || card.ClosedAsIs) return;
  return cards.map(c => c === card ? { ...c, Version, Due } : c);
}
