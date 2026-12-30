import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import { Settings, Snippets as SnippetsAPI, events, type Snippet } from "../mygo";
import { HelpTip } from "../shared/helptip";
import type { SectionProps } from "./app";
import { Button, Row, Section, Segmented, Toggle } from "./ui";

const varChips = [
  { token: "{date}", label: "{date}" },
  { token: "{time}", label: "{time}" },
  { token: "{datetime}", label: "{datetime}" },
  { token: "{date:YYYY-MM-DD}", label: "{date:格式}" },
  { token: "{clipboard}", label: "{clipboard}" },
  { token: "{uuid}", label: "{uuid}" },
  { token: "{input:字段=默认}", label: "{input:…}" },
  { token: "{cursor}", label: "{cursor}" },
];

/** 文本片段：顶部窗口与交互设置，下方左列表右编辑（对应 snippets 目录及子目录文件）。 */
export function Snippets({ config, update, navigate }: SectionProps) {
  const [list, setList] = useState<Snippet[]>([]);
  const [groups, setGroups] = useState<string[]>([]);
  const [filterGroup, setFilterGroup] = useState("");
  const [active, setActive] = useState<string | null>(null);
  const [group, setGroup] = useState("");
  const [name, setName] = useState("");
  const [body, setBody] = useState("");
  const [error, setError] = useState("");
  const [saved, setSaved] = useState(false);
  const bodyRef = useRef<HTMLTextAreaElement>(null);

  const refresh = async () => {
    const [items, gs] = await Promise.all([SnippetsAPI.list("", ""), SnippetsAPI.groups()]);
    const nextList = items ?? [];
    const nextGroups = gs ?? [];
    setList(nextList);
    setGroups(nextGroups);
    if (filterGroup && !nextGroups.includes(filterGroup)) {
      setFilterGroup("");
    }
    return nextList;
  };
  useEffect(() => {
    void refresh().then((items) => {
      if (items[0]) open(items[0]);
    });
    return events.resultsChanged.on(() => void refresh());
  }, []);

  const visibleList = useMemo(
    () => (filterGroup ? list.filter((s) => (s.group ?? "") === filterGroup) : list),
    [list, filterGroup],
  );

  const open = (s: Snippet) => {
    setActive(s.id);
    setGroup(s.group ?? "");
    setName(s.name);
    setBody(s.body);
    setError("");
    setSaved(false);
  };

  const create = () => {
    setActive("");
    setGroup(filterGroup);
    setName("");
    setBody("");
    setError("");
    setSaved(false);
  };

  const save = async () => {
    try {
      const nextID = await SnippetsAPI.save(active ?? "", group, name, body);
      setActive(nextID);
      setError("");
      setSaved(true);
      await refresh();
    } catch (err) {
      setSaved(false);
      setError(err instanceof Error ? err.message : String(err));
    }
  };

  const remove = async () => {
    if (!active) return;
    await SnippetsAPI.delete(active);
    const items = await refresh();
    if (items[0]) open(items[0]);
    else {
      setActive(null);
      setGroup("");
      setName("");
      setBody("");
    }
  };

  const insertVar = (token: string) => {
    const el = bodyRef.current;
    if (!el) {
      setBody((prev) => prev + token);
      setSaved(false);
      return;
    }
    const start = el.selectionStart ?? body.length;
    const end = el.selectionEnd ?? body.length;
    const next = body.slice(0, start) + token + body.slice(end);
    setBody(next);
    setSaved(false);
    requestAnimationFrame(() => {
      el.focus();
      const pos = start + token.length;
      el.setSelectionRange(pos, pos);
    });
  };

  const sCfg = config.snippets;
  const mod = config.modules.snippets;
  return (
    <>
      {mod && !mod.enabled && (
        <div class="st-source-bar">
          <span class="st-warn-text">「文本片段」来源已在搜索来源中停用，当前在主窗口搜不到片段。</span>
          <span class="st-inline">
            <Button onClick={() => update((c) => (c.modules.snippets!.enabled = true))}>启用</Button>
            <button type="button" class="st-pill-link" onClick={() => navigate("sources")}>
              搜索来源设置 →
            </button>
          </span>
        </div>
      )}

      <Section title="窗口与交互" description="控制文本片段面板的唤出形态与粘贴手感">
        <Row label="打开方式" description="贴边抽屉和光标附近以独立浮窗唤出，不顶掉主窗口">
          <Segmented
            value={sCfg?.windowMode || "panel"}
            options={[
              { value: "panel", label: "主窗口" },
              { value: "drawer-right", label: "右侧贴边" },
              { value: "drawer-left", label: "左侧贴边" },
              { value: "caret", label: "光标附近" },
            ]}
            onChange={(v) => update((x) => (x.snippets.windowMode = v))}
          />
        </Row>
        <Row label="点击条目" description="鼠标点击片段卡片时的行为">
          <Segmented
            value={sCfg?.clickAction || "double"}
            options={[
              { value: "double", label: "双击粘贴" },
              { value: "single", label: "单击粘贴" },
            ]}
            onChange={(v) => update((x) => (x.snippets.clickAction = v))}
          />
        </Row>
        <Row label="粘贴后自动隐藏" description="关闭后浮窗粘贴完保持显示，也可点图钉临时钉住">
          <Toggle
            label="粘贴后自动隐藏"
            checked={sCfg?.hideAfterPaste ?? true}
            onChange={(v) => update((x) => (x.snippets.hideAfterPaste = v))}
          />
        </Row>
        <Row label="直达快捷键" description="在快捷键设置中绑定或修改唤出热键">
          <Button onClick={() => navigate("hotkeys", "features:snippets")}>去设置 →</Button>
        </Row>
      </Section>

      <div class="st-snippets">
        <div class="st-snippet-list st-card">
          <div class="st-snippet-toolbar">
            <Button primary onClick={create}>新建</Button>
            <Button onClick={() => void Settings.openFolder("snippets")}>打开目录</Button>
          </div>
          {groups.length > 0 && (
            <div class="st-snippet-group-bar">
              <button
                type="button"
                class={`st-chip${filterGroup === "" ? " is-on" : ""}`}
                onClick={() => setFilterGroup("")}
              >
                全部
              </button>
              {groups.map((g) => (
                <button
                  key={g}
                  type="button"
                  class={`st-chip${filterGroup === g ? " is-on" : ""}`}
                  onClick={() => setFilterGroup(g)}
                >
                  {g}
                </button>
              ))}
            </div>
          )}
          <div class="st-snippet-items">
            {visibleList.map((s) => (
              <button key={s.id} class={`st-snippet${s.id === active ? " is-active" : ""}`} onClick={() => open(s)}>
                <span class="st-snippet-item-name">{s.name}</span>
                {!filterGroup && s.group && <span class="st-tag">{s.group}</span>}
              </button>
            ))}
            {visibleList.length === 0 && <div class="st-empty">还没有片段。</div>}
          </div>
        </div>
        <div class="st-snippet-editor st-card">
          {active === null ? (
            <div class="st-empty">选择或新建一个片段。</div>
          ) : (
            <>
              <div class="st-snippet-head">
                <input
                  class="st-snippet-name"
                  value={name}
                  placeholder="片段名称"
                  spellcheck={false}
                  onInput={(e) => {
                    setName((e.target as HTMLInputElement).value);
                    setSaved(false);
                  }}
                />
                <input
                  class="st-snippet-group-input"
                  list="st-snippet-groups"
                  value={group}
                  placeholder="分组（可选）"
                  spellcheck={false}
                  onInput={(e) => {
                    setGroup((e.target as HTMLInputElement).value);
                    setSaved(false);
                  }}
                />
                <datalist id="st-snippet-groups">
                  {groups.map((g) => (
                    <option key={g} value={g} />
                  ))}
                </datalist>
              </div>
              <textarea
                ref={bodyRef}
                class="st-snippet-body"
                value={body}
                placeholder="片段内容"
                spellcheck={false}
                onInput={(e) => {
                  setBody((e.target as HTMLTextAreaElement).value);
                  setSaved(false);
                }}
              />
              <div class="st-snippet-vars">
                {varChips.map((v) => (
                  <button key={v.token} type="button" class="st-snippet-var" title={`插入 ${v.token}`} onClick={() => insertVar(v.token)}>
                    {v.label}
                  </button>
                ))}
                <HelpTip text="支持动态变量与表单：{input:名称=默认值} 粘贴前弹窗填写，{cursor} 粘贴后自动把光标移回该位置。" />
              </div>
              <div class="st-snippet-foot">
                <span class={error ? "st-row-error" : "st-row-desc"}>
                  {error || (saved ? "已保存" : "点上方胶囊插入变量，子目录会自动识别为分组")}
                </span>
                <span class="st-inline">
                  {active && <Button danger onClick={() => void remove()}>删除</Button>}
                  <Button primary onClick={() => void save()}>保存</Button>
                </span>
              </div>
            </>
          )}
        </div>
      </div>
    </>
  );
}
