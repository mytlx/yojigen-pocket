import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import {
  ClipboardPaste,
  Code2,
  Copy,
  Eye,
  FileText,
  Files,
  FolderOpen,
  Image as ImageIcon,
  Languages,
  Link2,
  Palette,
  Pin,
  PinOff,
  Save,
  ScanText,
  Search,
  Settings2,
  Trash2,
  X,
  type LucideIcon,
} from "lucide-preact";
import { Clips, Launcher, events, type ClipView } from "../mygo";
import { showMenuAt, type MenuEntry } from "../shared/menu";
import { Btn, Empty, Seg, useDebounced } from "./ui";
import { appName, colorOf, groupClips, linkOf, lookLabels, lookOf, metaOf, moveInGrid, type Look } from "./clipboard/kinds";
import type { FeatureCtx, FeatureProps } from "./types";

import "./clipboard/style.css";

type Filter = "" | "pinned" | "text" | "image" | "files";
const filters: { value: Filter | "all"; label: string }[] = [
  { value: "all", label: "全部" },
  { value: "pinned", label: "置顶" },
  { value: "text", label: "文字" },
  { value: "image", label: "图片" },
  { value: "files", label: "文件" },
];

const lookIcons: Record<Look, LucideIcon> = { text: FileText, code: Code2, link: Link2, color: Palette, image: ImageIcon, files: Files };

const fileName = (p: string) => p.split(/[\\/]/).filter(Boolean).pop() ?? p;
const folderOf = (p: string) => p.slice(0, Math.max(0, p.length - fileName(p).length)).replace(/[\\/]$/, "");

/**
 * 剪贴板历史：一张张卡片，置顶的在最前面，其余按日子分组。图片直接显示缩略图，按空格看大图。
 * 回车粘贴到之前的窗口（独立窗口里是复制），右键有更多操作。
 */
export function ClipboardTool({ input, ctx }: FeatureProps) {
  const mac = ctx.platform === "darwin";
  const mod = mac ? "⌘" : "Ctrl+";
  const [query, setQuery] = useState(input);
  const [filter, setFilter] = useState<Filter>("");
  const [items, setItems] = useState<ClipView[] | null>(null);
  const [selectedId, setSelectedId] = useState("");
  const [peek, setPeek] = useState(false);
  const [confirmClear, setConfirmClear] = useState(false);
  const [modHeld, setModHeld] = useState(false);
  const field = useRef<HTMLInputElement>(null);
  const scroller = useRef<HTMLDivElement>(null);
  const debounced = useDebounced(query, 80);
  const want = useRef({ query: debounced, filter });
  want.current = { query: debounced, filter };

  const load = useCallback(() => {
    const { query: q, filter: f } = want.current;
    void Clips.list(q, f).then((r) => {
      // 等结果的时候又换了搜索词或筛选：这份已经过时了。
      if (q === want.current.query && f === want.current.filter) setItems(r ?? []);
    });
  }, []);
  useEffect(() => {
    field.current?.focus();
    return events.clipboardChanged.on(load);
  }, []);
  useEffect(load, [debounced, filter]);
  useEffect(() => ctx.remember(query), [query]);

  const searching = debounced.trim() !== "";
  const groups = useMemo(() => groupClips(items ?? [], new Date(), searching || filter === "pinned"), [items, searching, filter]);
  const flat = useMemo(() => groups.flatMap((g) => g.items), [groups]);
  // 选中的那张按编号记：置顶、删除、刷新之后还是它；它不在了就停在原来的位置附近。
  const lastIndex = useRef(0);
  let index = flat.findIndex((it) => it.id === selectedId);
  if (index < 0) index = Math.min(lastIndex.current, flat.length - 1);
  lastIndex.current = Math.max(index, 0);
  const current = index >= 0 ? flat[index] : undefined;
  const select = (it?: ClipView) => it && setSelectedId(it.id);
  // 换了搜索词或筛选，回到第一张。
  useEffect(() => {
    lastIndex.current = 0;
    setSelectedId("");
  }, [debounced, filter]);
  useEffect(() => {
    if (!flat.length && peek) setPeek(false);
  }, [flat.length]);

  // 选中的卡片滚到看得见的地方。
  useLayoutEffect(() => {
    const box = scroller.current;
    const card = box?.querySelector<HTMLElement>(".cb-card.is-selected");
    if (!box || !card) return;
    const b = box.getBoundingClientRect();
    const r = card.getBoundingClientRect();
    if (r.top < b.top + 28) box.scrollTop -= b.top + 28 - r.top;
    else if (r.bottom > b.bottom - 8) box.scrollTop += r.bottom - b.bottom + 8;
  }, [current?.id, flat]);

  // 按住 ⌘（Ctrl）时在前九张上标出数字。
  useEffect(() => {
    const on = (e: KeyboardEvent) => setModHeld(mac ? e.metaKey : e.ctrlKey);
    const off = () => setModHeld(false);
    window.addEventListener("keydown", on);
    window.addEventListener("keyup", on);
    window.addEventListener("blur", off);
    return () => {
      window.removeEventListener("keydown", on);
      window.removeEventListener("keyup", on);
      window.removeEventListener("blur", off);
    };
  }, [mac]);

  const fail = (e: Error) => ctx.toast(e.message, true);
  const use = (it?: ClipView) => {
    if (!it) return;
    void Clips.paste(it.id).then((pasted) => {
      if (!pasted) ctx.toast(ctx.detached ? "已复制，切到要用的窗口粘贴" : "已复制");
    }, fail);
  };
  const copy = (it?: ClipView) => it && void Clips.copy(it.id).then(() => ctx.toast("已复制"), fail);
  const pin = (it?: ClipView) => {
    if (!it) return;
    setSelectedId(it.id);
    void Clips.togglePin(it.id);
    ctx.toast(it.pinned ? "已取消置顶" : "已置顶");
  };
  const remove = (it?: ClipView) => {
    if (!it) return;
    const next = flat[index + 1] ?? flat[index - 1];
    if (it.id === current?.id && next) setSelectedId(next.id);
    void Clips.remove(it.id);
  };

  const menu = (e: MouseEvent, it: ClipView) => {
    setSelectedId(it.id);
    showMenuAt(e, clipMenu(it, ctx, { use, copy, pin, remove, preview: () => setPeek(true) }));
  };

  const onKeyDown = (e: KeyboardEvent) => {
    if (e.isComposing) return;
    const cmd = mac ? e.metaKey : e.ctrlKey;
    const empty = !query;
    if (peek) {
      if (e.key === "Escape" || (e.key === " " && !cmd) || (cmd && e.key.toLowerCase() === "y")) {
        e.preventDefault();
        e.stopPropagation();
        setPeek(false);
        return;
      }
      if (e.key.length === 1 && !cmd) setPeek(false); // 直接打字：关掉预览，字照常进搜索框
    }
    if (e.key === "ArrowUp" || e.key === "ArrowDown" || ((e.key === "ArrowLeft" || e.key === "ArrowRight") && (empty || peek))) {
      e.preventDefault();
      const cards = [...(scroller.current?.querySelectorAll<HTMLElement>(".cb-card") ?? [])].map((c) => c.getBoundingClientRect());
      const key = peek ? (e.key === "ArrowUp" ? "ArrowLeft" : e.key === "ArrowDown" ? "ArrowRight" : e.key) : e.key;
      select(flat[moveInGrid(cards, index, key)]);
    } else if (e.key === "Enter") {
      e.preventDefault();
      if (cmd) copy(current);
      else use(current);
    } else if ((e.key === " " && empty && !cmd) || (cmd && !e.shiftKey && e.key.toLowerCase() === "y")) {
      if (!current) return;
      e.preventDefault();
      setPeek(true);
    } else if (cmd && e.key === "Backspace") {
      e.preventDefault();
      remove(current);
    } else if (cmd && e.shiftKey && e.key.toLowerCase() === "p") {
      e.preventDefault();
      pin(current);
    } else if (cmd && /^[1-9]$/.test(e.key)) {
      e.preventDefault();
      use(flat[Number(e.key) - 1]);
    }
  };

  const filterLabel = filters.find((f) => f.value === (filter || "all"))!.label;
  return (
    <div class="fx-page cb" onKeyDownCapture={onKeyDown}>
      <div class="fx-toolbar">
        <label class="fx-search">
          <Search size={15} />
          <input
            ref={field}
            class="fx-search-input"
            placeholder="搜索复制过的内容，也可以搜来源应用…"
            value={query}
            spellcheck={false}
            onInput={(e) => setQuery((e.target as HTMLInputElement).value)}
          />
        </label>
        <Seg value={(filter || "all") as Filter | "all"} options={filters} onChange={(k) => setFilter(k === "all" ? "" : k)} />
        {confirmClear ? (
          <span class="fx-inline">
            置顶的会保留
            <Btn small danger onClick={() => { setConfirmClear(false); void Clips.clear(); }}>
              确定清空
            </Btn>
            <Btn small ghost onClick={() => setConfirmClear(false)}>
              取消
            </Btn>
          </span>
        ) : (
          <Btn small ghost icon title="清空历史（置顶的会保留）" disabled={!flat.some((it) => !it.pinned)} onClick={() => setConfirmClear(true)}>
            <Trash2 size={14} />
          </Btn>
        )}
        <Btn small ghost icon title="剪贴板设置" onClick={() => ctx.openSettings("sources:clipboard")}>
          <Settings2 size={14} />
        </Btn>
      </div>

      {items === null ? (
        <div class="cb-scroll" />
      ) : flat.length === 0 ? (
        <Empty
          title={query ? "没有找到" : filter === "pinned" ? "还没有置顶的内容" : filter ? `还没有复制过${filterLabel}` : "还没有剪贴板历史"}
          desc={query ? "换个词试试，也可以按来源应用的名字搜" : filter === "pinned" ? `常用的内容右键选「置顶」，或者按 ${mod}⇧P，它会一直排在最前面，也不会被自动清理` : "复制过的文字、图片和文件会出现在这里"}
        />
      ) : (
        <div class="cb-scroll fx-scroll" ref={scroller}>
          {groups.map((g) => (
            <section key={g.key} class="cb-group">
              {g.title && (
                <h3 class="cb-group-title">
                  {g.key === "pinned" && <Pin size={11} />}
                  {g.title}
                  <span>{g.items.length}</span>
                </h3>
              )}
              <div class="cb-grid">
                {g.items.map((it) => {
                  const n = flat.indexOf(it);
                  return (
                    <Card
                      key={it.id}
                      it={it}
                      selected={it === current}
                      badge={modHeld && n < 9 ? `${mod}${n + 1}` : ""}
                      onSelect={() => select(it)}
                      onUse={() => use(it)}
                      onPin={() => pin(it)}
                      onMenu={(e) => menu(e, it)}
                    />
                  );
                })}
              </div>
            </section>
          ))}
        </div>
      )}

      <div class="fx-meta cb-foot">
        <span>{flat.length} 条</span>
        <span>回车{ctx.detached ? "复制" : "粘贴"}</span>
        <span>空格预览</span>
        <span>{mod}⇧P 置顶</span>
        <span>{mod}1–9 直接{ctx.detached ? "复制" : "粘贴"}</span>
        <span>右键更多</span>
      </div>

      {peek && current && (
        <Peek
          it={current}
          ctx={ctx}
          mod={mod}
          position={`${index + 1} / ${flat.length}`}
          onClose={() => setPeek(false)}
          onUse={() => use(current)}
          onCopy={() => copy(current)}
          onPin={() => pin(current)}
          onRemove={() => remove(current)}
          onMenu={(e) => menu(e, current)}
        />
      )}
    </div>
  );
}

interface Handlers {
  use: (it: ClipView) => void;
  copy: (it: ClipView) => void;
  pin: (it: ClipView) => void;
  remove: (it: ClipView) => void;
  preview: () => void;
}

/** 右键菜单：常用的在上面，按内容多出几项，删除在最后。 */
function clipMenu(it: ClipView, ctx: FeatureCtx, h: Handlers): (MenuEntry | false | null)[] {
  const mod = ctx.platform === "darwin" ? "⌘" : "Ctrl+";
  const look = lookOf(it);
  const link = look === "link" ? linkOf(it.text ?? "") : null;
  return [
    !ctx.detached && { label: "粘贴", icon: <ClipboardPaste size={14} />, hint: "↵", onSelect: () => h.use(it) },
    { label: "复制", icon: <Copy size={14} />, hint: ctx.detached ? "↵" : `${mod}↵`, onSelect: () => h.copy(it) },
    { label: "预览", icon: <Eye size={14} />, hint: "空格", onSelect: h.preview },
    { label: it.pinned ? "取消置顶" : "置顶", icon: it.pinned ? <PinOff size={14} /> : <Pin size={14} />, hint: `${mod}⇧P`, onSelect: () => h.pin(it) },
    "-",
    link && { label: "打开链接", icon: <Link2 size={14} />, onSelect: () => void Launcher.openExternal(link.href).catch((e: Error) => ctx.toast(e.message, true)) },
    it.kind === "text" && look !== "color" && { label: "翻译", icon: <Languages size={14} />, onSelect: () => ctx.open("translate", it.text ?? "") },
    it.kind === "image" && { label: "识别文字", icon: <ScanText size={14} />, onSelect: () => void Clips.imageFile(it.id).then((image) => image && ctx.open("ocr", "", { image })) },
    it.kind === "image" && {
      label: "另存为…",
      icon: <Save size={14} />,
      onSelect: () => void Clips.saveImage(it.id).then((dst) => dst && ctx.toast("已保存"), (e: Error) => ctx.toast(e.message, true)),
    },
    it.kind === "files" && { label: "在文件夹中显示", icon: <FolderOpen size={14} />, onSelect: () => void Clips.reveal(it.id) },
    "-",
    { label: "删除", icon: <Trash2 size={14} />, hint: `${mod}⌫`, danger: true, onSelect: () => h.remove(it) },
  ];
}

function TypeTag({ look }: { look: Look }) {
  const I = lookIcons[look];
  return (
    <span class="cb-type">
      <I size={12} strokeWidth={2.2} />
      {lookLabels[look]}
    </span>
  );
}

function Card(props: { it: ClipView; selected: boolean; badge: string; onSelect: () => void; onUse: () => void; onPin: () => void; onMenu: (e: MouseEvent) => void }) {
  const { it } = props;
  const look = lookOf(it);
  return (
    <div
      class={`cb-card is-${look}${props.selected ? " is-selected" : ""}${it.pinned ? " is-pinned" : ""}`}
      data-id={it.id}
      onMouseDown={(e) => {
        e.preventDefault(); // 焦点留在搜索框里，键盘接着能用
        props.onSelect();
      }}
      onDblClick={props.onUse}
      onContextMenu={props.onMenu}
    >
      <div class="cb-card-head">
        <TypeTag look={look} />
        <span class="cb-when">{it.when}</span>
        {props.badge ? (
          <kbd class="cb-badge">{props.badge}</kbd>
        ) : (
          <button
            type="button"
            class={`cb-pin${it.pinned ? " is-on" : ""}`}
            title={it.pinned ? "取消置顶" : "置顶"}
            aria-label={it.pinned ? "取消置顶" : "置顶"}
            onMouseDown={(e) => e.stopPropagation()}
            onClick={(e) => {
              e.stopPropagation();
              props.onPin();
            }}
          >
            <Pin size={12} strokeWidth={2.2} />
          </button>
        )}
      </div>
      <CardBody it={it} look={look} />
      <div class="cb-card-foot">
        {it.appIcon && <img class="cb-app-icon" src={it.appIcon} alt="" draggable={false} />}
        {it.app && <span class="cb-app">{appName(it.app)}</span>}
        <span class="cb-meta">{metaOf(it)}</span>
      </div>
    </div>
  );
}

function CardBody({ it, look }: { it: ClipView; look: Look }) {
  if (look === "image") {
    return (
      <div class="cb-body cb-img">
        <img src={it.thumb || it.image} alt="" loading="lazy" decoding="async" draggable={false} />
      </div>
    );
  }
  if (look === "files") {
    const files = it.files ?? [];
    return (
      <div class="cb-body cb-files">
        {files.slice(0, files.length > 3 ? 2 : 3).map((f, i) => (
          <div class="cb-file" key={f}>
            {it.fileIcons?.[i] ? <img src={it.fileIcons[i]} alt="" draggable={false} /> : <FileText size={16} />}
            <span>{fileName(f)}</span>
          </div>
        ))}
        {files.length > 3 && <div class="cb-file-more">还有 {files.length - 2} 个</div>}
        {files.length === 1 && <div class="cb-file-dir">{folderOf(files[0]!)}</div>}
      </div>
    );
  }
  const text = it.text ?? "";
  if (look === "color") {
    const c = colorOf(text)!;
    return (
      <div class="cb-body cb-color">
        <span class="cb-swatch" style={{ background: c }} />
        <span class="cb-color-value">{c}</span>
      </div>
    );
  }
  if (look === "link") {
    const u = linkOf(text)!;
    return (
      <div class="cb-body cb-link">
        <div class="cb-link-host">{u.hostname.replace(/^www\./, "")}</div>
        <div class="cb-link-url">{text.trim()}</div>
      </div>
    );
  }
  return <div class={`cb-body cb-text${look === "code" ? " is-code" : ""}`}>{text.slice(0, 600)}</div>;
}

/** 预览：盖在页面上的大卡片。文字全文、图片原图，左右键看前一条、后一条。 */
function Peek(props: {
  it: ClipView;
  ctx: FeatureCtx;
  mod: string;
  position: string;
  onClose: () => void;
  onUse: () => void;
  onCopy: () => void;
  onPin: () => void;
  onRemove: () => void;
  onMenu: (e: MouseEvent) => void;
}) {
  const { it, ctx } = props;
  const look = lookOf(it);
  const [full, setFull] = useState<string | null>(null);
  const [actual, setActual] = useState(false);
  useEffect(() => {
    setFull(null);
    setActual(false);
    // 列表里的文字最多两万字，预览要全文。
    if (it.kind === "text" && (it.chars ?? 0) > 20000) void Clips.text(it.id).then(setFull);
  }, [it.id]);
  const text = full ?? it.text ?? "";
  const color = look === "color" ? colorOf(text) : null;
  return (
    <div class="cb-peek" onMouseDown={(e) => e.target === e.currentTarget && props.onClose()}>
      <div class={`cb-peek-card is-${look}`} onContextMenu={props.onMenu}>
        <div class="cb-peek-head">
          <TypeTag look={look} />
          <span class="cb-peek-meta">
            {[metaOf(it), appName(it.app), it.when].filter(Boolean).join(" · ")}
          </span>
          <span class="fx-spacer" />
          <span class="cb-peek-pos">{props.position}</span>
          <Btn small ghost icon title="关闭（空格或 Esc）" onClick={props.onClose}>
            <X size={14} />
          </Btn>
        </div>
        <div class={`cb-peek-body${actual ? " is-actual" : ""}`}>
          {look === "image" ? (
            <img
              src={it.image}
              alt=""
              draggable={false}
              // 原始大小按屏幕像素算：高分屏上一个图片像素就是一个屏幕像素。
              style={actual && it.w ? { width: `${it.w / devicePixelRatio}px` } : undefined}
              title={actual ? "点一下缩回窗口大小" : "点一下看原始大小"}
              onClick={() => setActual((v) => !v)}
            />
          ) : look === "files" ? (
            <div class="cb-peek-files">
              {(it.files ?? []).map((f, i) => (
                <div class="cb-peek-file" key={f}>
                  {it.fileIcons?.[i] ? <img src={it.fileIcons[i]} alt="" draggable={false} /> : <FileText size={18} />}
                  <div>
                    <div class="cb-peek-file-name">{fileName(f)}</div>
                    <div class="cb-peek-file-dir">{folderOf(f)}</div>
                  </div>
                </div>
              ))}
            </div>
          ) : color ? (
            <div class="cb-peek-color">
              <span class="cb-swatch" style={{ background: color }} />
              <code>{color}</code>
            </div>
          ) : (
            <pre class={`cb-peek-text${look === "code" ? " is-code" : ""}`}>{text}</pre>
          )}
        </div>
        <div class="cb-peek-foot">
          <span class="fx-meta">← → 上一条、下一条</span>
          <span class="fx-spacer" />
          <Btn small ghost icon title={it.pinned ? "取消置顶" : "置顶"} on={it.pinned} onClick={props.onPin}>
            {it.pinned ? <PinOff size={14} /> : <Pin size={14} />}
          </Btn>
          <Btn small ghost icon title="删除" onClick={props.onRemove}>
            <Trash2 size={14} />
          </Btn>
          <Btn small onClick={props.onCopy}>
            <Copy size={14} /> 复制
          </Btn>
          {!ctx.detached && (
            <Btn small primary onClick={props.onUse}>
              <ClipboardPaste size={14} /> 粘贴
            </Btn>
          )}
        </div>
      </div>
    </div>
  );
}
