import { type ReactNode, type RefObject } from "react";
import { HubIcon } from "./hub-icon";
import { t } from "./pwa-language";
import "./modal.css";

type ModalProps = {
  dialog: RefObject<HTMLDialogElement | null>;
  heading: ReactNode;
  actions?: ReactNode;
  footer?: ReactNode;
  label?: string;
  labelledBy?: string;
  className?: string;
  busy?: boolean;
  onDismiss: () => void;
  onClose?: () => void;
  children: ReactNode;
};

// Keep native focus trapping. Every user dismissal goes through the caller's
// draft guard, while successful saves can still close the dialog directly.
export function Modal({
  dialog, heading, actions, footer, label, labelledBy, className = "", onDismiss, onClose, busy, children,
}: ModalProps) {
  return (
    <dialog
      ref={dialog}
      className={"hub-modal " + className}
      aria-busy={busy}
      aria-label={label}
      aria-labelledby={labelledBy}
      onCancel={(event) => {
        event.preventDefault();
        if (!busy) onDismiss();
      }}
      onClose={onClose}
      closedby={busy ? "closerequest" : "any"}
    >
      <div className="modal-bar">
        <div className="modal-heading">{heading}</div>
        {actions}
        {busy && <span role="status">{t("Working…","处理中…")}</span>}
        <button type="button" disabled={busy} className="modal-close modal-icon" aria-label={t("Close", "关闭")} onClick={onDismiss}>
          <HubIcon name="X" />
        </button>
      </div>
      <div className="modal-content">{children}</div>
      {footer}
    </dialog>
  );
}
