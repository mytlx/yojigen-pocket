import { useCallback, useEffect, useMemo, useState } from "preact/hooks";
import {
  Archive,
  ClipboardPaste,
  Copy,
  CopyPlus,
  EyeOff,
  ExternalLink,
  Lock,
  MousePointerClick,
  Plus,
  Search,
  Trash2,
} from "lucide-preact";
import { Sticky, events, type Note } from "../mygo";
import { showMenuAt } from "../shared/menu";
import { bodyExcerpt, firstLineTitle, resolveStickyTheme } from "../sticky/colors";
import { Btn, Empty, Seg } from "./ui";
import type { FeatureProps } from "./types";

type Filter = "all" | "open" | "archived";

const filterOptions: { value: Filter; label: string }[] = [
  { value: "all", label: "全部" },
  { value: "open", label: "贴在桌面" },
  { value: "archived", label: "已归档" },
];

function formatTime(ms: number): string {
  if (!ms) return "";
  const d = new Date(ms);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getMonth() + 1}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

/** 桌面便利贴管理页：浏览所有打开中与已归档便利贴，支持一键贴回桌面、取消穿透、复制与清理。 */
export function StickyManagerTool({ input, ctx }: FeatureProps) {
  const [list, setList] = useState<Note[]>([]);
  const [query, setQuery] = useState(input);
  const [filter, setFilter] = useState<Filter>("all");
  const [confirmDel, setConfirmDel] = useState("");

  const refresh = useCallback(() => {
    void Sticky.list().then((r) => setList(r ?? []));
  }, []);

  useEffect(() => {
    refresh();
    return events.stickyChanged.on(refresh);
  }, [refresh]);

  const anyClickThrough = useMemo(() => list.some((n) => n.clickThrough), [list]);

  const shown = useMemo(() => {
    const q = query.trim().toLowerCase();
    return list.filter((n) => {
      if (filter === "open" && !n.open) return false;
      if (filter === "archived" && n.open) return false;
      if (q && !n.text.toLowerCase().includes(q)) return false;
      return true;
    });
  }, [list, query, filter]);

  const createNew = () => {
    void Sticky.create("", "").then(
      () => ctx.toast("已新建桌面便利贴"),
      (e: Error) => ctx.toast(e.message, true),
    );
  };

  const openCardMenu = (e: MouseEvent, n: Note) => {
    setConfirmDel("");
    showMenuAt(e, [
      {
        label: n.open ? "置前显示" : "贴回桌面",
        icon: <ExternalLink size={14} />,
        onSelect: () => void Sticky.open(n.id),
      },
      {
        label: "复制全文",
        icon: <Copy size={14} />,
        onSelect: () => void ctx.copy(n.text),
      },
      n.text.trim()
        ? {
            label: "复制为新便利贴",
            icon: <CopyPlus size={14} />,
            onSelect: () =>
              void Sticky.create(n.text, n.color).then(
                () => ctx.toast("已新建桌面便利贴"),
                (err: Error) => ctx.toast(err.message, true),
              ),
          }
        : false,
      "-",
      n.open && {
        label: "关闭并归档",
        icon: <Archive size={14} />,
        onSelect: () => void Sticky.archiveByID(n.id),
      },
      n.clickThrough && {
        label: "取消全部鼠标穿透",
        icon: <MousePointerClick size={14} />,
        onSelect: () =>
          void Sticky.resetClickThrough().then(() => ctx.toast("已取消全部鼠标穿透")),
      },
      "-",
      {
        label: "永久删除",
        icon: <Trash2 size={14} />,
        danger: true,
        confirm: "再点一次永久删除",
        onSelect: () => void Sticky.delete(n.id),
      },
    ]);
  };

  const openBlankMenu = (e: MouseEvent) => {
    showMenuAt(e, [
      { label: "新建便利贴", icon: <Plus size={14} />, onSelect: createNew },
      {
        label: "从剪贴板新建",
        icon: <ClipboardPaste size={14} />,
        onSelect: () =>
          void Sticky.createFromClipboard().then(
            () => ctx.toast("已从剪贴板新建便利贴"),
            (err: Error) => ctx.toast(err.message, true),
          ),
      },
      "-",
      {
        label: "隐藏/显示全部便利贴",
        icon: <EyeOff size={14} />,
        onSelect: () => void Sticky.toggleAllVisible(),
      },
      anyClickThrough && {
        label: "取消全部鼠标穿透",
        icon: <MousePointerClick size={14} />,
        onSelect: () =>
          void Sticky.resetClickThrough().then(() => ctx.toast("已取消全部鼠标穿透")),
      },
    ]);
  };

  return (
    <div class="fx-page skm">
      <div class="fx-toolbar">
        <label class="fx-search">
          <Search size={15} />
          <input
            class="fx-search-input"
            value={query}
            placeholder="搜索便利贴内容…"
            spellcheck={false}
            onInput={(e) => setQuery((e.target as HTMLInputElement).value)}
          />
        </label>
        <Seg value={filter} options={filterOptions} onChange={setFilter} />
        {anyClickThrough && (
          <Btn
            small
            onClick={() =>
              void Sticky.resetClickThrough().then(() => ctx.toast("已取消全部鼠标穿透"))
            }
          >
            <MousePointerClick size={13} />
            取消穿透
          </Btn>
        )}
        <Btn small ghost icon title="隐藏/显示全部桌面便利贴" onClick={() => void Sticky.toggleAllVisible()}>
          <EyeOff size={14} />
        </Btn>
        <Btn small primary onClick={createNew}>
          <Plus size={14} />
          新建便利贴
        </Btn>
      </div>

      <div class="skm-scroll" onContextMenu={openBlankMenu}>
        {shown.length === 0 ? (
          <Empty
            title={query ? "没有匹配的便利贴" : "还没有便利贴"}
            desc={query ? "换个关键词试试" : "点右上角「新建便利贴」，或在剪贴板右键一键贴出"}
          />
        ) : (
          <div class="skm-grid">
            {shown.map((n) => {
              const t = resolveStickyTheme(n.color);
              const excerpt = bodyExcerpt(n.text);
              const style = t.isGlass
                ? undefined
                : ({
                    "--skm-bg": t.bg,
                    "--skm-ink": t.ink,
                    "--skm-muted": t.muted,
                    "--skm-line": t.line,
                  } as Record<string, string>);
              return (
                <article
                  key={n.id}
                  class={`skm-card${t.isGlass ? " is-glass" : ""}${n.open ? "" : " is-archived"}`}
                  style={style}
                  onClick={() => void Sticky.open(n.id)}
                  onContextMenu={(e) => openCardMenu(e, n)}
                >
                  <div class="skm-card-head">
                    <strong>{firstLineTitle(n.text)}</strong>
                    <span class="skm-badges">
                      {n.clickThrough && (
                        <span class="skm-badge" title="鼠标穿透">
                          <MousePointerClick size={10} /> 穿透
                        </span>
                      )}
                      {n.locked && (
                        <span class="skm-badge" title="已锁定">
                          <Lock size={10} /> 锁定
                        </span>
                      )}
                      <span class="skm-badge">{n.open ? (n.collapsed ? "已收起" : "桌面中") : "已归档"}</span>
                    </span>
                  </div>
                  <div class="skm-card-body">{excerpt}</div>
                  <div class="skm-card-foot" onClick={(e) => e.stopPropagation()}>
                    <span class="skm-time">{formatTime(n.updatedAt)}</span>
                    <div class="skm-card-actions">
                      <button
                        type="button"
                        class="skm-act"
                        title={n.open ? "置前显示" : "贴回桌面"}
                        onClick={() => void Sticky.open(n.id)}
                      >
                        <ExternalLink size={12} />
                      </button>
                      <button
                        type="button"
                        class="skm-act"
                        title="复制全文"
                        onClick={() => void ctx.copy(n.text)}
                      >
                        <Copy size={12} />
                      </button>
                      {n.open && (
                        <button
                          type="button"
                          class="skm-act"
                          title="收起归档"
                          onClick={() => void Sticky.archiveByID(n.id)}
                        >
                          <Archive size={12} />
                        </button>
                      )}
                      <button
                        type="button"
                        class={`skm-act${confirmDel === n.id ? " is-danger" : ""}`}
                        title={confirmDel === n.id ? "再点一次永久删除" : "删除"}
                        onClick={() => {
                          if (confirmDel === n.id) {
                            setConfirmDel("");
                            void Sticky.delete(n.id);
                          } else {
                            setConfirmDel(n.id);
                          }
                        }}
                      >
                        {confirmDel === n.id ? "确认?" : <Trash2 size={12} />}
                      </button>
                    </div>
                  </div>
                </article>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
}
