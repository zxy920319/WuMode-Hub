import { useState } from "react";
import type { Card } from "./board-client";
import { t } from "./pwa-language";

export function readOnlyRequirements(project:string,card:Card) {
  return [card.Key+" · "+card.Title,card.Goal,card.Description,...(card.Criteria||[]),
    t("Read only. Report findings, evidence and next steps. Do not edit or deploy.","仅做只读核对，给出发现、证据位置和接续办法。不要修改或部署。"),
    location.origin+"/app/#board?project="+project+"&ticket="+card.ID].filter(Boolean).join("\n");
}

export function RequirementsPreview({project,card}:{project:string;card:Card}) {
  const [message,tell]=useState("");
  const text=readOnlyRequirements(project,card);
  return <section>
    <strong>{t("Read-only instructions","只读核对要求")}</strong>
    <p style={{whiteSpace:"pre-wrap",overflowWrap:"anywhere"}}>{text}</p>
    <button type="button" onClick={async()=>{
      try {await navigator.clipboard.writeText(text);tell(t("Copied","已复制"))}
      catch {tell(t("Select and copy the text above.","请手动选择上方文字复制。"))}
    }}>{t("Copy requirements","复制要求")}</button> <span role="status">{message}</span>
  </section>;
}
