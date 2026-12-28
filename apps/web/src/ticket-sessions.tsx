import { postJSON } from "./post-json";
import { useState } from "react";
import { type Card, url } from "./board-client";
import { boardRoute } from "./board-route";
import { t } from "./pwa-language";
import { HandoffPreview } from "./handoff-preview";

export type Session = {
  ID: string;
  Device: string;
  Provider: string;
  Native: string;
  Directory: string;
  Branch: string;
  Last: string;
  Ended: boolean;
  Live: boolean;
  Busy: boolean;
};

export function handoff(card: Card, session: Session, project: string) {
  const link =
    location.origin +
    location.pathname +
    boardRoute(project, { ticket: card.ID });
  const fields = [
    ["Ticket", [card.Key, card.ID, card.Title].filter(Boolean).join(" · ")],
    ["Session", [session.Provider, session.ID, session.Device].join(" · ")],
    ["目标与要求", card.Description],
    ["范围", card.TaskScope?.join("\n")],
    ["范围外", card.OutOfScope?.join("\n")],
    ["验收清单", card.Criteria?.join("\n")],
    ["关键决定与历史", card.Activity?.join("\n")],
    ["状态", card.State],
    ["进度", card.Progress],
    ["已完成与成果", card.Summary],
    ["证据", card.Evidence?.join("\n")],
    ["阻塞或说明", card.Reason],
    ["目录", session.Directory],
    ["分支", session.Branch || card.WorkBranch],
    ["提交", card.Commit],
    [
      "待办与下一步",
      card.State === "done"
        ? "已完成，复核成果"
        : card.State === "cancelled"
          ? "已取消，未经授权不重开"
          : "逐项对照验收清单和进度，核实未完成项、归属与阻塞后继续。",
    ],
  ];
  return (
    link +
    "\n" +
    fields
      .map(([label, value]) => label + "\n" + (value || "未记录"))
      .join("\n\n")
      .replace(
        /-----BEGIN [^-]*PRIVATE KEY-----[\s\S]*?(?:-----END [^-]*PRIVATE KEY-----|$)/gi,
        "[已隐藏]",
      )
      .split("\n")
      .map((line) =>
        /(?:bearer\s|authorization|cookie|password|passwd|secret|token|api[-_ ]?key|private[-_ ]?key|凭据|密钥|密码|口令|github_pat_|gh[pousr]_|sk-|AKIA[A-Z0-9]{16}|:\/\/\S+@|[?&]\w+=)/i.test(
          line,
        )
          ? "[已隐藏敏感行]"
          : line,
      )
      .join("\n")
  );
}

export function TicketSession({
  observation,
  card,
  session: s,
  project,
  csrf,
}: {
  card: Card;
  observation?:string;
  session: Session;
  project: string;
  csrf: string;
}) {
  const [message, set] = useState("");
  const reason = s.Ended
    ? t("Ended", "已结束")
    : !s.Live
      ? t("Unavailable", "不可访问")
      : s.Provider !== "codex"
        ? t("Unsupported agent", "暂不支持此 Agent")
        : s.Busy
          ? t("Writer assigned", "已有写入归属")
          : !s.Directory ||
              !/^[a-f0-9]{8}(-[a-f0-9]{4}){3}-[a-f0-9]{12}$/.test(s.Native)
            ? t("Missing local binding", "缺少本机绑定")
            : "";
  const command =
    "wumode resume-ticket " + [project, s.Device, s.ID, s.Native].join("/");
  async function copy(value: string) {
    try {
      await navigator.clipboard.writeText(value);
      set(t("Copied", "已复制"));
    } catch {
      set(
        t(
          "Clipboard unavailable. Allow clipboard access and retry.",
          "无法写入剪贴板，请允许访问后重试。",
        ),
      );
    }
  }
  const [requested, setRequested] = useState(false);
  async function launch() {
    setRequested(false);
    try {
      const res = await postJSON(url + "/launch", csrf, {
        Project: project,
        Ticket: card.ID,
        Session: s.ID,
      });
      if (!res.ok) throw Error();
      const uri = await res.json();
      if (
        typeof uri !== "string" ||
        !(uri.startsWith("wumode-core://ticket/" + command.split(" ")[2] + "/") || uri.startsWith("witchup-core://ticket/" + command.split(" ")[2] + "/"))
      )
        throw Error();
      set(
        t(
          "Launch requested on this computer.",
          "已请求在这台电脑上打开终端。",
        ),
      );
      location.assign(uri);
      setRequested(true);
    } catch {
      set(
        t(
          "Unable to launch. Refresh or copy a handoff note.",
          "无法启动，请刷新或复制交接说明。",
        ),
      );
    }
  }
  return (
    <div style={{ overflowWrap: "anywhere", paddingBlock: 10 }}>
      <strong>
        {s.Provider || "Agent"} · {new Date(s.Last).toLocaleString()}
      </strong>
      <p>
        {observation && <>{observation}<br/></>}
        Session · {s.ID}
        <br />
        {t("Device", "设备")} · {s.Device}
        <br />
        {reason ||
          t(
            "Local availability unknown. Use the original Windows device.",
            "本机可用性未知，请在原 Windows 设备操作。",
          )}
      </p>
      <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
        {!reason && (
          <>
            <button type="button" onClick={launch}>
              {t("Open in Terminal", "在终端打开")}
            </button>
            <button type="button" onClick={() => copy(command)}>
              {t("Copy Command", "复制命令")}
            </button>
          </>
        )}
      </div>
      <HandoffPreview project={project} ticket={card.ID} ticketKey={card.Key} version={card.Version}
        csrf={csrf} session={s.ID} manual={fresh=>{
          const current=fresh.Sessions?.find(x=>x.ID===s.ID && x.Device===s.Device && x.Provider===s.Provider);
          return current && handoff(fresh,current,project);
        }}/>
      {!reason && requested && (
        <details>
          <summary>{t("Terminal didn’t open?", "终端没打开？")}</summary>
          <p>{t(
            "Use Copy Command and paste it into your terminal. To check the link, open WuMode Deck → Settings → Advanced → Troubleshoot terminal links.",
            "点「复制命令」并粘贴到终端运行。要检查链接，请打开 WuMode Deck → 设置 → 高级 → 终端链接排查。",
          )}</p>
        </details>
      )}
      <p role="status">{message}</p>
    </div>
  );
}
