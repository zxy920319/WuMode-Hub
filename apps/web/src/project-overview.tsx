import { useEffect, useState } from "react";
import { readBoard, type Card } from "./board-client";
import { t } from "./pwa-language";
import { ArrowRight, Columns3 } from "lucide-react";
import { NextWork } from "./next-work";

export function ProjectOverview({
  csrf, code, recorded, capture,
  project,
  cards,
  show,
  board,
  about,
  activity,
  logout,
}: {
  csrf: string; code:boolean; recorded:string; capture:React.ReactNode;
  project: string;
  cards: Card[];
  show: (c: Card) => void;
  board: () => void;
  about: () => void;
  activity: () => void;
  logout: () => void;
}) {
  const [goal, setGoal] = useState<{project: string; text: string}>();
  const description = goal?.project === project ? goal.text : undefined;
  useEffect(() => {
    const controller = new AbortController();
    readBoard("/workspace/catalog", controller.signal, logout)
      .then((rows) => {
        if (!controller.signal.aborted)
          setGoal({project, text: rows.find((r: { id: string }) => r.id === project)?.description || ""});
      })
      .catch(() => {
        if (!controller.signal.aborted) setGoal(undefined);
      });
    return () => controller.abort();
  }, [project]);
  const active = cards.filter((c) => !c.Archived && c.State === "in_progress");
  return (
    <section className="next-overview">
      <NextWork {...{project,csrf,code,cards,show,recorded,capture,logout}} />
      <div>
        <div className="goal-heading">
          <h2>{t("Project goal", "项目目标")}</h2>
          <button onClick={board}>
            <Columns3 size={16} aria-hidden /> {t("Open board", "打开看板")}
          </button>
        </div>
        {description !== undefined && <p>{description || t("No goal set yet.", "尚未设置项目目标。")}</p>}
        <button onClick={about}>
          {t("About this project", "关于此项目")} <ArrowRight size={16} />
        </button>
      </div>
      <div>
        <h2>
          {t("In progress", "进行中")} · {active.length}
        </h2>
        {active.slice(0, 4).map((c) => (
          <button className="next-progress" key={c.ID} onClick={() => show(c)}>
            <small>{c.Key}</small> {c.Title}
          </button>
        ))}
        <button onClick={activity}>
          {t("Project activity", "查看项目动态")} <ArrowRight size={16} />
        </button>
      </div>
    </section>
  );
}
