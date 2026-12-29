import { useEffect, useState } from "react";
import { type Card, readBoard } from "./board-client";
import { useLive } from "./live";
import { t } from "./pwa-language";
import { TicketSession } from "./ticket-sessions";
import { HandoffPreview } from "./handoff-preview";

export function WorkDetail({
  project,
  ticket,
  ticketKey,
  state,
  session,
  csrf,
  logout,
}: {
  project: string;
  ticket: string;
  ticketKey?: string;
  state: string;
  session?: { id: string; device: string; agent: string };
  csrf: string;
  logout: () => void;
}) {
  const [revision, retry] = useState(0);
  const [card, setCard] = useState<Card | null>();
  useLive("board", () => retry((v) => v + 1));
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    setCard(undefined);
    readBoard("/" + project + "/" + ticket, signal, logout)
      .then(([next]: Card[]) => {
        if (signal.aborted) return;
        setCard(
          next && next.ID === ticket && (!ticketKey || next.Key===ticketKey) && !next.Archived && next.State === state
            ? next
            : null,
        );
      })
      .catch(() => {
        if (!signal.aborted) setCard(null);
      });
    return () => controller.abort();
  }, [project, ticket, ticketKey, state, revision, logout]);
  if (card === undefined)
    return <p role="status">{t("Loading ticket…", "正在读取工单…")}</p>;
  if (!card)
    return (
      <p role="status">
        {t("Ticket changed or unavailable.", "工单已变化或暂时无法读取。")}
        <button onClick={() => retry((v) => v + 1)}>
          {t("Retry", "重试")}
        </button>
      </p>
    );
  const sessions = (card.Sessions || []).filter(
    (s) =>
      !session ||
      (s.ID === session.id &&
        s.Device === session.device &&
        s.Provider === session.agent),
  );
  if (session && sessions.length !== 1)
    return (
      <p role="status">
        {t("Ticket or session changed.", "工单或会话已变化。")}
      </p>
    );
  const attention =
    !card.Historical &&
    (card.Attention === "decision"
      ? t("Decision needed", "等待决定")
      : card.Attention === "connection"
        ? t("Connection issue", "连接异常")
        : card.Attention === "awaiting_human"
          ? t("Review requested", "等待人工核对")
          : "");
  return (
    <div className="cc-detail">
      {attention && <strong className="cc-wait">{attention}</strong>}
      {((!card.Historical && card.Reason) || card.State === "blocked") && (
        <>
          <b>{t("Reason", "原因说明")}</b>
          <p>
            {(!card.Historical && card.Reason) ||
              t("No reason recorded.", "暂无原因记录。")}
          </p>
        </>
      )}
      <b>{t("Latest progress report", "最近进度汇报")}</b>
      <p>{card.Progress || t("No progress reported.", "暂无进度汇报。")}</p>
      <b>
        {t("Linked sessions", "关联会话")} · {sessions.length}
      </b>
      {!!sessions.length && (
        <small>
          {t(
            "Times show recorded activity, not live presence.",
            "时间为最近记录的活动，不代表当前在线。",
          )}
        </small>
      )}
      {sessions.length ? (
        sessions.map((s) => (
          <TicketSession
            key={s.ID}
            session={s}
            project={project}
            card={card}
            csrf={csrf}
          />
        ))
      ) : (
        <>
          <p>{t("No linked sessions.", "暂无关联会话。")}</p>
          <HandoffPreview project={project} ticket={ticket} ticketKey={card.Key} version={card.Version} csrf={csrf}/>
        </>
      )}
    </div>
  );
}
