import { useEffect, useState } from "react";
import { Copy } from "lucide-react";
import { modern } from "./experience";
import { t } from "./pwa-language";

export function CopyButton({
  read,
  label = t("Copy", "复制"),
  className,
}: {
  read: () => string | Promise<string>;
  label?: string;
  className?: string;
}) {
  const [message, setMessage] = useState("");
  useEffect(() => {
    if (!message) return;
    const timer = setTimeout(() => setMessage(""), 2000);
    return () => clearTimeout(timer);
  }, [message]);

  async function copy() {
    setMessage("");
    try {
      const value = read();
      await navigator.clipboard.writeText(typeof value === "string" ? value : await value);
      setMessage(t("Copied", "已复制"));
    } catch {
      setMessage(t("Copy failed, retry", "复制失败，重试"));
    }
  }

  return (
    <button type="button" className={className} onClick={copy}>
      {modern && <Copy size={15} aria-hidden />}
      <span aria-live="polite">{message || label}</span>
    </button>
  );
}
