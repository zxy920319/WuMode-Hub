import { useEffect, useRef, useState } from "react";
import { t } from "./pwa-language";
import { LocalDeck, type Copy } from "./waza-local";

export function useLocalDeck(workspace: string, offline: boolean) {
  const local = useRef<LocalDeck | undefined>(undefined);
  const code = useRef<HTMLInputElement>(null);
  const [paired, setPaired] = useState(false);
  const [busy, setBusy] = useState(false);
  const [note, setNote] = useState("");
  const [editing, setEditing] = useState(false);
  const generation = useRef(0);
  const last = useRef(0);

  function reset() {
    generation.current++;
    last.current++;
    local.current?.close();
    local.current = undefined;
    if (code.current) code.current.value = "";
    setPaired(false);
    setEditing(false);
    setBusy(false);
    setNote("");
  }
  useEffect(() => {
    reset();
    const token = generation.current;
    if (workspace) void LocalDeck.restore(workspace).then(deck => {
      if (deck && generation.current === token) {
        local.current = deck;
        setPaired(true);
      }
    }).catch(() => {});
    return reset;
  }, [workspace]);

  async function connect() {
    const token = ++generation.current;
    const value = code.current?.value ?? "";
    if (code.current) code.current.value = "";
    setNote("");
    setBusy(true);
    try {
      const deck = await LocalDeck.connect(value, workspace);
      if (generation.current !== token) {
        deck.close();
        return;
      }
      await deck.remember();
      if (generation.current !== token) { deck.close(); return; }
      local.current = deck;
      setEditing(false);
      setPaired(true);
      setNote(
        t(
          "Paired on this PC until disconnected.",
          "已配对，本机持续使用，直到主动断开。",
        ),
      );
    } catch {
      if (generation.current === token)
        setNote(
          t(
            "Pairing failed. Check Deck and use a new code.",
            "配对失败，请检查本机 Deck 并使用新配对码。",
          ),
        );
    } finally {
      if (generation.current === token) setBusy(false);
    }
  }
  function copied(item: Copy) {
    const deck = local.current;
    const serial = ++last.current;
    const fallback = t(
      "Copied. Local registration unavailable. Paste the original prompt to keep exact matching.",
      "已复制，未登记到本机。请保留完整正文，可换行追加。",
    );
    if (!deck || deck.workspace !== workspace || offline) {
      setNote(fallback);
      return;
    }
    setNote("");
    void deck.copied(item).then(
      () => {
        if (serial === last.current)
          setNote(
            item.kind === "clear"
              ? t(
                  "Copied. Previous selection cleared.",
                  "已复制，已清除上一条候选。",
                )
              : t("Copied and registered on this PC.", "已复制并登记到本机。"),
          );
      },
      () => {
        if (serial === last.current) {
          setNote(fallback);
        }
      },
    );
  }
  const control = (
    <div className="waza-pairing">
      {paired ? (
        <button onClick={() => {
          void local.current?.forget().then(reset).catch(() => setNote(t("Could not remove pairing.", "未能移除配对。")));
        }}>{t("Disconnect Deck", "断开本机 Deck")}</button>
      ) : editing ? (
        <>
          <label>
            {t("One-time code from Deck on this PC", "本机 Deck 一次性配对码")}
            <input
              ref={code}
              type="password"
              maxLength={100}
              disabled={busy}
              autoComplete="off"
              spellCheck={false}
            />
          </label>
          <button disabled={busy} onClick={connect}>
            {busy ? t("Pairing…", "配对中…") : t("Pair", "配对")}
          </button>
          <button onClick={reset}>{t("Cancel", "取消")}</button>
        </>
      ) : (
        <button
          disabled={!workspace || offline}
          onClick={() => {
            setEditing(true);
            setNote("");
          }}
        >
          {t("Pair local Deck", "配对本机 Deck")}
        </button>
      )}
      <small role="status">{note}</small>
    </div>
  );
  return { control, copied };
}
