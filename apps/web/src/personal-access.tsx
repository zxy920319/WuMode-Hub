import { createContext, useContext, useState, type ReactNode } from "react";
import { PersonalMemory } from "./personal-memory";

type Open = (trigger: HTMLElement, note?: boolean) => void;
const Access = createContext<Open | undefined>(undefined);
export const usePersonalMemory = () => useContext(Access);

export function PersonalAccess({children, csrf, offline, logout}: {
  children: ReactNode; csrf?: string; offline: boolean; logout: () => void;
}) {
  const [entry, setEntry] = useState<{trigger: HTMLElement; note: boolean}>();
  function open(trigger: HTMLElement, note = false) {
    if (entry || document.querySelector("dialog[open]")) return;
    setEntry({trigger, note});
  }
  function close() {
    setEntry(undefined);
    requestAnimationFrame(() => entry?.trigger.focus({preventScroll:true}));
  }
  return <Access.Provider value={csrf && !offline ? open : undefined}>
    {children}
    {entry && csrf && <PersonalMemory newNote={entry.note} csrf={csrf} close={close} logout={logout} />}
  </Access.Provider>;
}
