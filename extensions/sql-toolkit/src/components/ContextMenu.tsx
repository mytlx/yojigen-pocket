import { createContext, type ComponentChildren } from "preact";
import {
  useCallback,
  useContext,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from "preact/hooks";
import {
  BookmarkPlus,
  Check,
  ChevronRight,
  ClipboardPaste,
  Code2,
  Copy,
  Eraser,
  FileDown,
  Minimize2,
  Scissors,
  TextSelect,
  Wand2,
} from "lucide-preact";
import type { Dialect } from "../core/dialect";
import { formatSqlSafe, minifySql, transformSqlCodeOrXml } from "../core/logAndDdl";
import type { ToolkitCtx } from "../host";

export type MenuEntry =
  | {
      kind?: "item";
      label: string;
      icon?: ComponentChildren;
      hint?: string;
      danger?: boolean;
      current?: boolean;
      disabled?: boolean;
      onClick: () => void;
    }
  | { kind: "sep" }
  | { kind: "label"; text: string }
  | {
      kind: "sub";
      label: string;
      icon?: ComponentChildren;
      disabled?: boolean;
      items: Exclude<MenuEntry, { kind: "sub" }>[];
    };

interface MenuState {
  x: number;
  y: number;
  items: MenuEntry[];
}

interface ContextMenuApi {
  open: (e: MouseEvent, items: MenuEntry[]) => void;
  close: () => void;
}

const CtxMenuContext = createContext<ContextMenuApi>({
  open: () => undefined,
  close: () => undefined,
});

export function useContextMenu(): ContextMenuApi {
  return useContext(CtxMenuContext);
}

function FloatingMenu({
  state,
  onClose,
}: {
  state: MenuState;
  onClose: () => void;
}) {
  const boxRef = useRef<HTMLDivElement>(null);
  const subRef = useRef<HTMLDivElement>(null);
  const rowRefs = useRef<Record<number, HTMLDivElement | null>>({});
  const [place, setPlace] = useState({ left: state.x, top: state.y });
  const [activeSub, setActiveSub] = useState<number | null>(null);
  const [subPlace, setSubPlace] = useState({ left: 0, top: 0 });
  const subTimer = useRef<ReturnType<typeof setTimeout>>();

  useLayoutEffect(() => {
    const el = boxRef.current;
    if (!el) return;
    const r = el.getBoundingClientRect();
    const margin = 6;
    let left = state.x;
    let top = state.y;
    if (left + r.width > window.innerWidth - margin) {
      left = Math.max(margin, window.innerWidth - r.width - margin);
    }
    if (top + r.height > window.innerHeight - margin) {
      top = Math.max(margin, window.innerHeight - r.height - margin);
    }
    setPlace({ left: Math.round(left), top: Math.round(top) });
    setActiveSub(null);
  }, [state]);

  useLayoutEffect(() => {
    if (activeSub === null) return;
    const trigger = rowRefs.current[activeSub];
    const sub = subRef.current;
    if (!trigger || !sub) return;
    const tr = trigger.getBoundingClientRect();
    const sr = sub.getBoundingClientRect();
    const margin = 6;
    let left = tr.right + 4;
    if (left + sr.width > window.innerWidth - margin) {
      left = Math.max(margin, tr.left - sr.width - 4);
    }
    let top = tr.top - 4;
    if (top + sr.height > window.innerHeight - margin) {
      top = Math.max(margin, window.innerHeight - sr.height - margin);
    }
    setSubPlace({ left: Math.round(left), top: Math.round(top) });
  }, [activeSub]);

  useEffect(() => {
    const onDown = (e: MouseEvent) => {
      const target = e.target as Node | null;
      if (boxRef.current?.contains(target) || subRef.current?.contains(target)) {
        return;
      }
      onClose();
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        onClose();
      }
    };
    document.addEventListener("mousedown", onDown, true);
    document.addEventListener("keydown", onKey, true);
    document.addEventListener("wheel", onClose, true);
    window.addEventListener("blur", onClose);
    return () => {
      clearTimeout(subTimer.current);
      document.removeEventListener("mousedown", onDown, true);
      document.removeEventListener("keydown", onKey, true);
      document.removeEventListener("wheel", onClose, true);
      window.removeEventListener("blur", onClose);
    };
  }, [onClose]);

  const enterSub = (idx: number | null) => {
    clearTimeout(subTimer.current);
    subTimer.current = setTimeout(() => setActiveSub(idx), idx === null ? 90 : 30);
  };

  const run = (fn: () => void) => () => {
    onClose();
    fn();
  };

  const activeSubEntry =
    activeSub !== null && state.items[activeSub]?.kind === "sub"
      ? (state.items[activeSub] as Extract<MenuEntry, { kind: "sub" }>)
      : null;

  return (
    <>
      <div
        ref={boxRef}
        role="menu"
        class="sq-ctx-menu"
        style={{ left: `${place.left}px`, top: `${place.top}px` }}
        onContextMenu={(e) => {
          e.preventDefault();
          e.stopPropagation();
        }}
      >
        {state.items.map((item, idx) => {
          if (item.kind === "sep") {
            return <div class="sq-ctx-sep" key={idx} />;
          }
          if (item.kind === "label") {
            return (
              <div class="sq-ctx-label" key={idx}>
                {item.text}
              </div>
            );
          }
          if (item.kind === "sub") {
            return (
              <div
                key={idx}
                ref={(el) => {
                  rowRefs.current[idx] = el;
                }}
                onMouseEnter={() => !item.disabled && enterSub(idx)}
                onMouseLeave={() => enterSub(null)}
              >
                <button
                  type="button"
                  role="menuitem"
                  disabled={item.disabled}
                  class={`sq-ctx-item${activeSub === idx ? " is-hover" : ""}`}
                >
                  <span class="sq-ctx-icon">{item.icon}</span>
                  <span class="sq-ctx-text">{item.label}</span>
                  <ChevronRight size={13} class="sq-ctx-arrow" />
                </button>
              </div>
            );
          }
          return (
            <button
              type="button"
              role="menuitem"
              key={idx}
              disabled={item.disabled}
              class={`sq-ctx-item${item.danger ? " is-danger" : ""}${item.current ? " is-current" : ""}`}
              onMouseEnter={() => enterSub(null)}
              onClick={run(item.onClick)}
            >
              <span class="sq-ctx-icon">{item.icon}</span>
              <span class="sq-ctx-text">{item.label}</span>
              {item.hint && <kbd class="sq-ctx-kbd">{item.hint}</kbd>}
              {item.current && <Check size={13} class="sq-ctx-check" />}
            </button>
          );
        })}
      </div>

      {activeSubEntry && (
        <div
          ref={subRef}
          role="menu"
          class="sq-ctx-menu sq-ctx-submenu"
          style={{ left: `${subPlace.left}px`, top: `${subPlace.top}px` }}
          onMouseEnter={() => clearTimeout(subTimer.current)}
          onMouseLeave={() => enterSub(null)}
          onContextMenu={(e) => {
            e.preventDefault();
            e.stopPropagation();
          }}
        >
          {activeSubEntry.items.map((sub, sIdx) => {
            if (sub.kind === "sep") {
              return <div class="sq-ctx-sep" key={sIdx} />;
            }
            if (sub.kind === "label") {
              return (
                <div class="sq-ctx-label" key={sIdx}>
                  {sub.text}
                </div>
              );
            }
            return (
              <button
                type="button"
                role="menuitem"
                key={sIdx}
                disabled={sub.disabled}
                class={`sq-ctx-item${sub.danger ? " is-danger" : ""}${sub.current ? " is-current" : ""}`}
                onClick={run(sub.onClick)}
              >
                <span class="sq-ctx-icon">{sub.icon}</span>
                <span class="sq-ctx-text">{sub.label}</span>
                {sub.hint && <kbd class="sq-ctx-kbd">{sub.hint}</kbd>}
                {sub.current && <Check size={13} class="sq-ctx-check" />}
              </button>
            );
          })}
        </div>
      )}
    </>
  );
}

export function ContextMenuProvider({ children }: { children: ComponentChildren }) {
  const [menu, setMenu] = useState<MenuState | null>(null);

  const close = useCallback(() => setMenu(null), []);
  const open = useCallback((e: MouseEvent, items: MenuEntry[]) => {
    e.preventDefault();
    e.stopPropagation();
    const cleaned = collapseSeparators(items);
    if (cleaned.length === 0) {
      setMenu(null);
      return;
    }
    setMenu({ x: e.clientX, y: e.clientY, items: cleaned });
  }, []);

  return (
    <CtxMenuContext.Provider value={{ open, close }}>
      {children}
      {menu && <FloatingMenu state={menu} onClose={close} />}
    </CtxMenuContext.Provider>
  );
}

function collapseSeparators(items: MenuEntry[]): MenuEntry[] {
  const out: MenuEntry[] = [];
  for (const it of items) {
    if (it.kind === "sep") {
      if (out.length === 0 || out[out.length - 1]?.kind === "sep") continue;
    }
    out.push(it);
  }
  while (out.length > 0 && out[out.length - 1]?.kind === "sep") {
    out.pop();
  }
  return out;
}

// ============================================================================
// 预置通用菜单构造器（输入框 / SQL 只读预览区）
// ============================================================================

export function buildTextInputMenu(opts: {
  el: HTMLInputElement | HTMLTextAreaElement;
  value: string;
  onChange: (next: string) => void;
  ctx: ToolkitCtx;
  extra?: MenuEntry[];
}): MenuEntry[] {
  const { el, value, onChange, ctx, extra } = opts;
  const mod = ctx.platform === "darwin" ? "⌘" : "Ctrl+";
  const start = el.selectionStart ?? value.length;
  const end = el.selectionEnd ?? value.length;
  const selected = start !== end ? value.slice(start, end) : "";
  const isTextarea = el.tagName === "TEXTAREA";
  const editable = !el.disabled && !el.readOnly;

  const items: MenuEntry[] = [
    {
      label: "剪切",
      icon: <Scissors size={13} />,
      hint: `${mod}X`,
      disabled: !editable || !selected,
      onClick: () => {
        void ctx.copySilent(selected);
        const next = value.slice(0, start) + value.slice(end);
        onChange(next);
        requestAnimationFrame(() => {
          el.focus();
          el.setSelectionRange(start, start);
        });
      },
    },
    {
      label: selected ? "复制选中内容" : "复制全部文本",
      icon: <Copy size={13} />,
      hint: `${mod}C`,
      disabled: !value,
      onClick: () => {
        void ctx.copy(selected || value, selected ? "已复制选中内容" : "已复制输入文本");
      },
    },
    {
      label: selected ? "粘贴替换选区" : "粘贴（光标处插入）",
      icon: <ClipboardPaste size={13} />,
      hint: `${mod}V`,
      disabled: !editable,
      onClick: () => {
        void ctx.readClipboard().then((clip) => {
          if (!clip) {
            ctx.toast("剪贴板为空", true);
            return;
          }
          const next = value.slice(0, start) + clip + value.slice(end);
          const caret = start + clip.length;
          onChange(next);
          requestAnimationFrame(() => {
            el.focus();
            el.setSelectionRange(caret, caret);
          });
        });
      },
    },
  ];

  if (editable && value.trim().length > 0) {
    items.push({
      label: "覆盖粘贴（替换全部）",
      icon: <ClipboardPaste size={13} />,
      onClick: () => {
        void ctx.readClipboard().then((clip) => {
          if (!clip) {
            ctx.toast("剪贴板为空", true);
            return;
          }
          onChange(clip);
          requestAnimationFrame(() => el.focus());
        });
      },
    });
    if (isTextarea) {
      items.push({
        label: "追加粘贴（换行追加到末尾）",
        icon: <ClipboardPaste size={13} />,
        onClick: () => {
          void ctx.readClipboard().then((clip) => {
            if (!clip) {
              ctx.toast("剪贴板为空", true);
              return;
            }
            const sep = value.endsWith("\n") ? "" : "\n";
            onChange(value + sep + clip);
          });
        },
      });
    }
  }

  items.push(
    { kind: "sep" },
    {
      label: "全选",
      icon: <TextSelect size={13} />,
      hint: `${mod}A`,
      disabled: !value,
      onClick: () => {
        el.focus();
        el.select();
      },
    },
    {
      label: "清空输入",
      icon: <Eraser size={13} />,
      danger: true,
      disabled: !editable || !value,
      onClick: () => {
        onChange("");
        requestAnimationFrame(() => el.focus());
      },
    },
  );

  if (extra && extra.length > 0) {
    items.push({ kind: "sep" }, ...extra);
  }

  return items;
}

export function buildSqlOutputMenu(opts: {
  text: string;
  dialect: Dialect;
  ctx: ToolkitCtx;
  isSql?: boolean;
  saveFileName?: string;
  onSaveFavorite?: (sql: string) => void;
  extra?: MenuEntry[];
}): MenuEntry[] {
  const { text, dialect, ctx, isSql = true, saveFileName, onSaveFavorite, extra } = opts;
  const sel = (typeof window !== "undefined" ? window.getSelection()?.toString() : "")?.trim() ?? "";
  const hasText = Boolean(text.trim());

  const items: MenuEntry[] = [];
  if (sel) {
    items.push({
      label: "复制选中片段",
      icon: <Copy size={13} />,
      onClick: () => void ctx.copy(sel, "已复制选中片段"),
    });
  }

  items.push({
    label: "复制全部结果",
    icon: <Copy size={13} />,
    disabled: !hasText,
    onClick: () => void ctx.copy(text, "已复制全部结果"),
  });

  if (isSql) {
    items.push(
      {
        label: "单行压缩并复制",
        icon: <Minimize2 size={13} />,
        disabled: !hasText,
        onClick: () => void ctx.copy(minifySql(text), "已复制单行压缩 SQL"),
      },
      {
        label: "SQL 美化格式化并复制",
        icon: <Wand2 size={13} />,
        disabled: !hasText,
        onClick: () => void ctx.copy(formatSqlSafe(text, dialect), "已复制美化后的 SQL"),
      },
      {
        kind: "sub",
        label: "转为代码 / XML 格式复制",
        icon: <Code2 size={13} />,
        disabled: !hasText,
        items: [
          {
            label: "Java 多行拼接字符串",
            onClick: () =>
              void ctx.copy(transformSqlCodeOrXml(text, "java-encode"), "已复制 Java 拼接字符串"),
          },
          {
            label: "Go 反引号原生字符串",
            onClick: () =>
              void ctx.copy(transformSqlCodeOrXml(text, "go-encode"), "已复制 Go 原生字符串"),
          },
          { kind: "sep" },
          {
            label: "MyBatis <![CDATA[ ... ]]> 块",
            onClick: () =>
              void ctx.copy(transformSqlCodeOrXml(text, "xml-cdata"), "已复制 MyBatis CDATA 块"),
          },
          {
            label: "MyBatis XML 转义实体 (&lt; &gt;)",
            onClick: () =>
              void ctx.copy(transformSqlCodeOrXml(text, "xml-escape"), "已复制 MyBatis XML 转义文本"),
          },
        ],
      },
    );
  }

  if (onSaveFavorite || saveFileName) {
    items.push({ kind: "sep" });
    if (onSaveFavorite) {
      items.push({
        label: "存入动态变量收藏夹",
        icon: <BookmarkPlus size={13} />,
        disabled: !hasText,
        onClick: () => onSaveFavorite(text),
      });
    }
    if (saveFileName) {
      items.push({
        label: `另存为 ${saveFileName}…`,
        icon: <FileDown size={13} />,
        disabled: !hasText,
        onClick: () => void ctx.saveAs(saveFileName, text),
      });
    }
  }

  if (extra && extra.length > 0) {
    items.push({ kind: "sep" }, ...extra);
  }

  return items;
}
