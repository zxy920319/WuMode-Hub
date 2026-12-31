// The page never receives a window handle or playback capability.
// A one-time secret is issued on this PC. Only the non-extractable CryptoKey is stored, scoped by origin and workspace.
export const endpoint = "http://127.0.0.1:27431/v1/waza/copy";
const uuid = /^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/;
const encoder = new TextEncoder();
const encode = (data: Uint8Array) => btoa(String.fromCharCode(...data));
export type Copy =
  { kind: "copy"; id: string; version: number } | { kind: "clear" };
type Action = Copy | { kind: "pair" };
export class LocalDeck {
  private sequence = 0;
  private persisted = false;

  // Serialize sequence reservations across tabs before sending. A dropped
  // request leaves a gap, never a repeated sequence number.
  private static async record(workspace: string, operation: "read"|"save"|"forget"|"next", deck?: LocalDeck) {
    const db = await new Promise<IDBDatabase>((resolve, reject) => {
      const open = indexedDB.open("wumode-waza", 1);
      open.onupgradeneeded = () => open.result.createObjectStore("pair");
      open.onsuccess = () => resolve(open.result);
      open.onerror = () => reject(open.error);
    });
    try {
      return await new Promise<LocalDeck | undefined>((resolve, reject) => {
        const tx = db.transaction("pair", "readwrite");
        const store = tx.objectStore("pair");
        const get = store.get(workspace);
        let result: LocalDeck | undefined;
        tx.oncomplete = () => resolve(result);
        tx.onabort = () => reject(Error("pair"));
        get.onsuccess = () => {
          const data = get.result;
          if (operation === "save" && deck && !deck.controller.signal.aborted) {
            store.put({pair: deck.pair, key: deck.key, seq: deck.sequence}, workspace);
          } else if (operation === "forget") {
            if (data?.pair === deck?.pair) store.delete(workspace);
          } else if (operation === "next") {
            if (!deck || data?.pair !== deck.pair) return tx.abort();
            store.put({...data, seq: ++data.seq}, workspace);
            result = new LocalDeck(data.pair, data.key, workspace);
            result.sequence = data.seq;
          } else if (data) {
            result = new LocalDeck(data.pair, data.key, workspace);
            result.persisted = true;
          }
        };
      });
    } finally { db.close(); }
  }
  static restore(workspace: string) {
    return LocalDeck.record(workspace, "read");
  }
  async remember() {
    await LocalDeck.record(this.workspace, "save", this);
    this.persisted = true;
  }
  async forget() {
    this.close();
    await LocalDeck.record(this.workspace, "forget", this);
  }
  private readonly controller = new AbortController();
  private readonly pair: string;
  private readonly key: CryptoKey;
  readonly workspace: string;
  private constructor(pair: string, key: CryptoKey, workspace: string) {
    this.pair = pair;
    this.key = key;
    this.workspace = workspace;
  }

  static async connect(code: string, workspace: string) {
    const [prefix, pair, raw, ...rest] = code.trim().split(".");
    if (
      !isSecureContext ||
      location.protocol !== "https:" ||
      !uuid.test(workspace) ||
      prefix !== "waza1" ||
      !uuid.test(pair) ||
      !/^[a-zA-Z0-9_-]{43}$/.test(raw ?? "") ||
      rest.length
    )
      throw Error("pair");
    const bytes = Uint8Array.from(
      atob(raw.replaceAll("-", "+").replaceAll("_", "/") + "="),
      (c) => c.charCodeAt(0),
    );
    const key = await crypto.subtle.importKey("raw", bytes, "AES-GCM", false, [
      "encrypt",
      "decrypt",
    ]);
    const deck = new LocalDeck(pair, key, workspace);
    await deck.send({ kind: "pair" });
    return deck;
  }
  close() {
    this.controller.abort();
  }
  copied(item: Copy) {
    return this.send(item);
  }

  private async send(item: Action) {
    const at = Date.now();
    const pairing = item.kind === "pair";
    if (
      this.controller.signal.aborted ||
      (item.kind === "copy" &&
        (!uuid.test(item.id) ||
          !Number.isSafeInteger(item.version) ||
          item.version < 1))
    )
      throw Error("inactive");
    const seq = this.persisted ? (await LocalDeck.record(this.workspace, "next", this))!.sequence : ++this.sequence,
      nonce = crypto.randomUUID();
    const origin = location.origin,
      workspace_id = this.workspace;
    const fields =
      item.kind === "copy"
        ? { kind: item.kind, id: item.id, version: item.version }
        : { kind: item.kind };
    const message = { ...fields, origin, workspace_id, nonce, seq, at };
    const iv = crypto.getRandomValues(new Uint8Array(12));
    const aad = (direction: string) =>
      encoder.encode("waza1/" + this.pair + "/" + direction);
    const data = await crypto.subtle.encrypt(
      { name: "AES-GCM", iv, additionalData: aad("request") },
      this.key,
      encoder.encode(JSON.stringify(message)),
    );
    const signal = AbortSignal.any([
      this.controller.signal,
      AbortSignal.timeout(pairing ? 10000 : 1250),
    ]);
    const response = await fetch(endpoint, {
      method: "POST",
      mode: "cors",
      cache: "no-store",
      credentials: "omit",
      referrerPolicy: "no-referrer",
      redirect: "error",
      signal,
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        pair: this.pair,
        iv: encode(iv),
        data: encode(new Uint8Array(data)),
      }),
    });
    if (!response.ok || !response.body) throw Error("offline");
    const reader = response.body.getReader();
    let raw = "";
    try {
      for (;;) {
        const { done, value } = await reader.read();
        if (done) break;
        if (raw.length + value.length > 2048) throw Error("receipt");
        raw += String.fromCharCode(...value);
      }
    } finally {
      void reader.cancel().catch(() => {});
    }
    const result = JSON.parse(raw);
    const decode = (s: string) =>
      Uint8Array.from(atob(s), (c) => c.charCodeAt(0));
    const replyIV = decode(result.iv);
    if (replyIV.length !== 12 || result.pair !== this.pair)
      throw Error("receipt");
    const plain = await crypto.subtle.decrypt(
      { name: "AES-GCM", iv: replyIV, additionalData: aad("receipt") },
      this.key,
      decode(result.data),
    );
    const ack = JSON.parse(new TextDecoder().decode(plain));
    if (
      signal.aborted ||
      ack.ok !== true ||
      ack.origin !== origin ||
      ack.workspace_id !== workspace_id ||
      ack.seq !== seq ||
      ack.nonce !== nonce ||
      ack.persistent !== true
    )
      throw Error("receipt");
  }
}
