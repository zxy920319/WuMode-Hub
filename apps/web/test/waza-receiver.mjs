// In-memory WI-278 interoperability fixture. No socket, files, prompt or playback.
import { randomBytes, randomUUID, webcrypto } from "node:crypto";

export const endpoint = "http://127.0.0.1:49371/v1/waza/copy";
export const workspace = "aaaa1111-1111-4111-8111-111111111111";
export const origin = "https://fixture.invalid";
export async function receiver(now = Date.now) {
  const pair = randomUUID(),
    secret = randomBytes(32);
  const key = await webcrypto.subtle.importKey(
    "raw",
    secret,
    "AES-GCM",
    false,
    ["encrypt", "decrypt"],
  );
  const aad = (side) => Buffer.from("waza1/" + pair + "/" + side);
  const issued = now(),
    expires = issued + 600000;
  const seen = new Set(),
    events = [];
  let seq = 0;
  async function accept(from, packet) {
    if (from !== origin || packet.pair !== pair) throw Error("scope");
    const plain = await webcrypto.subtle.decrypt(
      {
        name: "AES-GCM",
        iv: Buffer.from(packet.iv, "base64"),
        additionalData: aad("request"),
      },
      key,
      Buffer.from(packet.data, "base64"),
    );
    const msg = JSON.parse(Buffer.from(plain).toString());
    const fields = ["kind", "nonce", "at", "origin", "seq", "workspace_id"];
    if (msg.kind === "copy") fields.push("id", "version");
    const uuid = /^[a-f0-9]{8}-(?:[a-f0-9]{4}-){3}[a-f0-9]{12}$/;
    if (
      msg.origin !== from ||
      msg.workspace_id !== workspace ||
      !Number.isSafeInteger(msg.at) ||
      Math.abs(now() - msg.at) > 5000 ||
      now() >= expires ||
      !uuid.test(msg.nonce) ||
      !Number.isSafeInteger(msg.seq) ||
      msg.seq <= seq ||
      seen.has(msg.nonce) ||
      Object.keys(msg).sort().join() !== fields.sort().join() ||
      (seq === 0
        ? msg.kind !== "pair" || msg.seq !== 1 || now() - issued > 60000
        : !["copy", "clear"].includes(msg.kind)) ||
      (msg.kind === "copy" &&
        (!uuid.test(msg.id) ||
          !Number.isSafeInteger(msg.version) ||
          msg.version <= 0))
    )
      throw Error("invalid");
    // Reserve before awaiting or updating the local selection.
    seq = msg.seq;
    seen.add(msg.nonce);
    events.push(msg);
    const iv = randomBytes(12);
    const ack = JSON.stringify({
      origin,
      workspace_id: workspace,
      ok: true,
      expires,
      nonce: msg.nonce,
      seq,
    });
    const data = await webcrypto.subtle.encrypt(
      { name: "AES-GCM", iv, additionalData: aad("receipt") },
      key,
      Buffer.from(ack),
    );
    return {
      pair,
      iv: iv.toString("base64"),
      data: Buffer.from(data).toString("base64"),
    };
  }
  return {
    code: ["waza1", pair, secret.toString("base64url")].join("."),
    accept,
    events,
  };
}
