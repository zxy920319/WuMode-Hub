import { useLayoutEffect, useRef } from "react";

// Keep the underlying route and its state intact. Back may be vetoed by the
// dialog's own editor without asking the page underneath to leave.
export function useDialogBack(close: () => void, canClose: () => boolean) {
  const handlers = useRef({close, canClose});
  handlers.current = {close, canClose};
  const leaving = useRef(false);
  const marker = useRef(crypto.randomUUID());
  useLayoutEffect(() => {
    const url = location.href;
    const push = () => history.pushState({...history.state, memoryLayer:marker.current}, "", url);
    push();
    function back(event: PopStateEvent) {
      if (location.href !== url) return;
      event.stopImmediatePropagation();
      if (leaving.current || handlers.current.canClose()) handlers.current.close();
      else push();
    }
    window.addEventListener("popstate", back, true);
    return () => {
      window.removeEventListener("popstate", back, true);
    };
  }, []);
  return () => {
    if (leaving.current || !canClose()) return;
    if (history.state?.memoryLayer !== marker.current) return close();
    leaving.current = true;
    history.back();
  };
}
