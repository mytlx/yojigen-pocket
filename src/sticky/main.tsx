import { render } from "preact";
import { useEffect, useRef, useState } from "preact/hooks";
import {
  Bold,
  Check,
  Italic,
  List,
  ListOrdered,
  ListTodo,
  Lock,
  LockOpen,
  MoreHorizontal,
  Palette,
  Plus,
  Strikethrough,
  Underline,
  X,
} from "lucide-preact";
import { Finder, Launcher, Sticky, events, type MenuEntry, type Note } from "../mygo";
import { applyAppearance } from "../shared/theme";
import { reportPageErrors } from "../shared/errors";
import { installTooltips } from "../shared/tooltip";
import { STICKY_PRESETS, firstLineTitle, resolveStickyTheme } from "./colors";
import { StickyMarkdown } from "./markdown";
import "../shared/tokens.css";
import "../shared/controls.css";
import "./sticky.css";

reportPageErrors("sticky");
installTooltips();

const isMac = navigator.platform.startsWith("Mac");
const modHint = (k: string) => (isMac ? `⌘${k}` : `Ctrl+${k}`);
const modShiftHint = (k: string) => (isMac ? `⇧⌘${k}` : `Ctrl+Shift+${k}`);
const DEFAULT_FONT_SIZE = 14;
const allEdges = ["n", "s", "w", "e", "nw", "ne", "sw", "se"] as const;
const collapsedEdges = ["w", "e"] as const;
const CHECK_RE = /^(\s*-\s*\[)([ xX])(\]\s*)(.*)$/;
const ANY_LIST_RE = /^(\s*)(?:-\s*\[[ xX]\]\s*|[-*]\s+|\d+\.\s+)/;
const BULLET_PREFIX_RE = /^\s*[-*]\s+(?!\[[ xX]\](?:\s|$))/;
const TODO_PREFIX_RE = /^\s*-\s*\[[ xX]\]\s+/;
const ORDERED_PREFIX_RE = /^\s*\d+\.\s+/;

function App() {
  const [note, setNote] = useState<Note | null>(null);
  const [text, setText] = useState("");
  const [color, setColor] = useState("yellow");
  const [editing, setEditing] = useState(false);
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [hud, setHud] = useState("");
  const [resizing, setResizing] = useState(false);

  const textRef = useRef(text);
  textRef.current = text;
  const saveTimer = useRef<ReturnType<typeof setTimeout>>();
  const colorTimer = useRef<ReturnType<typeof setTimeout>>();
  const hudTimer = useRef<ReturnType<typeof setTimeout>>();
  const editorRef = useRef<HTMLTextAreaElement>(null);
  const viewRef = useRef<HTMLDivElement>(null);
  const menuOpenRef = useRef(false);

  const dragRef = useRef<{
    pointer: number;
    x: number;
    y: number;
    dx: number;
    dy: number;
    lastDx: number;
    lastDy: number;
    inFlight: boolean;
    dirty: boolean;
    ready?: Promise<void>;
    pending?: Promise<void>;
  }>();

  const flashHud = (msg: string) => {
    setHud(msg);
    clearTimeout(hudTimer.current);
    hudTimer.current = setTimeout(() => setHud(""), 900);
  };

  useEffect(() => {
    void Sticky.info().then((n) => {
      setNote(n);
      setText(n.text);
      setColor(n.color);
      setEditing(n.text.trim() === "" && !n.locked && !n.collapsed && document.hasFocus());
    });
    const offUpd = events.stickyUpdated.on((n) => {
      setNote(n);
      setColor(n.color);
    });
    const flushNow = () => {
      clearTimeout(saveTimer.current);
      void Sticky.updateText(textRef.current);
    };
    const onWinBlur = () => {
      flushNow();
      if (!menuOpenRef.current) setEditing(false);
    };
    window.addEventListener("beforeunload", flushNow);
    window.addEventListener("blur", onWinBlur);
    return () => {
      offUpd();
      clearTimeout(saveTimer.current);
      clearTimeout(colorTimer.current);
      window.removeEventListener("beforeunload", flushNow);
      window.removeEventListener("blur", onWinBlur);
    };
  }, []);

  useEffect(() => {
    if (editing && !note?.locked && !note?.collapsed) {
      requestAnimationFrame(() => {
        const el = editorRef.current;
        if (el) {
          el.focus();
          const len = el.value.length;
          el.setSelectionRange(len, len);
        }
      });
    }
  }, [editing, note?.locked, note?.collapsed]);

  const scheduleSaveText = (next: string) => {
    setText(next);
    clearTimeout(saveTimer.current);
    saveTimer.current = setTimeout(() => {
      void Sticky.updateText(next);
    }, 240);
  };

  const flushText = () => {
    clearTimeout(saveTimer.current);
    void Sticky.updateText(textRef.current);
  };

  const applyColor = (next: string, immediate = true) => {
    setColor(next);
    setNote((cur) => (cur ? { ...cur, color: next } : cur));
    clearTimeout(colorTimer.current);
    if (immediate) {
      void Sticky.updateColor(next);
    } else {
      colorTimer.current = setTimeout(() => void Sticky.updateColor(next), 120);
    }
  };

  const toggleCollapse = () => {
    if (!note) return;
    setPaletteOpen(false);
    if (!note.collapsed) {
      flushText();
      setEditing(false);
    }
    void Sticky.setCollapsed(!note.collapsed).then((n) => setNote(n));
  };

  const toggleLocked = () => {
    if (!note) return;
    flushText();
    const nextLocked = !note.locked;
    if (nextLocked) setEditing(false);
    void Sticky.setLocked(nextLocked).then((n) => setNote(n));
  };

  const toggleClickThrough = () => {
    if (!note) return;
    flushText();
    void Sticky.setClickThrough(!note.clickThrough).then((n) => setNote(n));
  };

  const adjustOpacity = (next: number) => {
    const clamped = Math.min(1, Math.max(0.35, Math.round(next * 20) / 20));
    void Sticky.setOpacity(clamped).then((n) => {
      setNote(n);
      flashHud(`${Math.round(n.opacity * 100)}%`);
    });
  };

  const adjustFontSize = (next: number) => {
    const clamped = Math.min(22, Math.max(12, next));
    void Sticky.setFontSize(clamped).then((n) => {
      setNote(n);
      flashHud(`${n.fontSize}px`);
    });
  };

  const onWheel = (e: WheelEvent) => {
    if (!note || !(e.ctrlKey || e.metaKey)) return;
    e.preventDefault();
    const delta = e.deltaY < 0 ? 0.05 : -0.05;
    adjustOpacity(note.opacity + delta);
  };

  const toggleChecklistLine = (lineIdx: number) => {
    const lines = text.split("\n");
    const line = lines[lineIdx];
    if (line === undefined) return;
    const m = CHECK_RE.exec(line);
    if (!m) return;
    lines[lineIdx] = `${m[1]}${m[2] === " " ? "x" : " "}${m[3]}${m[4]}`;
    scheduleSaveText(lines.join("\n"));
  };

  // --- Markdown 快捷格式工具 ---
  const ensureEditingThen = (fn: (el: HTMLTextAreaElement) => void) => {
    if (note?.locked || note?.collapsed) return;
    if (!editing || !editorRef.current) {
      setEditing(true);
      requestAnimationFrame(() => {
        const el = editorRef.current;
        if (el) {
          el.focus();
          fn(el);
        }
      });
      return;
    }
    fn(editorRef.current);
  };

  const wrapPair = (open: string, close: string, placeholder: string) => {
    ensureEditingThen((el) => {
      const start = el.selectionStart ?? textRef.current.length;
      const end = el.selectionEnd ?? start;
      const cur = textRef.current;
      const sel = cur.slice(start, end);
      if (
        sel.length >= open.length + close.length &&
        sel.startsWith(open) &&
        sel.endsWith(close)
      ) {
        const unwrapped = sel.slice(open.length, sel.length - close.length);
        const next = cur.slice(0, start) + unwrapped + cur.slice(end);
        scheduleSaveText(next);
        requestAnimationFrame(() => {
          el.focus();
          el.setSelectionRange(start, start + unwrapped.length);
        });
        return;
      }
      const inner = sel || placeholder;
      const next = cur.slice(0, start) + open + inner + close + cur.slice(end);
      scheduleSaveText(next);
      requestAnimationFrame(() => {
        el.focus();
        el.setSelectionRange(start + open.length, start + open.length + inner.length);
      });
    });
  };

  const wrapSelection = (marker: string, placeholder: string) =>
    wrapPair(marker, marker, placeholder);

  const toggleLinePrefix = (prefix: string, matchRe: RegExp) => {
    ensureEditingThen((el) => {
      const cur = textRef.current;
      const pos = el.selectionStart ?? cur.length;
      const endPos = el.selectionEnd ?? pos;
      const blockStart = cur.lastIndexOf("\n", Math.max(0, pos - 1)) + 1;
      const nextNL = cur.indexOf("\n", endPos);
      const blockEnd = nextNL === -1 ? cur.length : nextNL;
      const block = cur.slice(blockStart, blockEnd);
      const lines = block.split("\n");
      const allHave = lines.every((l) => matchRe.test(l));
      const updated = lines.map((l) => {
        if (allHave) return l.replace(matchRe, "");
        if (matchRe.test(l)) return l;
        return ANY_LIST_RE.test(l) ? l.replace(ANY_LIST_RE, `$1${prefix}`) : prefix + l;
      });
      const replacement = updated.join("\n");
      const next = cur.slice(0, blockStart) + replacement + cur.slice(blockEnd);
      scheduleSaveText(next);
      requestAnimationFrame(() => {
        el.focus();
        el.setSelectionRange(blockStart, blockStart + replacement.length);
      });
    });
  };

  const toggleOrderedList = () => {
    ensureEditingThen((el) => {
      const cur = textRef.current;
      const pos = el.selectionStart ?? cur.length;
      const endPos = el.selectionEnd ?? pos;
      const blockStart = cur.lastIndexOf("\n", Math.max(0, pos - 1)) + 1;
      const nextNL = cur.indexOf("\n", endPos);
      const blockEnd = nextNL === -1 ? cur.length : nextNL;
      const block = cur.slice(blockStart, blockEnd);
      const lines = block.split("\n");
      const allHave = lines.every((l) => ORDERED_PREFIX_RE.test(l));
      const updated = lines.map((l, idx) => {
        if (allHave) return l.replace(ORDERED_PREFIX_RE, "");
        return ANY_LIST_RE.test(l)
          ? l.replace(ANY_LIST_RE, `$1${idx + 1}. `)
          : `${idx + 1}. ${l}`;
      });
      const replacement = updated.join("\n");
      const next = cur.slice(0, blockStart) + replacement + cur.slice(blockEnd);
      scheduleSaveText(next);
      requestAnimationFrame(() => {
        el.focus();
        el.setSelectionRange(blockStart, blockStart + replacement.length);
      });
    });
  };

  const openMenu = async (x: number, y: number) => {
    if (!note) return;
    type Item = { entry: MenuEntry; run: () => void };
    const mark = (on: boolean | undefined, label: string) => (on ? `✓ ${label}` : label);
    const opacityPct = Math.round(note.opacity * 100);
    const isDefaultOpacity = opacityPct >= 100;
    const isDefaultFont = note.fontSize === DEFAULT_FONT_SIZE;
    const items: Item[] = [
      { entry: { label: mark(note.locked, "锁定") }, run: toggleLocked },
      { entry: { label: mark(note.clickThrough, "鼠标穿透") }, run: toggleClickThrough },
      {
        entry: { label: mark(note.alwaysOnTop, "始终置顶") },
        run: () => void Sticky.setAlwaysOnTop(!note.alwaysOnTop).then(setNote),
      },
      ...(isMac
        ? [
            {
              entry: { label: mark(note.allSpaces, "跨桌面显示") },
              run: () => void Sticky.setAllSpaces(!note.allSpaces).then(setNote),
            },
          ]
        : []),
      { entry: { label: "" }, run: () => {} },
      { entry: { label: note.collapsed ? "展开" : "收起" }, run: toggleCollapse },
      { entry: { label: "复制全文" }, run: () => void Launcher.copyText(textRef.current).then(() => flashHud("已复制")) },
      {
        entry: {
          label: isDefaultOpacity ? `透明度 ${opacityPct}%` : `透明度 ${opacityPct}%（重置）`,
          disabled: isDefaultOpacity,
        },
        run: () => adjustOpacity(1.0),
      },
      {
        entry: {
          label: isDefaultFont ? `字号 ${note.fontSize}px` : `字号 ${note.fontSize}px（重置）`,
          disabled: isDefaultFont,
        },
        run: () => adjustFontSize(DEFAULT_FONT_SIZE),
      },
      { entry: { label: "" }, run: () => {} },
      { entry: { label: "新建便利贴" }, run: () => void Sticky.create("", color) },
      { entry: { label: "管理全部便利贴…" }, run: () => void Sticky.openManager() },
      {
        entry: { label: "关闭并归档" },
        run: () => {
          flushText();
          void Sticky.archive();
        },
      },
    ];
    menuOpenRef.current = true;
    try {
      const picked = await Launcher.popupMenu(
        items.map((it) => it.entry),
        Math.round(x),
        Math.round(y),
      );
      if (picked >= 0 && picked < items.length) {
        items[picked]!.run();
      }
    } finally {
      menuOpenRef.current = false;
    }
  };

  const openEditorMenu = async (x: number, y: number, el: HTMLTextAreaElement) => {
    const start = el.selectionStart ?? 0;
    const end = el.selectionEnd ?? start;
    const cur = el.value;
    const sel = cur.slice(start, end);
    const hasSel = end > start;
    type Item = { entry: MenuEntry; run: () => void | Promise<void> };
    const items: Item[] = [
      {
        entry: { label: "剪切", shortcut: "mod+x", disabled: !hasSel },
        run: () => {
          void Launcher.copyText(sel);
          el.focus();
          el.setSelectionRange(start, end);
          document.execCommand("delete");
          if (el.value === cur) {
            scheduleSaveText(cur.slice(0, start) + cur.slice(end));
            requestAnimationFrame(() => {
              el.focus();
              el.setSelectionRange(start, start);
            });
          }
        },
      },
      {
        entry: { label: "复制", shortcut: "mod+c", disabled: !hasSel },
        run: () => {
          void Launcher.copyText(sel);
          el.focus();
          el.setSelectionRange(start, end);
        },
      },
      {
        entry: { label: "粘贴", shortcut: "mod+v" },
        run: async () => {
          const clip = await Finder.clipboardText();
          if (!clip) return;
          el.focus();
          el.setSelectionRange(start, end);
          document.execCommand("insertText", false, clip);
          if (el.value === cur) {
            scheduleSaveText(cur.slice(0, start) + clip + cur.slice(end));
            const nextPos = start + clip.length;
            requestAnimationFrame(() => {
              el.focus();
              el.setSelectionRange(nextPos, nextPos);
            });
          }
        },
      },
      { entry: { label: "" }, run: () => {} },
      {
        entry: { label: "全选", shortcut: "mod+a", disabled: cur.length === 0 },
        run: () => {
          el.focus();
          el.select();
        },
      },
    ];
    menuOpenRef.current = true;
    try {
      const picked = await Launcher.popupMenu(
        items.map((it) => it.entry),
        Math.round(x),
        Math.round(y),
      );
      if (picked >= 0 && picked < items.length) {
        await items[picked]!.run();
      } else if (!document.hasFocus()) {
        setEditing(false);
      }
    } finally {
      menuOpenRef.current = false;
    }
  };

  const openSelectionMenu = async (x: number, y: number, selText: string) => {
    type Item = { entry: MenuEntry; run: () => void };
    const items: Item[] = [
      {
        entry: { label: "复制", shortcut: "mod+c" },
        run: () => void Launcher.copyText(selText).then(() => flashHud("已复制")),
      },
      {
        entry: { label: "全选", shortcut: "mod+a" },
        run: () => {
          const el = viewRef.current;
          if (!el) return;
          const range = document.createRange();
          range.selectNodeContents(el);
          const sel = window.getSelection();
          sel?.removeAllRanges();
          sel?.addRange(range);
        },
      },
    ];
    menuOpenRef.current = true;
    try {
      const picked = await Launcher.popupMenu(
        items.map((it) => it.entry),
        Math.round(x),
        Math.round(y),
      );
      if (picked >= 0 && picked < items.length) {
        items[picked]!.run();
      }
    } finally {
      menuOpenRef.current = false;
    }
  };

  // 单通道窗口拖拽
  const flushDrag = (d: NonNullable<typeof dragRef.current>) => {
    if (d.inFlight || !d.ready) return;
    if (d.dx === d.lastDx && d.dy === d.lastDy) {
      d.dirty = false;
      return;
    }
    d.inFlight = true;
    d.dirty = false;
    const sx = d.dx;
    const sy = d.dy;
    d.lastDx = sx;
    d.lastDy = sy;
    const step = (d.pending ?? d.ready).then(() => Sticky.dragMove(sx, sy));
    d.pending = step;
    void step.finally(() => {
      d.inFlight = false;
      if (dragRef.current === d && d.dirty) flushDrag(d);
    });
  };

  const onDragPointerDown = (e: PointerEvent) => {
    if (e.button !== 0) return;
    if ((e.target as HTMLElement).closest("button, input, textarea, label")) return;
    (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
    dragRef.current = {
      pointer: e.pointerId,
      x: e.screenX,
      y: e.screenY,
      dx: 0,
      dy: 0,
      lastDx: 0,
      lastDy: 0,
      inFlight: false,
      dirty: false,
    };
  };

  const onDragPointerMove = (e: PointerEvent) => {
    const d = dragRef.current;
    if (!d || d.pointer !== e.pointerId) return;
    const dx = Math.round(e.screenX - d.x);
    const dy = Math.round(e.screenY - d.y);
    if (dx === d.dx && dy === d.dy) return;
    d.dx = dx;
    d.dy = dy;
    d.dirty = true;
    if (!d.ready) {
      if (Math.abs(dx) + Math.abs(dy) < 3) return;
      d.ready = Sticky.dragStart();
      d.pending = d.ready;
    }
    if (!d.inFlight) flushDrag(d);
  };

  const onDragPointerUp = () => {
    const d = dragRef.current;
    dragRef.current = undefined;
    if (d?.pending) {
      void d.pending.finally(() => void Sticky.dragEnd());
    }
  };

  if (!note) return null;
  const theme = resolveStickyTheme(color);
  const rootStyle = theme.isGlass
    ? undefined
    : ({
        "--sk-bg": theme.bg,
        "--sk-header-bg": theme.headerBg,
        "--sk-ink": theme.ink,
        "--sk-muted": theme.muted,
        "--sk-line": theme.line,
        "--sk-hover": theme.hover,
      } as Record<string, string>);

  const edges = note.collapsed ? collapsedEdges : allEdges;
  const isPreset = STICKY_PRESETS.some((p) => p.id === color);
  const showEditor = editing && !note.locked;

  return (
    <div
      class={`sk-root${theme.isGlass ? " is-glass" : ""}${note.collapsed ? " is-collapsed" : ""}${note.locked ? " is-locked" : ""}${showEditor ? " is-editing" : ""}${paletteOpen ? " is-palette-open" : ""}${resizing ? " is-resizing" : ""}`}
      style={rootStyle}
      onWheel={onWheel}
      onContextMenu={(e) => {
        e.preventDefault();
        const target = e.target as HTMLElement;
        const ta = target.closest("textarea");
        if (ta) {
          void openEditorMenu(e.clientX, e.clientY, ta);
          return;
        }
        if (!note.locked) {
          const sel = window.getSelection();
          const selText = sel && !sel.isCollapsed ? sel.toString() : "";
          if (selText.trim()) {
            void openSelectionMenu(e.clientX, e.clientY, selText);
            return;
          }
        }
        void openMenu(e.clientX, e.clientY);
      }}
    >
      <header
        class="sk-head"
        onPointerDown={onDragPointerDown}
        onPointerMove={onDragPointerMove}
        onPointerUp={onDragPointerUp}
        onPointerCancel={onDragPointerUp}
        onDblClick={(e) => {
          if ((e.target as HTMLElement).closest("button, input, label")) return;
          toggleCollapse();
        }}
      >
        {note.collapsed ? (
          <span class="sk-title">{firstLineTitle(text)}</span>
        ) : (
          <button type="button" class="sk-btn" title="新建" onClick={() => void Sticky.create("", color)}>
            <Plus size={15} />
          </button>
        )}
        {!note.collapsed && <span class="sk-spacer" />}
        <div class="sk-actions">
          {!note.collapsed && (
            <button
              type="button"
              class={`sk-btn${paletteOpen ? " is-on" : ""}`}
              title="颜色"
              onClick={() => setPaletteOpen((v) => !v)}
            >
              <Palette size={13} />
            </button>
          )}
          {!note.collapsed && (
            <button
              type="button"
              class={`sk-btn${note.locked ? " is-locked" : ""}`}
              title={note.locked ? "解锁" : "锁定"}
              onClick={toggleLocked}
            >
              {note.locked ? <Lock size={12} strokeWidth={2.3} /> : <LockOpen size={12} />}
            </button>
          )}
          <button
            type="button"
            class="sk-btn"
            title="更多"
            onClick={(e) => {
              const r = e.currentTarget.getBoundingClientRect();
              void openMenu(r.left, r.bottom + 2);
            }}
          >
            <MoreHorizontal size={14} />
          </button>
          <button
            type="button"
            class="sk-btn is-close"
            title="关闭并归档"
            onClick={() => {
              flushText();
              void Sticky.archive();
            }}
          >
            <X size={14} />
          </button>
        </div>
      </header>

      {!note.collapsed && paletteOpen && (
        <div class="sk-palette">
          {STICKY_PRESETS.map((p) => {
            const on = color === p.id;
            return (
              <button
                key={p.id}
                type="button"
                class={`sk-swatch${p.id === "glass" ? " is-glass" : ""}${on ? " is-on" : ""}`}
                style={p.id === "glass" ? undefined : { background: p.dot }}
                title={p.label}
                onClick={() => {
                  applyColor(p.id, true);
                  setPaletteOpen(false);
                }}
              >
                {on && <Check size={11} strokeWidth={2.5} />}
              </button>
            );
          })}
          <span class="sk-swatch-sep" />
          <label class={`sk-swatch sk-swatch-custom${!isPreset ? " is-on" : ""}`} title="自定义颜色">
            <input
              type="color"
              value={theme.hex}
              onInput={(e) => applyColor((e.target as HTMLInputElement).value, false)}
              onChange={(e) => applyColor((e.target as HTMLInputElement).value, true)}
            />
          </label>
          {!theme.isGlass && <span class="sk-hex-label">{theme.hex}</span>}
        </div>
      )}

      {!note.collapsed && (
        <div class="sk-body" onMouseDown={() => paletteOpen && setPaletteOpen(false)}>
          {showEditor ? (
            <textarea
              ref={editorRef}
              class="sk-editor"
              style={{ fontSize: `${note.fontSize}px` }}
              value={text}
              placeholder="记点什么…"
              onInput={(e) => scheduleSaveText((e.target as HTMLTextAreaElement).value)}
              onBlur={() => {
                flushText();
                if (!menuOpenRef.current) setEditing(false);
              }}
              onKeyDown={(e) => {
                if (e.isComposing || e.keyCode === 229) return;
                if (e.key === "Escape") {
                  e.preventDefault();
                  e.currentTarget.blur();
                  return;
                }
                const mod = isMac ? e.metaKey && !e.ctrlKey : e.ctrlKey && !e.metaKey;
                if (!mod) return;
                const k = e.key.toLowerCase();
                if (k === "0") {
                  e.preventDefault();
                  adjustFontSize(DEFAULT_FONT_SIZE);
                } else if (k === "b") {
                  e.preventDefault();
                  wrapSelection("**", "加粗");
                } else if (k === "i") {
                  e.preventDefault();
                  wrapSelection("*", "斜体");
                } else if (k === "u") {
                  e.preventDefault();
                  wrapPair("<u>", "</u>", "下划线");
                } else if (e.shiftKey && k === "x") {
                  e.preventDefault();
                  wrapSelection("~~", "删除线");
                } else if (e.shiftKey && k === "l") {
                  e.preventDefault();
                  toggleLinePrefix("- [ ] ", TODO_PREFIX_RE);
                }
              }}
            />
          ) : (
            <div
              ref={viewRef}
              class={`sk-view${note.locked ? " is-locked" : ""}`}
              style={{ fontSize: `${note.fontSize}px` }}
              onPointerDown={note.locked ? onDragPointerDown : undefined}
              onPointerMove={note.locked ? onDragPointerMove : undefined}
              onPointerUp={note.locked ? onDragPointerUp : undefined}
              onPointerCancel={note.locked ? onDragPointerUp : undefined}
              onClick={(e) => {
                if (note.locked) return;
                if ((e.target as HTMLElement).closest("button")) return;
                const sel = window.getSelection();
                if (sel && !sel.isCollapsed) return;
                setEditing(true);
              }}
            >
              {text.trim() === "" ? (
                <span class="sk-empty">{note.locked ? "已锁定" : "记点什么…"}</span>
              ) : (
                <StickyMarkdown text={text} onToggleCheck={toggleChecklistLine} />
              )}
            </div>
          )}
        </div>
      )}

      {!note.collapsed && !note.locked && (
        <footer class="sk-foot" onMouseDown={(e) => e.preventDefault()}>
          <button type="button" class="sk-fmt-btn" title={`加粗（${modHint("B")}）`} onClick={() => wrapSelection("**", "加粗")}>
            <Bold size={14} strokeWidth={2.2} />
          </button>
          <button type="button" class="sk-fmt-btn" title={`斜体（${modHint("I")}）`} onClick={() => wrapSelection("*", "斜体")}>
            <Italic size={14} />
          </button>
          <button type="button" class="sk-fmt-btn" title={`下划线（${modHint("U")}）`} onClick={() => wrapPair("<u>", "</u>", "下划线")}>
            <Underline size={14} />
          </button>
          <button type="button" class="sk-fmt-btn" title={`删除线（${modShiftHint("X")}）`} onClick={() => wrapSelection("~~", "删除线")}>
            <Strikethrough size={14} />
          </button>
          <button type="button" class="sk-fmt-btn" title="无序列表" onClick={() => toggleLinePrefix("- ", BULLET_PREFIX_RE)}>
            <List size={15} />
          </button>
          <button type="button" class="sk-fmt-btn" title="有序列表" onClick={toggleOrderedList}>
            <ListOrdered size={15} />
          </button>
          <button type="button" class="sk-fmt-btn" title={`待办清单（${modShiftHint("L")}）`} onClick={() => toggleLinePrefix("- [ ] ", TODO_PREFIX_RE)}>
            <ListTodo size={15} />
          </button>
          <span class="sk-spacer" />
          <button
            type="button"
            class="sk-fmt-btn sk-font-btn"
            title="缩小字号"
            disabled={note.fontSize <= 12}
            onClick={() => adjustFontSize(note.fontSize - 1)}
          >
            A-
          </button>
          <button
            type="button"
            class="sk-fmt-btn sk-font-btn"
            title="放大字号"
            disabled={note.fontSize >= 22}
            onClick={() => adjustFontSize(note.fontSize + 1)}
          >
            A+
          </button>
        </footer>
      )}

      {hud && <div class="sk-toast">{hud}</div>}

      <ResizeEdges
        edges={edges}
        collapsed={!!note.collapsed}
        onStart={() => setResizing(true)}
        onDone={() => setResizing(false)}
      />
    </div>
  );
}

function ResizeEdges({
  edges,
  collapsed,
  onStart,
  onDone,
}: {
  edges: readonly string[];
  collapsed: boolean;
  onStart: () => void;
  onDone: () => void;
}) {
  const drag = useRef<{
    pointer: number;
    edge: string;
    x: number;
    y: number;
    dx: number;
    dy: number;
    lastDx: number;
    lastDy: number;
    inFlight: boolean;
    dirty: boolean;
    ready?: Promise<void>;
    pending?: Promise<void>;
  }>();

  const flush = (d: NonNullable<typeof drag.current>) => {
    if (d.inFlight || !d.ready) return;
    if (d.dx === d.lastDx && d.dy === d.lastDy) {
      d.dirty = false;
      return;
    }
    d.inFlight = true;
    d.dirty = false;
    const sx = d.dx;
    const sy = d.dy;
    d.lastDx = sx;
    d.lastDy = sy;
    const step = (d.pending ?? d.ready).then(() => Sticky.resizeMove(d.edge, sx, sy));
    d.pending = step;
    void step.finally(() => {
      d.inFlight = false;
      if (drag.current === d && d.dirty) flush(d);
    });
  };

  return (
    <>
      {edges.map((edge) => (
        <div
          key={edge}
          class={`sk-edge is-${edge}${collapsed ? " is-collapsed" : ""}`}
          onPointerDown={(e) => {
            if (e.button !== 0) return;
            e.stopPropagation();
            (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
            onStart();
            const ready = Sticky.resizeStart();
            drag.current = {
              pointer: e.pointerId,
              edge,
              x: e.screenX,
              y: e.screenY,
              dx: 0,
              dy: 0,
              lastDx: 0,
              lastDy: 0,
              inFlight: false,
              dirty: false,
              ready,
              pending: ready,
            };
          }}
          onPointerMove={(e) => {
            const d = drag.current;
            if (!d || d.pointer !== e.pointerId) return;
            const dx = Math.round(e.screenX - d.x);
            const dy = Math.round(e.screenY - d.y);
            if (dx === d.dx && dy === d.dy) return;
            d.dx = dx;
            d.dy = dy;
            d.dirty = true;
            if (!d.inFlight) flush(d);
          }}
          onPointerUp={() => {
            const d = drag.current;
            drag.current = undefined;
            onDone();
            if (d?.pending) {
              void d.pending.finally(() => void Sticky.resizeEnd(true));
            }
          }}
          onPointerCancel={() => {
            const d = drag.current;
            drag.current = undefined;
            onDone();
            if (d?.pending) {
              void d.pending.finally(() => void Sticky.resizeEnd(false));
            }
          }}
        />
      ))}
    </>
  );
}

void Promise.all([Launcher.info(), Launcher.config()]).then(([info, config]) => {
  applyAppearance(config, info);
  document.documentElement.style.background = "transparent";
  events.configChanged.on((c) => applyAppearance(c, info));
});
render(<App />, document.getElementById("app")!);
