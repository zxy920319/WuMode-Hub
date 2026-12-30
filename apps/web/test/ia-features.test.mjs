import test from "node:test";
import assert from "node:assert/strict";
import { enabled } from "../src/ia-features.ts";

test("independent IA rollback switches tolerate unavailable storage", () => {
  const descriptor = Object.getOwnPropertyDescriptor(globalThis,"localStorage");
  try {
    Object.defineProperty(globalThis,"localStorage",{configurable:true,value:{
      getItem: key => key === "wumode.ia.memory" ? "off" : null
    }});
    assert.equal(enabled("memory"),false);
    assert.equal(enabled("projects"),true);
    assert.equal(enabled("history"),true);
    Object.defineProperty(globalThis,"localStorage",{configurable:true,get(){throw Error("blocked")}});
    assert.equal(enabled("memory"),true);
  } finally {
    if (descriptor) Object.defineProperty(globalThis,"localStorage",descriptor);
    else delete globalThis.localStorage;
  }
});
