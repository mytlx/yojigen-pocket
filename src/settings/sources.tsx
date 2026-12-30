import { useEffect, useState } from "preact/hooks";
import { Catalog, Settings, type KeywordConflict, type ModuleInfo } from "../mygo";
import { Icon } from "../shared/icons";
import type { SectionProps } from "./app";
import { EverythingPath } from "./pathcombo";
import { Button, NumberInput, Row, Section, Segmented, Slider, Text, Toggle } from "./ui";

const weights = [
  { value: 0.5, label: "最低" },
  { value: 0.7, label: "较低" },
  { value: 1, label: "标准" },
  { value: 1.3, label: "较高" },
];

/** 显示离权重最近的档位。配置文件里可以写任意数值，没动过就不会被改掉。 */
function nearestWeight(value: number) {
  return weights.reduce((best, w) => (Math.abs(w.value - value) < Math.abs(best.value - value) ? w : best)).value;
}

const sourceEditors: Record<string, { section?: string; panel?: string; label: string }> = {
  snippets: { section: "snippets", label: "管理片段 →" },
  web: { section: "web", label: "管理条目 →" },
  clipboard: { panel: "clipboard", label: "参数设置 ↓" },
  files: { panel: "files", label: "参数设置 ↓" },
};

const maskRuleOptions = [
  { id: "api_key", label: "密钥 / Token" },
  { id: "jwt", label: "JWT 令牌" },
  { id: "otp", label: "验证码" },
  { id: "bank_card", label: "银行卡 / IBAN" },
  { id: "id_card", label: "身份证 / 证件" },
  { id: "phone", label: "手机号" },
];

/**
 * 搜索来源：搜索框里的结果从哪些内置模块来、各自的前缀和排序，以及剪贴板历史与文件搜索的存储参数。
 */
export function Sources({ info, config, update, arg, navigate }: SectionProps) {
  const [focusTarget, setFocusTarget] = useState(arg);
  const [modules, setModules] = useState<ModuleInfo[]>([]);
  useEffect(() => {
    void Settings.modules().then(setModules);
  }, []);
  useEffect(() => {
    setFocusTarget(arg);
  }, [arg]);
  const scrollToTarget = (target: string) => {
    setFocusTarget(target);
    const el =
      document.getElementById(`source-panel-${target}`) ??
      document.getElementById(`source-row-${target}`);
    el?.scrollIntoView({ block: "center", behavior: "smooth" });
  };
  useEffect(() => {
    if (!focusTarget) return;
    const t = setTimeout(() => scrollToTarget(focusTarget), 70);
    return () => clearTimeout(t);
  }, [focusTarget, modules.length]);

  const shown = modules.filter((m) => !m.internal);
  // 老配置里被关掉的内部来源：表里没有它们，这里给一个恢复的地方。
  const offInternal = modules.filter((m) => m.internal && config.modules[m.id] && !config.modules[m.id]!.enabled);
  // 前缀和别的功能的关键词撞了的话，在下面提示一句。改完稍等一下（等配置保存）再查。
  const [conflicts, setConflicts] = useState<Record<string, KeywordConflict[]>>({});
  const prefixes = Object.values(config.modules).map((m) => `${m.prefix}/${m.enabled}`).join("|");
  useEffect(() => {
    const t = setTimeout(() => void Catalog.conflicts().then((c) => setConflicts(c ?? {})), 500);
    return () => clearTimeout(t);
  }, [prefixes]);

  const c = config.clipboard;
  return (
    <>
      <Section description="关掉不用的来源；前缀是它的专属入口，比如输入「cb 关键词」只搜剪贴板。一个来源可以有多个前缀，用空格隔开。">
        <div class="st-table-head st-modules-grid">
          <span>来源</span>
          <span>前缀</span>
          <span>全局搜索</span>
          <span>排序</span>
          <span>启用</span>
        </div>
        {shown.map((m) => {
          const mod = config.modules[m.id];
          if (!mod) return null;
          const isPaths = m.id === "paths";
          const isScopedOnly = m.id === "knowledge";
          const hasPrefix = !isPaths && mod.prefix.trim().length > 0;
          const unreachable = mod.enabled && !hasPrefix && !mod.global && !isScopedOnly;
          const scopedNoPrefix = isScopedOnly && mod.enabled && !hasPrefix;
          const lockGlobal = isScopedOnly || (mod.global && (isPaths || !hasPrefix));
          const editor = sourceEditors[m.id];
          const focused = focusTarget === m.id;
          return (
            <div
              id={`source-row-${m.id}`}
              class={`st-table-row st-modules-grid${mod.enabled ? "" : " is-off"}${focused ? " is-focus" : ""}`}
              key={m.id}
            >
              <div class="st-module-name">
                <Icon icon={m.icon} size={28} />
                <div>
                  <div class="st-row-title-line">
                    <span class="st-row-label">{m.title}</span>
                    {editor && (
                      <button
                        type="button"
                        class="st-pill-link"
                        onClick={() => (editor.section ? navigate(editor.section) : editor.panel && scrollToTarget(editor.panel))}
                      >
                        {editor.label}
                      </button>
                    )}
                  </div>
                  <div class="st-row-desc">{m.description}</div>
                  {unreachable && (
                    <div class="st-row-desc st-warn-text">
                      未设置前缀且关闭了全局搜索，当前无法通过搜索框触发此来源
                    </div>
                  )}
                  {scopedNoPrefix && (
                    <div class="st-row-desc st-warn-text">
                      未设置前缀，当前仅可通过搜索「{m.title}」进入
                    </div>
                  )}
                  {(conflicts[`module:${m.id}`] ?? []).map((c) => (
                    <div class="st-row-desc st-warn-text" key={c.keyword}>
                      前缀 {c.keyword} 和「{c.with.join("」「")}」的关键词重复了
                    </div>
                  ))}
                </div>
              </div>
              {isPaths ? (
                <span class="st-syntax-tag" title="输入以 /、~ 或盘符开头的路径时自动触发">/ ~ C:\</span>
              ) : (
                <Text
                  value={mod.prefix}
                  mono
                  placeholder="无"
                  onChange={(v) =>
                    update((x) => {
                      const nextPrefix = v.trim().split(/[\s,，]+/).filter(Boolean).join(" ");
                      x.modules[m.id]!.prefix = nextPrefix;
                      if (!nextPrefix && !isScopedOnly) x.modules[m.id]!.global = true;
                    })
                  }
                />
              )}
              <Toggle
                label={`${m.title}参与全局搜索`}
                checked={isScopedOnly ? false : mod.global}
                disabled={lockGlobal}
                title={
                  isScopedOnly
                    ? "个人内容聚合自笔记、片段与剪贴板（它们各自已参与全局搜索），仅通过前缀或入口触发"
                    : isPaths
                      ? "路径浏览按路径语法自动识别，需保持全局搜索开启"
                      : lockGlobal
                        ? "未设置专属前缀时需保持全局搜索开启，否则无法触发"
                        : undefined
                }
                onChange={(v) => update((x) => (x.modules[m.id]!.global = v))}
              />
              <select
                class="st-select"
                aria-label={`${m.title}排序权重`}
                value={String(nearestWeight(mod.weight))}
                onChange={(e) => update((x) => (x.modules[m.id]!.weight = Number((e.target as HTMLSelectElement).value)))}
              >
                {weights.map((w) => (
                  <option key={w.value} value={String(w.value)}>
                    {w.label}
                  </option>
                ))}
              </select>
              <Toggle label={`启用${m.title}`} checked={mod.enabled} onChange={(v) => update((x) => (x.modules[m.id]!.enabled = v))} />
            </div>
          );
        })}
      </Section>

      {offInternal.length > 0 && (
        <Section title="已关闭的内部来源" description="这些来源不在上面的表里：功能、扩展、脚本各自的开关在道具库和扩展里。整个关掉的话，它们下面的所有项都搜不到。">
          {offInternal.map((m) => (
            <Row key={m.id} label={m.title} description={m.description}>
              <Button onClick={() => update((x) => (x.modules[m.id]!.enabled = true))}>恢复</Button>
            </Row>
          ))}
        </Section>
      )}

      <Section title="结果排序与数量">
        <Row label="最多显示" description="一次查询最多列出多少条">
          <NumberInput value={config.maxResults} min={10} max={200} onChange={(v) => update((x) => (x.maxResults = v))} />
        </Row>
        <Row label="使用习惯的半衰期" description="多久没用，一个结果的排序加分就减半">
          <Slider value={config.halfLifeDays} min={1} max={90} unit=" 天" onChange={(v) => update((x) => (x.halfLifeDays = v))} />
        </Row>
      </Section>

      <div id="source-panel-clipboard" class={focusTarget === "clipboard" ? "ct-focus-panel" : undefined}>
        <Section title="剪贴板历史" description="所有内容只保存在这台电脑上。带有「不要记录」标记的内容（密码管理器复制的密码）不会入库。">
        <Row label="打开方式" description="贴边抽屉和光标附近以独立快捷浮窗唤出，不会顶掉主窗口里的翻译等页面">
          <Segmented
            value={c.windowMode || "panel"}
            options={[
              { value: "panel", label: "主窗口" },
              { value: "drawer-right", label: "右侧贴边" },
              { value: "drawer-left", label: "左侧贴边" },
              { value: "caret", label: "光标附近" },
            ]}
            onChange={(v) => update((x) => (x.clipboard.windowMode = v))}
          />
        </Row>
        <Row label="点击条目" description="控制鼠标单击剪贴板卡片时的行为">
          <Segmented
            value={c.clickAction || "double"}
            options={[
              { value: "double", label: "双击粘贴" },
              { value: "single", label: "单击粘贴" },
            ]}
            onChange={(v) => update((x) => (x.clipboard.clickAction = v))}
          />
        </Row>
        <Row label="粘贴后自动隐藏" description="关闭后贴边抽屉和光标浮窗在粘贴后保持显示，也可点右上角图钉临时钉住">
          <Toggle label="粘贴后自动隐藏" checked={c.hideAfterPaste} onChange={(v) => update((x) => (x.clipboard.hideAfterPaste = v))} />
        </Row>
        <Row label="最多保留">
          <span class="st-inline">
            <NumberInput value={c.maxItems} min={10} max={10000} onChange={(v) => update((x) => (x.clipboard.maxItems = v))} /> 条
          </span>
        </Row>
        <Row label="保留时间">
          <span class="st-inline">
            <NumberInput value={c.maxDays} min={1} max={3650} onChange={(v) => update((x) => (x.clipboard.maxDays = v))} /> 天
          </span>
        </Row>
        <Row label="记录图片">
          <Toggle label="记录图片" checked={c.images} onChange={(v) => update((x) => (x.clipboard.images = v))} />
        </Row>
        <Row label="暂停记录" description="手动开关；开启后不再记录新复制的内容">
          <Toggle label="暂停记录" checked={!!c.paused} onChange={(v) => update((x) => (x.clipboard.paused = v))} />
        </Row>
        <Row label="敏感内容自动打码" description="仅打码界面显示，回车粘贴或复制仍是原始内容；单条也可单独开关">
          <Toggle label="敏感内容自动打码" checked={c.maskSensitive} onChange={(v) => update((x) => (x.clipboard.maskSensitive = v))} />
        </Row>
        {c.maskSensitive && (
          <Row label="自动打码类型" description="按需勾选需要识别并打码的敏感内容">
            <span class="st-inline" style={{ flexWrap: "wrap", gap: "6px", justifyContent: "flex-end", maxWidth: "360px" }}>
              {maskRuleOptions.map((r) => {
                const on = (c.maskRules ?? []).includes(r.id);
                return (
                  <button
                    key={r.id}
                    type="button"
                    class={`st-pill-link${on ? " is-on" : ""}`}
                    style={on ? { background: "rgba(var(--accent-rgb), 0.16)", color: "var(--accent)", borderColor: "rgba(var(--accent-rgb), 0.4)" } : { opacity: 0.6 }}
                    onClick={() =>
                      update((x) => {
                        const set = new Set(x.clipboard.maskRules ?? []);
                        if (set.has(r.id)) set.delete(r.id);
                        else set.add(r.id);
                        x.clipboard.maskRules = [...set];
                      })
                    }
                  >
                    {r.label}
                  </button>
                );
              })}
            </span>
          </Row>
        )}
        <Row label="不记录这些应用" description="逗号分隔，填应用名称">
          <Text
            width={280}
            value={c.ignoreApps.join(", ")}
            onChange={(v) => update((x) => (x.clipboard.ignoreApps = v.split(/[,，]/).map((s) => s.trim()).filter(Boolean)))}
          />
        </Row>
          <Row label="清空历史" description="收藏的内容会保留">
            <Button danger onClick={() => void Settings.clearClipboard()}>清空</Button>
          </Row>
        </Section>
      </div>

      <div id="source-panel-files" class={focusTarget === "files" ? "ct-focus-panel" : undefined}>
        <Section
          title="文件搜索"
        description={
          info.platform === "windows"
            ? "优先使用 Everything（需要安装 Everything 和 ES 命令行工具 es.exe），支持它的全部搜索语法。没有安装时，只搜下面这些目录。"
            : "使用系统的 Spotlight 搜索。"
        }
      >
        {info.platform === "windows" && (
          <Row label="es.exe 路径" description="留空自动查找。可以从找到的 es.exe 里选，也可以浏览或直接写">
            <EverythingPath config={config} update={update} />
          </Row>
        )}
          <Row label={info.platform === "windows" ? "备用搜索目录" : "Spotlight 不可用时搜索的目录"} description="逗号分隔">
            <Text
              width={280}
              mono
              value={config.files.roots.join(", ")}
              onChange={(v) => update((x) => (x.files.roots = v.split(/[,，]/).map((s) => s.trim()).filter(Boolean)))}
            />
          </Row>
        </Section>
      </div>
    </>
  );
}
