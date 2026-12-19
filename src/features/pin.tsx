import type { ComponentChildren } from "preact";
import { useEffect, useRef, useState } from "preact/hooks";
import { PinOff, X } from "lucide-preact";
import { Pin, Settings, events, type PinConfig, type PinState, type PinnedWindow, type RunningApp } from "../mygo";
import { Icon } from "../shared/icons";
import { formatAccelerator } from "../shared/theme";
import { Hotkey } from "../settings/ui";
import "../settings/settings.css";
import { Num } from "./clicker";
import { Btn, Seg, Toggle } from "./ui";
import type { FeatureProps } from "./types";
import "./pin/style.css";

/** Windows 默认的蓝色：读不到系统强调色时用。 */
const fallbackAccent = "#0078d4";
/** 常用的几种边框颜色，点一下就换。 */
export const pinSwatches = ["#0078d4", "#e81123", "#ff8c00", "#ffb900", "#10893e", "#00b7c3", "#8764b8", "#e3008c"];

/** #rrggbb 加上不透明度（0–100）变成 rgba()。 */
export function pinRGBA(hex: string, opacity: number) {
  const m = /^#?([0-9a-f]{6})$/i.exec(hex.trim());
  const v = parseInt(m ? m[1]! : fallbackAccent.slice(1), 16);
  return `rgba(${(v >> 16) & 255}, ${(v >> 8) & 255}, ${v & 255}, ${Math.min(Math.max(opacity, 0), 100) / 100})`;
}

/** 预览：一个假的窗口，外面按设置画上边框（和真的边框一样画在窗口外面一圈）。 */
function Preview({ cfg, color }: { cfg: PinConfig; color: string }) {
  const t = Math.min(Math.max(cfg.thickness, 1), 40);
  const ring = cfg.border ? t : 0;
  return (
    <div class="pin-preview" aria-hidden="true">
      <div
        class="pin-preview-frame"
        style={{
          padding: `${ring}px`,
          borderRadius: cfg.rounded ? `${8 + ring}px` : "0",
          boxShadow: cfg.border ? `inset 0 0 0 ${ring}px ${pinRGBA(color, cfg.opacity)}` : "none",
        }}
      >
        <div class="pin-preview-win">
          <div class="pin-preview-title">
            <span />
            <i />
            <i />
            <i />
          </div>
          <div class="pin-preview-body">
            <b />
            <b />
            <b />
          </div>
        </div>
      </div>
    </div>
  );
}

/** 排除的程序：可以从正在运行的程序里挑，也可以直接写进程名。 */
function ExcludeList({ list, onChange }: { list: string[]; onChange: (v: string[]) => void }) {
  const [picking, setPicking] = useState(false);
  const [running, setRunning] = useState<RunningApp[]>([]);
  const [name, setName] = useState("");
  const has = (n: string) => list.some((x) => x.toLowerCase() === n.trim().toLowerCase());
  const add = (n: string) => {
    n = n.trim();
    if (n && !has(n)) onChange([...list, n]);
    setName("");
  };
  return (
    <div class="pin-exclude">
      <div class="st-block-list">
        {list.map((n) => (
          <span class="st-block-item" key={n}>
            {n}
            <button type="button" aria-label={`不再排除${n}`} title="移除" onClick={() => onChange(list.filter((x) => x !== n))}>
              <X size={12} strokeWidth={2.2} />
            </button>
          </span>
        ))}
        <input
          class="ui-input"
          value={name}
          placeholder="进程名，例如 game.exe"
          spellcheck={false}
          autocomplete="off"
          onInput={(e) => setName((e.target as HTMLInputElement).value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && !e.isComposing) add(name);
          }}
        />
        <Btn small disabled={!name.trim() || has(name)} onClick={() => add(name)}>
          添加
        </Btn>
        <Btn
          small
          ghost={!picking}
          onClick={() => {
            if (!picking) void Settings.runningApps().then((r) => setRunning(r ?? []));
            setPicking(!picking);
          }}
        >
          {picking ? "收起" : "从正在运行的程序里选"}
        </Btn>
      </div>
      {picking && (
        <div class="st-add st-block-pick">
          {running.length === 0 && <div class="st-empty">没有读到正在运行的程序，可以在上面直接写进程名。</div>}
          {running.map((a) => (
            <button class="st-found" key={a.path} disabled={has(a.name)} onClick={() => add(a.name)}>
              <img src={a.icon} width={20} height={20} alt="" />
              <span>{a.name}</span>
              <em>{has(a.name) ? "已加入" : a.path}</em>
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

function PinnedList({ windows, hotkey, platform, onUnpin }: { windows: PinnedWindow[]; hotkey: string; platform: string; onUnpin: (id: number) => void }) {
  if (windows.length === 0) {
    return (
      <div class="pin-empty">
        还没有置顶的窗口。
        {hotkey ? (
          <>
            切到要置顶的窗口，按
            <span class="pin-keys">
              {formatAccelerator(hotkey, platform).map((k) => (
                <kbd key={k}>{k}</kbd>
              ))}
            </span>
            。
          </>
        ) : (
          "先在左边设一个快捷键。"
        )}
      </div>
    );
  }
  return (
    <ul class="pin-list">
      {windows.map((w) => (
        <li key={w.id} class="pin-item">
          <Icon icon={w.icon || "svg:app-window"} size={26} />
          <span class="pin-item-text">
            <b title={w.title}>{w.title || "（没有标题）"}</b>
            <em>{w.app}</em>
          </span>
          <button type="button" class="pin-item-off" title="取消置顶" aria-label={`取消置顶${w.title}`} onClick={() => onUnpin(w.id)}>
            <PinOff size={14} />
          </button>
        </li>
      ))}
    </ul>
  );
}

/** 设置的一行：左边是名字，右边一列放控件，放不下换行时还对齐在这一列。 */
function Row({ label, top, children }: { label: string; top?: boolean; children: ComponentChildren }) {
  return (
    <div class={`fx-row pin-row${top ? " is-top" : ""}`}>
      <label>{label}</label>
      <div class="pin-ctl">{children}</div>
    </div>
  );
}

/** 窗口置顶（Windows）：快捷键、边框的样子、排除的程序，以及现在置顶了哪些窗口。 */
export function PinPage({ ctx }: FeatureProps) {
  const [state, setState] = useState<PinState | null>(null);
  const [cfg, setCfg] = useState<PinConfig | null>(null);
  const [conflict, setConflict] = useState("");
  const timer = useRef<ReturnType<typeof setTimeout>>();
  const pending = useRef<PinConfig | null>(null); // 还在等防抖、没存出去的设置

  const load = () =>
    Pin.state().then((s) => {
      setState(s);
      setCfg(s.config);
    });
  useEffect(() => {
    void load();
    const off = events.pinChanged.on((list) => setState((s) => (s ? { ...s, windows: list ?? [] } : s)));
    return () => {
      off();
      clearTimeout(timer.current);
      // 改完马上离开页面：还没到时间的那次保存现在就存，不然最后一次修改会丢。
      const last = pending.current;
      pending.current = null;
      if (last) void Pin.save(last).catch((e: Error) => ctx.toast(e.message, true));
    };
  }, []);

  const update = (patch: Partial<PinConfig>) => {
    if (!cfg) return;
    const next = { ...cfg, ...patch };
    setCfg(next);
    pending.current = next;
    clearTimeout(timer.current);
    timer.current = setTimeout(async () => {
      pending.current = null;
      try {
        const msg = await Pin.save(next);
        setConflict(msg);
        const s = await Pin.state();
        setState(s);
        if (msg) setCfg((c) => (c ? { ...c, hotkey: s.config.hotkey } : c)); // 撞了的快捷键没存，退回原来的
      } catch (e) {
        ctx.toast((e as Error).message, true);
      }
    }, 250);
  };
  if (!cfg || !state) return <div class="fx-page fx-loading"><span class="ui-spinner" /></div>;

  const accent = state.accent || fallbackAccent;
  const custom = cfg.color !== "";
  const color = custom ? cfg.color : accent;
  const hotkeyNote = conflict || (state.error ? `注册失败：${state.error}` : "");
  const unpin = (id: number) => void Pin.unpin(id).catch((e: Error) => ctx.toast(e.message, true));

  return (
    <div class="fx-page fx-pin">
      {ctx.platform !== "windows" && <div class="fx-banner is-warn">只有 Windows 能把别的程序的窗口固定在最上面，这里只能看看设置。</div>}
      <div class="pin-body fx-grow-1">
        <div class="fx-out fx-scroll fx-form pin-form">
          <Row label="快捷键">
            <Hotkey value={cfg.hotkey} platform={ctx.platform} clearable placeholder="点击设置" onChange={(v) => update({ hotkey: v })} />
            <span class="fx-meta">{hotkeyNote ? <span class="fx-error-text">{hotkeyNote}</span> : "按一下置顶前台窗口，再按一下取消"}</span>
          </Row>
          <Row label="边框">
            <Toggle checked={cfg.border} label="显示边框" onChange={(v) => update({ border: v })} />
            <span class="fx-meta">在置顶的窗口四周画一圈，一眼看出哪个是置顶的</span>
          </Row>
          {cfg.border && (
            <>
              <Row label="颜色">
                <Seg
                  value={custom ? "custom" : "accent"}
                  options={[{ value: "accent", label: "跟随系统强调色" }, { value: "custom", label: "自定义" }]}
                  onChange={(v) => update({ color: v === "custom" ? (custom ? cfg.color : accent) : "" })}
                />
                {custom ? (
                  <span class="pin-colors">
                    {pinSwatches.map((c) => (
                      <button
                        type="button"
                        key={c}
                        class={`pin-swatch${c === cfg.color ? " is-on" : ""}`}
                        style={{ background: c }}
                        title={c}
                        aria-label={`边框颜色 ${c}`}
                        onClick={() => update({ color: c })}
                      />
                    ))}
                    <label class={`pin-swatch pin-picker${pinSwatches.includes(cfg.color) ? "" : " is-on"}`} title="自己调颜色">
                      <input
                        type="color"
                        value={cfg.color}
                        aria-label="自己调边框颜色"
                        onInput={(e) => update({ color: (e.target as HTMLInputElement).value.toLowerCase() })}
                      />
                    </label>
                  </span>
                ) : (
                  <span class="fx-inline">
                    <span class="pin-swatch is-static" style={{ background: accent }} /> {accent}
                  </span>
                )}
              </Row>
              <Row label="粗细">
                <input class="pin-range" type="range" min={1} max={20} value={Math.min(cfg.thickness, 20)} aria-label="边框粗细" onInput={(e) => update({ thickness: Number((e.target as HTMLInputElement).value) })} />
                <Num value={cfg.thickness} min={1} max={40} width={52} unit="像素" onChange={(v) => update({ thickness: v })} />
              </Row>
              <Row label="不透明度">
                <input class="pin-range" type="range" min={10} max={100} step={5} value={cfg.opacity} aria-label="边框不透明度" onInput={(e) => update({ opacity: Number((e.target as HTMLInputElement).value) })} />
                <Num value={cfg.opacity} min={10} max={100} width={52} unit="%" onChange={(v) => update({ opacity: v })} />
              </Row>
              <Row label="圆角">
                <Toggle checked={cfg.rounded} label="圆角边框" onChange={(v) => update({ rounded: v })} />
                <span class="fx-meta">Windows 11 上跟着窗口的圆角画；最大化的窗口画在里面一圈</span>
              </Row>
            </>
          )}
          <Row label="提示音">
            <Toggle checked={cfg.sound} label="提示音" onChange={(v) => update({ sound: v })} />
            <span class="fx-meta">置顶和取消时各响一声</span>
          </Row>
          <Row label="排除的程序" top>
            <span class="fx-meta">这些程序的窗口按了快捷键也不置顶，例如全屏游戏</span>
            <ExcludeList list={cfg.exclude ?? []} onChange={(v) => update({ exclude: v })} />
          </Row>
        </div>
        <aside class="pin-side">
          <Preview cfg={cfg} color={color} />
          <div class="pin-side-head">
            <b>现在置顶的窗口</b>
            {state.windows.length > 1 && (
              <Btn small ghost onClick={() => void Pin.unpinAll()}>
                全部取消
              </Btn>
            )}
          </div>
          <PinnedList windows={state.windows} hotkey={cfg.hotkey} platform={ctx.platform} onUnpin={unpin} />
          {!state.admin && ctx.platform === "windows" && (
            <p class="pin-note">以管理员身份运行的窗口（任务管理器、一些游戏）要 Pocket 也以管理员身份运行才能置顶。</p>
          )}
        </aside>
      </div>
    </div>
  );
}
