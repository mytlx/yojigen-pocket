import { Trash2 } from "lucide-preact";
import { useEffect, useRef, useState } from "preact/hooks";
import type { WebEntry } from "../mygo";
import type { SectionProps } from "./app";
import { Button, Section, Text, Toggle } from "./ui";
import { keywordsOf, setKeywords, splitKeywords, webEntryID } from "./webkeys";

/** 关键词输入框：打字时原样显示（不然空格一打就被吃掉），停下来离开时再整理成「g google」的样子。 */
function Keywords({ words, onChange }: { words: string[]; onChange: (words: string[]) => void }) {
  const joined = words.join(" ");
  const [raw, setRaw] = useState(joined);
  const editing = useRef(false);
  useEffect(() => {
    if (!editing.current) setRaw(joined);
  }, [joined]);
  return (
    <input
      class="st-input is-mono"
      value={raw}
      placeholder="g google"
      title="可以写几个，用空格隔开"
      spellcheck={false}
      autocomplete="off"
      onFocus={() => (editing.current = true)}
      onBlur={() => {
        editing.current = false;
        setRaw(joined);
      }}
      onInput={(e) => {
        const v = (e.target as HTMLInputElement).value;
        setRaw(v);
        onChange(splitKeywords(v));
      }}
    />
  );
}

export function WebSearch({ config, update, navigate }: SectionProps) {
  const mod = config.modules.web;
  const off = (e: WebEntry) => config.disabled.includes(webEntryID(e.key));
  return (
    <>
      {mod && !mod.enabled && (
        <div class="st-source-bar">
          <span class="st-warn-text">「网页搜索」来源已在搜索来源中停用，当前在主窗口不生效。</span>
          <span class="st-inline">
            <Button onClick={() => update((c) => (c.modules.web!.enabled = true))}>启用</Button>
            <button type="button" class="st-pill-link" onClick={() => navigate("sources")}>
              搜索来源设置 →
            </button>
          </span>
        </div>
      )}
      <Section
        title="网页搜索"
        description="输入「关键词 空格 内容」搜索，网址中 {q} 为查询词"
        help="多个关键词用空格隔开；网址不含 {q} 时作为别名打开；开启「列在最后」会在结果末尾始终显示该条目。"
        actions={
          <Button
            primary
            onClick={() => update((c) => c.web.push({ key: "", title: "", url: "https://", icon: "svg:globe" }))}
          >
            添加
          </Button>
        }
      >
        <div class="st-table-head st-web-grid">
          <span>启用</span>
          <span>关键词</span>
          <span>名称</span>
          <span>网址</span>
          <span>列在最后</span>
          <span />
        </div>
        {config.web.map((e, i) => (
          <div class={`st-table-row st-web-grid${off(e) ? " is-off" : ""}`} key={i}>
            <Toggle
              label={`启用${e.title}`}
              checked={!off(e)}
              onChange={(v) =>
                update((c) => {
                  const id = webEntryID(c.web[i]!.key);
                  c.disabled = c.disabled.filter((x) => x !== id);
                  if (!v) c.disabled.push(id);
                })
              }
            />
            <Keywords words={keywordsOf(e)} onChange={(words) => update((c) => setKeywords(c, i, words))} />
            <Text value={e.title} placeholder="名称" onChange={(v) => update((c) => (c.web[i]!.title = v))} />
            <Text mono value={e.url} placeholder="https://example.com/search?q={q}" onChange={(v) => update((c) => (c.web[i]!.url = v.trim()))} />
            <Toggle
              label={`${e.title}列在结果最后`}
              title="输入什么都会在结果最后给一条用它搜索"
              checked={!!e.fallback}
              disabled={off(e) || !e.url.includes("{q}")}
              onChange={(v) => update((c) => (c.web[i]!.fallback = v))}
            />
            <button
              class="st-icon-button"
              aria-label={`删除${e.title}`}
              title="删除"
              onClick={() =>
                update((c) => {
                  const id = webEntryID(c.web[i]!.key);
                  c.web.splice(i, 1);
                  if (!c.web.some((x) => webEntryID(x.key) === id)) c.disabled = c.disabled.filter((x) => x !== id);
                })
              }
            >
              <Trash2 size={15} strokeWidth={1.9} />
            </button>
          </div>
        ))}
        {config.web.length === 0 && <div class="st-empty">还没有条目。</div>}
      </Section>
    </>
  );
}
