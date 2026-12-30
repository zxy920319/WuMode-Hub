import type {Clip} from "./note-excerpt";
import { createContext, useContext, useState, type ReactNode } from "react";
import { NotebookMode,NotebookSession } from "./notebook";
import { PersonalMemory } from "./personal-memory";

type Open = (trigger: HTMLElement, note?: boolean, id?:string, onReturn?:()=>void,clip?:Clip) => void;
const FinderSession=createContext<string | undefined>(undefined);
export const useFinderSession=()=>useContext(FinderSession);
const Editing=createContext(false);
export const usePersonalOpen=()=>useContext(Editing);
const Access = createContext<Open | undefined>(undefined);
export const usePersonalMemory = () => useContext(Access);

export function PersonalAccess({zone,children, csrf, offline, logout, notebook,session}: {
  zone:string;session:string;notebook?:string;children: ReactNode; csrf?: string; offline: boolean; logout: () => void;
}) {
  const [entry, setEntry] = useState<{trigger: HTMLElement; note: boolean; id?:string; onReturn?:()=>void;clip?:Clip}>();
  function open(trigger: HTMLElement, note = false, id?:string,onReturn?:()=>void,clip?:Clip) {
    if (entry || document.querySelector("dialog[open]") && !(clip && trigger.closest("dialog.idea-detail[open],dialog.review-dialog[open]")) && !(id && trigger.closest("dialog.idea-detail[open]"))) return;
    setEntry({trigger, note, id,onReturn,clip});
  }
  function close() {
    setEntry(undefined);
    requestAnimationFrame(() => entry?.onReturn ? entry.onReturn() : entry?.trigger.focus({preventScroll:true}));
  }
  return <NotebookSession.Provider value={session}><NotebookMode.Provider value={!offline && (notebook==="read"||notebook==="write")?notebook:""}><Access.Provider value={csrf && !offline ? open : undefined}>
    <FinderSession.Provider value={!offline ? csrf : undefined}>
      <Editing.Provider value={!!entry}>{children}</Editing.Provider>
    </FinderSession.Provider>
    {entry && csrf && <PersonalMemory clip={entry.clip} zone={zone} newNote={entry.note} initialID={entry.id} csrf={csrf} close={close} logout={logout} />}
  </Access.Provider></NotebookMode.Provider></NotebookSession.Provider>;
}
