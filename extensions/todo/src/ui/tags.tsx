import { useState } from "preact/hooks";
import { Check, Plus } from "lucide-preact";
import { patchTasks, tagsOf } from "../core/model";
import { store, useStore } from "../store";
import { useFocus } from "../../../../src/features/ui";

/** 给几个任务勾选标签，没有的直接输入新建。 */
export function TagEditor({ ids }: { ids: readonly string[] }) {
  const s = useStore();
  const [q, setQ] = useState("");
  const input = useFocus<HTMLInputElement>();
  const tasks = s.tasks.filter((t) => ids.includes(t.id));
  const name = q.trim().replace(/^[#＃]/, "").replace(/\s+/g, "-");
  const all = tagsOf(s);
  const shown = all.filter((t) => t.toLowerCase().includes(name.toLowerCase()));
  const has = (tag: string) => tasks.length > 0 && tasks.every((t) => t.tags.includes(tag));
  const flip = (tag: string) => {
    const on = has(tag);
    store.update((x) => patchTasks(x, ids, (t) => ({ tags: on ? t.tags.filter((g) => g !== tag) : [...new Set([...t.tags, tag])] })), "改标签");
    setQ("");
    input.current?.focus();
  };
  return (
    <div class="td-tags">
      <input
        ref={input}
        class="ui-input"
        placeholder="找标签，或输入新的"
        value={q}
        onInput={(e) => setQ(e.currentTarget.value)}
        onKeyDown={(e) => {
          if (e.key !== "Enter" || e.isComposing || !name) return;
          e.preventDefault();
          flip(all.find((t) => t.toLowerCase() === name.toLowerCase()) ?? name);
        }}
      />
      <div class="td-tags-list">
        {shown.map((t) => (
          <button key={t} type="button" aria-pressed={has(t)} onClick={() => flip(t)}>
            <span>#{t}</span>
            {has(t) && <Check size={14} strokeWidth={2.4} />}
          </button>
        ))}
        {name && !all.includes(name) && <button type="button" onClick={() => flip(name)}><Plus size={13} /> 新建 #{name}</button>}
        {!name && all.length === 0 && <p>还没有标签</p>}
      </div>
    </div>
  );
}
