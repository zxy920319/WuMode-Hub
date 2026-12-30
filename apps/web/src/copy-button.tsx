import { useEffect, useRef, useState } from "react";
import { Copy } from "lucide-react";
import { t } from "./pwa-language";

export function CopyButton({
  read,
  label = t("Copy", "复制"),
  className,
  manual = false,
  onCopied,
}: {
  read: () => string | Promise<string>;
  label?: string;
  className?: string;
  /** Only opt in for text the caller may display in full. */
  manual?: boolean;
  onCopied?: () => void;
}) {
  const [fallback,show]=useState<string>();
  const dialog=useRef<HTMLDialogElement>(null);
  useEffect(()=>{
    if(fallback){
      dialog.current?.showModal();
      const input=dialog.current?.querySelector("textarea");
      input?.focus();
      input?.select();
    }
  },[fallback]);
  const [message, setMessage] = useState("");
  useEffect(() => {
    if (!message) return;
    const timer = setTimeout(() => setMessage(""), 2000);
    return () => clearTimeout(timer);
  }, [message]);

  async function copy() {
    setMessage("");
    let text="";
    try {
      const value=read();
      text=typeof value==="string"?value:await value;
      await navigator.clipboard.writeText(text);
      setMessage(t("Copied", "已复制"));
    } catch {
      if(manual&&text)show(text);
      setMessage(t("Copy failed, retry", "复制失败，重试"));
      return;
    }
    onCopied?.();
  }

  return (
    <><button type="button" className={className} onClick={copy}>
      <Copy size={15} aria-hidden />
      <span aria-live="polite">{message || label}</span>
    </button>
    {fallback&&<dialog ref={dialog} onClose={()=>show(undefined)} aria-label={t("Manual copy","手动复制")} style={{width:"min(90vw,30rem)"}}>
      <label>{t("Select and copy the text below.","请手动复制下方文字。")}
        <textarea readOnly rows={5} style={{width:"100%",display:"block"}} value={fallback} onFocus={e=>e.target.select()}/>
      </label>
      <button type="button" onClick={()=>dialog.current?.close()}>{t("Close","关闭")}</button>
    </dialog>}</>
  );
}
