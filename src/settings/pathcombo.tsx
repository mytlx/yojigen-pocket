import { ChevronDown, FolderOpen } from "lucide-preact";
import { useEffect, useRef, useState } from "preact/hooks";
import { Settings, type Config, type PathOption } from "../mygo";

/**
 * 像 IDEA 那样的路径框：可以直接写；点右边的箭头，从这台电脑上找到的程序里选；
 * 点文件夹按钮打开选择框浏览，选好的位置填进来。填的不在找到的里面时，列在最前面，标「自定义」。
 */
export function PathCombo({
  value,
  onChange,
  load,
  browse,
  placeholder,
  emptyLabel,
  width = 340,
}: {
  value: string;
  onChange: (v: string) => void;
  /** 找到的程序。每次展开都重新找，装了新的不用重开设置。 */
  load: () => Promise<PathOption[] | null>;
  /** 打开选择框，返回选好的位置；没选返回空。 */
  browse: () => Promise<string>;
  placeholder?: string;
  /** 清空这一项时的说法，比如「用系统默认」「自动查找」。 */
  emptyLabel: string;
  width?: number;
}) {
  const [open, setOpen] = useState(false);
  const [up, setUp] = useState(false);
  const [options, setOptions] = useState<PathOption[] | null>(null);
  const [active, setActive] = useState(-1);
  const box = useRef<HTMLDivElement>(null);
  const current = value.trim();

  const show = () => {
    const r = box.current?.getBoundingClientRect();
    // 下面放不下、上面更宽敞时往上展开（编辑器那一行在页面最下面）。
    setUp(!!r && window.innerHeight - r.bottom < 300 && r.top > window.innerHeight - r.bottom);
    setOpen(true);
    setActive(-1);
    setOptions(null);
    void load().then((list) => setOptions(list ?? []));
  };
  useEffect(() => {
    if (!open) return;
    const outside = (e: MouseEvent) => {
      if (!box.current?.contains(e.target as Node)) setOpen(false);
    };
    window.addEventListener("mousedown", outside, true);
    return () => window.removeEventListener("mousedown", outside, true);
  }, [open]);

  const found = options ?? [];
  const items: PathOption[] = [...(current && options && !found.some((o) => o.path === current) ? [{ name: "自定义", path: current, icon: "" }] : []), ...found];
  const pick = (p: string) => {
    onChange(p);
    setOpen(false);
  };

  return (
    <div class={`st-combo${open ? " is-open" : ""}${up ? " is-up" : ""}`} ref={box} style={{ width: `${width}px` }}>
      <div class="st-combo-field">
        <input
          class="st-input is-mono"
          value={value}
          placeholder={placeholder}
          spellcheck={false}
          autocomplete="off"
          onInput={(e) => onChange((e.target as HTMLInputElement).value)}
          onKeyDown={(e) => {
            if (e.key === "ArrowDown" || e.key === "ArrowUp") {
              e.preventDefault();
              if (!open) return show();
              setActive((i) => Math.max(0, Math.min(items.length - 1, i + (e.key === "ArrowDown" ? 1 : -1))));
            } else if (e.key === "Enter" && open && items[active]) {
              e.preventDefault();
              pick(items[active]!.path);
            } else if (e.key === "Escape" && open) {
              e.preventDefault();
              e.stopPropagation();
              setOpen(false);
            }
          }}
        />
        <button type="button" class="st-combo-btn" title="从找到的程序里选" aria-label="展开找到的程序" onClick={() => (open ? setOpen(false) : show())}>
          <ChevronDown size={15} strokeWidth={1.9} />
        </button>
        <button
          type="button"
          class="st-combo-btn"
          title="浏览…"
          aria-label="浏览"
          onClick={() => {
            setOpen(false);
            void browse().then((p) => p && pick(p));
          }}
        >
          <FolderOpen size={15} strokeWidth={1.9} />
        </button>
      </div>
      {open && (
        <div class="st-combo-menu" role="listbox">
          {options === null && <div class="st-combo-empty">正在查找…</div>}
          {options !== null && items.length === 0 && <div class="st-combo-empty">没有找到。可以点文件夹按钮去选，或者直接写</div>}
          {items.map((o, i) => (
            <button
              type="button"
              role="option"
              key={o.path}
              aria-selected={o.path === current}
              class={`st-combo-item${o.path === current ? " is-current" : ""}${i === active ? " is-active" : ""}`}
              onMouseEnter={() => setActive(i)}
              onClick={() => pick(o.path)}
            >
              {o.icon ? <img src={o.icon} width={18} height={18} alt="" /> : <span class="st-combo-dot" />}
              <span class="st-combo-name">{o.name}</span>
              <em>{o.path}</em>
            </button>
          ))}
          {current && (
            <button type="button" class="st-combo-item is-clear" onClick={() => pick("")}>
              清空，{emptyLabel}
            </button>
          )}
        </div>
      )}
    </div>
  );
}

/** 「默认外部编辑器」：通用页和脚本命令页各有一个，是同一个设置。 */
export function EditorPath({ config, update }: { config: Config; update: (fn: (c: Config) => void) => void }) {
  return (
    <PathCombo
      value={config.editor ?? ""}
      onChange={(v) => update((c) => (c.editor = v))}
      load={() => Settings.detectEditors()}
      browse={() => Settings.pickProgram("选择编辑器")}
      placeholder="系统默认"
      emptyLabel="用系统默认"
    />
  );
}

/** Windows 上 Everything 的命令行工具 es.exe。 */
export function EverythingPath({ config, update }: { config: Config; update: (fn: (c: Config) => void) => void }) {
  return (
    <PathCombo
      value={config.files.everythingPath ?? ""}
      onChange={(v) => update((c) => (c.files.everythingPath = v))}
      load={() => Settings.detectEverything()}
      browse={() => Settings.pickProgram("选择 es.exe")}
      placeholder="自动查找"
      emptyLabel="自动查找"
    />
  );
}
