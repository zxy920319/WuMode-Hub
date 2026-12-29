import { HubIcon } from "./hub-icon";
import type { Graph } from "@antv/g6";
import { useEffect, useRef, useState } from "react";
import type { Item, Link } from "./memory";
import { t } from "./pwa-language";
const colors: Record<string, string> = {
  Ticket: "#3564cf",
  decision: "#9333ba",
  lesson: "#c55b13",
  Spec: "#6054be",
  project: "#506890",
  space: "#087f9b",
};
const minimapDelay = 64;
type Props = {
  projects: { ID: string; Name: string }[];
  nodes: Item[];
  edges: Link[];
  initial: string;
  selected: string;
  select: (id: string) => void;
};
export default function MemoryGraph({
  projects,
  nodes,
  edges,
  initial,
  selected,
  select,
}: Props) {
  const box = useRef<HTMLDivElement>(null),
    graph = useRef<Graph | null>(null);
  const [focus, center] = useState(initial),
    [layout, arrange] = useState(initial ? "radial" : "force"),
    [depth, level] = useState(1);
  const [kind, filter] = useState(""),
    [rel, relation] = useState(""),
    [query, search] = useState(""),
    [limit, more] = useState(100);
  const [collapsed, fold] = useState<string[]>([]),
    [hint, tooltip] = useState("");
  const [edge, evidence] = useState(""),
    [history, record] = useState<string[]>([]),
    [error, fail] = useState(false);
  const all = new Map(nodes.map((n) => [n.ID, n]));
  const groups = new Map<string, Item>();
  const links = edges.filter((e) => !rel || e.Kind === rel);
  for (const n of nodes) {
    const id = "origin:" + n.Origin;
    if (!groups.has(id))
      groups.set(id, {
        ...n,
        ID: id,
        Title: projects.find((p) => p.ID === n.Origin)?.Name || n.Origin,
        Kind:
          projects.some((p) => p.ID === n.Origin) ||
          /^[0-9a-f]{8}-/.test(n.Origin)
            ? "project"
            : "space",
        Path: "",
      });
    if (!rel || rel === "属于")
      links.push({ From: n.ID, To: id, Kind: "属于", Evidence: "origin" });
  }
  groups.forEach((n) => all.set(n.ID, n));
  for (const project of projects) {
    const id = "origin:" + project.ID;
    if (links.some((link) => link.From === id) && !all.has(id)) {
      const node = {
        ID: id,
        Title: project.Name,
        Origin: project.ID,
        Kind: "project",
        Path: "",
        Updated: "",
        Revision: "",
      };
      groups.set(id, node);
      all.set(id, node);
    }
  }
  const seen = new Set([focus]);
  for (let i = 0; i < depth; i++) {
    const before = new Set(seen);
    links.forEach((e) => {
      if (before.has(e.From)) seen.add(e.To);
      if (before.has(e.To)) seen.add(e.From);
    });
  }
  const matches = [...all.values()].filter(
    (n) =>
      n.ID === focus ||
      ((!collapsed.includes(n.Origin) || groups.has(n.ID)) &&
        (!focus || seen.has(n.ID)) &&
        (!kind || n.Kind === kind || groups.has(n.ID))),
  );
  const visible = [
    ...groups.values(),
    ...matches.filter((n) => !groups.has(n.ID)),
  ]
    .filter((n) => matches.includes(n))
    .sort((a, b) => Number(b.ID === focus) - Number(a.ID === focus))
    .slice(0, limit);
  const ids = new Set(visible.map((n) => n.ID));
  const connections = links.filter((e) => ids.has(e.From) && ids.has(e.To));
  // Shortest visible path from the exploration center to the selected node.
  const parent = new Map<string, string>();
  const queue = [focus];
  for (const id of queue) {
    if (!id || id === selected) break;
    for (const e of connections) {
      const next = e.From === id ? e.To : e.To === id ? e.From : "";
      if (next && next !== focus && !parent.has(next)) {
        parent.set(next, id);
        queue.push(next);
      }
    }
  }
  const route = new Set<string>();
  if (parent.has(selected)) {
    for (let id = selected; id; id = parent.get(id) || "") route.add(id);
  }
  const camera = useRef<{scope:string;zoom:number;position:ReturnType<Graph["getPosition"]>}|undefined>(undefined);
  const cameraScope=JSON.stringify([layout,focus,depth,kind,rel]);
  const [generation,renderedGraph]=useState(0);
  useEffect(()=>{
    if(focus && !all.has(focus)){
      const previous=[...history].reverse().find(id=>all.has(id)) || "";
      center(previous);select(previous);
    }else if(selected && !all.has(selected)) select(focus);
  },[nodes,focus,selected]);
  const key = JSON.stringify([visible, connections, layout, focus]);
  function move(id: string) {
    record((prev) => [...prev, focus]);
    center(id);
    select(id);
    more(100);
  }
  useEffect(() => {
    if (!box.current || !visible.length) return;
    const host = document.createElement("div");
    Object.assign(host.style,{width:"100%",height:"100%",position:"relative"});
    box.current.appendChild(host);
    let disposed = false,
      rendered = false;
    fail(false);
    evidence("");
    void import("@antv/g6")
      .then(({ Graph, NodeEvent, EdgeEvent }) => {
        if (disposed || !box.current) return;
        const g = new Graph({
          container: host,
          autoResize: true,
          autoFit: "view",
          animation: false,
          padding: 40,
          data: {
            nodes: visible.map((n) => ({
              id: n.ID,
              type:
                n.Kind === "Ticket"
                  ? "rect"
                  : n.Kind === "decision"
                    ? "diamond"
                    : "circle",
              combo: layout === "combo" ? n.Origin : undefined,
              style: {
                size:
                  n.ID === focus
                    ? 42
                    : groups.has(n.ID)
                      ? 32
                      : Math.min(
                          34,
                          18 +
                            connections.filter(
                              (e) => e.From === n.ID || e.To === n.ID,
                            ).length *
                              2,
                        ),
                fill: colors[n.Kind] || "#128575",
                labelText:
                  n.Title.length > 24 ? n.Title.slice(0, 23) + "…" : n.Title,
                labelPlacement: "bottom",
                labelFill: "#334155",
                labelFontSize: 11,
                lineWidth: 2,
                stroke: "#fff",
              },
            })),
            edges: connections.map((e, i) => ({
              id: "relation:" + i,
              source: e.From,
              target: e.To,
              style: {
                endArrow: true,
                stroke: "#9aaac0",
                labelText: e.Kind === "属于" ? "" : e.Kind,
                labelFontSize: 10,
              },
            })),
            combos:
              layout === "combo"
                ? [...groups.keys()].map((id) => ({ id: id.slice(7) }))
                : [],
          },
          layout:
            layout === "radial"
              ? {
                  type: "radial",
                  focusNode: focus || visible[0].ID,
                  unitRadius: 130,
                }
              : layout === "combo"
                ? { type: "combo-combined" }
                : layout === "force"
                  ? {
                      type: "force",
                      preventOverlap: true,
                      nodeSize: 90,
                      linkDistance: 145,
                    }
                  : { type: layout },
          behaviors: [
            "drag-canvas",
            "zoom-canvas",
            "drag-element",
            { type: "hover-activate", degree: 1, inactiveState: "inactive" },
            "click-select",
            { type: "brush-select", trigger: ["shift"] },
          ],
          plugins: [
            { type: "minimap", delay: minimapDelay, size: [110, 78], position: "right-bottom" },
          ],
        });
        graph.current = g;
        g.on(NodeEvent.POINTER_ENTER, (e) => {
          if ("target" in e)
            tooltip(
              all.get((e as { target: { id: string } }).target.id)?.Title || "",
            );
        });
        g.on(NodeEvent.POINTER_LEAVE, () => tooltip(""));
        let last = 1;
        g.on("aftertransform", () => {
          if (disposed || !rendered) return;
          const zoom = g.getZoom(),
            tier = zoom < 0.45 ? 0 : zoom > 1.3 ? 2 : 1;
          if (last === tier) return;
          last = tier;
          g.updateNodeData(
            visible.map((n) => ({
              id: n.ID,
              style: {
                label: tier > 0,
                labelText:
                  tier === 2 ? n.Title + " · " + n.Kind : n.Title.slice(0, 24),
              },
            })),
          );
          void g.draw();
        });
        g.on(NodeEvent.CLICK, (e) =>
          select((e as { target: { id: string } }).target.id),
        );
        g.on(NodeEvent.DBLCLICK, (e) =>
          move((e as { target: { id: string } }).target.id),
        );
        g.on(EdgeEvent.CLICK, (e) => {
          const link =
            connections[
              Number((e as { target: { id: string } }).target.id.split(":")[1])
            ];
          if (link) evidence(link.Kind + " · " + link.Evidence);
        });
        return g.render().then(async () => {
          if(disposed) return;
          const saved=camera.current;
          if(saved?.scope===cameraScope){
            await g.zoomTo(saved.zoom,false);
            if(disposed) return;
            await g.translateTo(saved.position,false);
          }
          if(disposed)return;
          rendered = true;
          renderedGraph(v=>v+1);
        });
      })
      .catch(() => {
        if (!disposed) fail(true);
      });
    return () => {
      disposed = true;
      const g=graph.current;
      if(g && rendered) camera.current={scope:cameraScope,zoom:g.getZoom(),position:g.getPosition()};
      graph.current = null;
      // Remove private content synchronously. G6's minimap debounces draws
      // and does not cancel its pending callback in destroy(). Disconnect
      // events first and let that last draw finish on the detached host.
      host.remove();
      if(g){
        g.off();
        window.setTimeout(()=>g.destroy(),minimapDelay+1);
      }
    };
  }, [key]);
  useEffect(() => {
    const g = graph.current;
    if (!g || !selected) return;
    void g
      .setElementState(
        Object.fromEntries(
          visible.map((n) => [
            n.ID,
            route.has(n.ID) || n.ID === selected ? ["selected"] : [],
          ]),
        ),
        false,
      )
      .catch(() => fail(true));
  }, [selected, key, generation]);
  return (
    <div className="mem-map">
      <div className="mem-tools">
        <select
          aria-label={t("Layout","布局")}
          value={layout}
          onChange={(e) => arrange(e.target.value)}
        >
          <option value="force">{t("Force-directed", "力导向")}</option>
          <option value="radial">{t("Radial", "放射布局")}</option>
          <option value="antv-dagre">{t("Hierarchy", "层级布局")}</option>
          <option value="circular">{t("Circle", "环形布局")}</option>
          <option value="combo">{t("Group by project", "按项目分组")}</option>
        </select>
        <select
          aria-label={t("Depth","关系深度")}
          value={depth}
          onChange={(e) => level(+e.target.value)}
        >
          {[1, 2, 3].map((d) => (
            <option key={d} value={d}>
              {d} {t("hops", "层")}
            </option>
          ))}
        </select>
        <select aria-label={t("Node type","节点类型")} value={kind} onChange={(e) => filter(e.target.value)}>
          <option value="">{t("Nodes", "节点")}</option>
          {[...new Set(nodes.map((n) => n.Kind))].map((k) => (
            <option key={k}>{k}</option>
          ))}
        </select>
        <select aria-label={t("Relation type","关系类型")} value={rel} onChange={(e) => relation(e.target.value)}>
          <option value="">{t("Relations", "关系")}</option>
          {[...new Set(["属于", ...edges.map((e) => e.Kind)])].map((k) => (
            <option key={k}>{k}</option>
          ))}
        </select>
        <button type="button" onClick={() => move("")}>
          {t("Panorama", "全景")}
        </button>
        <button
          type="button"
          disabled={!selected}
          onClick={() => move(selected)}
        >
          {t("Recenter", "以此为中心")}
        </button>
        <button
          type="button"
          className="mem-icon"
          aria-label={t("Return to previous center", "返回上一中心")}
          disabled={!history.length}
          onClick={() => {
            center(history.at(-1) || "");
            record(history.slice(0, -1));
          }}
        >
          <HubIcon name="Undo2" />
        </button>
        <button className="mem-icon" aria-label={t("Zoom in","放大")} type="button" onClick={() => graph.current?.zoomBy(1.25)}>
          <HubIcon name="Plus" />
        </button>
        <button className="mem-icon" aria-label={t("Zoom out","缩小")} type="button" onClick={() => graph.current?.zoomBy(0.8)}>
          <HubIcon name="Minus" />
        </button>
        <button aria-label={t("Fit graph","重置视野")} type="button" onClick={() => graph.current?.fitView()}>
          {t("Fit", "适配")}
        </button>
        <button
          type="button"
          onClick={(e) =>
            document.fullscreenElement
              ? document.exitFullscreen()
              : e.currentTarget.closest(".mem")?.requestFullscreen()
          }
        >
          {t("Fullscreen", "全屏")}
        </button>
      </div>
      {groups.has(selected) && (
        <button
          type="button"
          onClick={() => {
            const origin = groups.get(selected)!.Origin;
            fold((prev) =>
              prev.includes(origin)
                ? prev.filter((o) => o !== origin)
                : [...prev, origin],
            );
          }}
        >
          {t("Toggle group", "折叠或展开分组")}
        </button>
      )}
      {hint && <small>{hint}</small>}
      {route.size > 0 && (
        <small>
          {[...route]
            .reverse()
            .map((id) => all.get(id)?.Title)
            .join(" → ")}
        </small>
      )}
      <div ref={box} className="mem-canvas" />
      {selected && <details>
        <summary>{t("Relations and evidence","关系与证据")} · {all.get(selected)?.Title}</summary>
        {links.filter(l=>l.From===selected || l.To===selected).map((l,i)=>{
          const other=all.get(l.From===selected ? l.To:l.From);
          return other && <p key={i}>
            {l.From===selected?"→":"←"} {l.Kind} · <button type="button" onClick={()=>move(other.ID)}>{other.Kind} · {other.Title}</button>
            <small>{l.Evidence}</small>
          </p>
        })}
      </details>}
      <small>
        {visible.length} / {matches.length} {t("nodes","个节点")} · {connections.length}{" "}
        {t("links", "条关系")} {edge}{" "}
        {error && t("Use list view", "请使用列表视图")}
      </small>
      {matches.length > limit && (
        <button type="button" onClick={() => more(limit + 100)}>
          {t("Expand", "展开更多")}
        </button>
      )}
      <input
        type="search"
        value={query}
        onChange={(e) => search(e.target.value)}
        aria-label={t("Find node","定位节点")} placeholder={t("Find node", "定位节点")}
      />
      <div className="mem-tools">
        {[...all.values()]
          .filter((n) =>
            query
              ? n.Title.toLowerCase().includes(query.toLowerCase())
              : ids.has(n.ID),
          )
          .slice(0, limit)
          .map((n) => (
            <button
              type="button"
              key={n.ID}
              aria-pressed={selected === n.ID}
              onClick={() => move(n.ID)}
            >
              {n.Kind} · {n.Title}
            </button>
          ))}
      </div>
    </div>
  );
}
