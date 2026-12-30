import { useLayoutEffect } from "react";

// popstate precedes the shell's hashchange and the board's detail handler.
// Only an active editor may veto leaving. Restore the exact originating entry.
export function useDraftGuard(active: boolean, canLeave: () => boolean) {
  useLayoutEffect(() => {
    if (!active) return;
    const url = location.href, state = history.state;
    const back = (event: PopStateEvent) => {
      // This back step belongs to the modal above the still-mounted editor.
      if (location.href === url && document.querySelector("dialog.personal-memory[open]")) return;
      if (canLeave()) return;
      event.stopImmediatePropagation();
      history.pushState(state, "", url);
    };
    const unload = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = true;
    };
    window.addEventListener("popstate", back, true);
    window.addEventListener("beforeunload", unload);
    return () => {
      window.removeEventListener("popstate", back, true);
      window.removeEventListener("beforeunload", unload);
    };
  }, [active, canLeave]);
}
