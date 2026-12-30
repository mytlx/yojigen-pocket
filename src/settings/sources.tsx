import { useEffect, useState } from "preact/hooks";
import { Catalog, Settings, type KeywordConflict, type ModuleInfo } from "../mygo";
import { Icon } from "../shared/icons";
import type { SectionProps } from "./app";
import { EverythingPath } from "./pathcombo";
import { Button, NumberInput, Row, Section, Slider, Text, Toggle } from "./ui";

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
  clipboard: { section: "clipboard", label: "剪贴板设置 →" },
  files: { panel: "files", label: "参数设置 ↓" },
};

/**
 * 搜索来源：搜索框里的结果从哪些内置模块来、各自的前缀和排序，以及文件搜索的存储参数。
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

  return (
    <>
      <Section title="搜索来源" description="配置来源开关、专属前缀（空格分隔）与排序权重" help="前缀是来源的专属入口，例如输入「cb 关键词」只搜剪贴板。">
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
        <Section title="已关闭的内部来源" description="功能、扩展、脚本各自的开关在道具库和扩展里">
          {offInternal.map((m) => (
            <Row key={m.id} label={m.title} description={m.description}>
              <Button onClick={() => update((x) => (x.modules[m.id]!.enabled = true))}>恢复</Button>
            </Row>
          ))}
        </Section>
      )}

      <Section title="结果排序与数量">
        <Row label="最多显示" description="单次查询最多返回条数">
          <NumberInput value={config.maxResults} min={10} max={200} onChange={(v) => update((x) => (x.maxResults = v))} />
        </Row>
        <Row label="使用习惯的半衰期" description="多久未用后排序加分减半">
          <Slider value={config.halfLifeDays} min={1} max={90} unit=" 天" onChange={(v) => update((x) => (x.halfLifeDays = v))} />
        </Row>
      </Section>

      <div id="source-panel-files" class={focusTarget === "files" ? "ct-focus-panel" : undefined}>
        <Section
          title="文件搜索"
          description={
            info.platform === "windows"
              ? "优先使用 Everything（es.exe），未安装时搜下方目录"
              : "优先使用系统 Spotlight，不可用时搜下方目录"
          }
        >
        {info.platform === "windows" && (
          <Row label="es.exe 路径" description="留空自动查找，也可选择或手动填写">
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
