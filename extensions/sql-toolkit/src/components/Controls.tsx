import { useEffect, useRef, useState } from "preact/hooks";
import { Search, X } from "lucide-preact";
import type { ToolkitCtx } from "../host";
import { buildTextInputMenu, useContextMenu } from "./ContextMenu";

/**
 * 统一的搜索输入框：Flex 三段分区（左图标 + 中无边框输入 + 右清空按钮），彻底杜绝图标与文字重叠。
 */
export function SearchInput({
  value,
  onChange,
  placeholder,
  ctx,
  className = "",
}: {
  value: string;
  onChange: (v: string) => void;
  placeholder?: string;
  ctx: ToolkitCtx;
  className?: string;
}) {
  const inputRef = useRef<HTMLInputElement>(null);
  const menu = useContextMenu();

  return (
    <div
      class={`sq-search ${className}`.trim()}
      onClick={(e) => {
        if (e.target === e.currentTarget) inputRef.current?.focus();
      }}
    >
      <Search size={13} class="sq-search-icon" />
      <input
        ref={inputRef}
        type="text"
        class="sq-search-field"
        placeholder={placeholder}
        value={value}
        spellcheck={false}
        onInput={(e) => onChange((e.target as HTMLInputElement).value)}
        onContextMenu={(e) => {
          if (inputRef.current) {
            menu.open(e, buildTextInputMenu({ el: inputRef.current, value, onChange, ctx }));
          }
        }}
      />
      {value && (
        <button
          type="button"
          class="sq-search-clear"
          title="清空搜索"
          onClick={() => {
            onChange("");
            inputRef.current?.focus();
          }}
        >
          <X size={12} />
        </button>
      )}
    </div>
  );
}

/**
 * 纯数字草稿输入框：
 * - 无浏览器原生上下微调箭头（type="text" + inputMode="numeric"）
 * - 支持全选彻底删空后再自由输入新数字，不会在删空瞬间强行跳回默认值
 * - 失焦或按回车时若为空/越界，自动回填兜底值并限制在 [min, max]
 */
export function NumInput({
  value,
  onChange,
  min = 1,
  max = 50000,
  fallback = 1000,
  disabled = false,
  title,
  className = "",
  ctx,
}: {
  value: number;
  onChange: (n: number) => void;
  min?: number;
  max?: number;
  fallback?: number;
  disabled?: boolean;
  title?: string;
  className?: string;
  ctx: ToolkitCtx;
}) {
  const [draft, setDraft] = useState(() => String(value));
  const inputRef = useRef<HTMLInputElement>(null);
  const menu = useContextMenu();

  useEffect(() => {
    if (typeof document !== "undefined" && document.activeElement === inputRef.current) {
      return;
    }
    setDraft(String(value));
  }, [value]);

  const commit = (raw: string) => {
    const clean = raw.replace(/\D+/g, "");
    if (!clean) {
      const restored = Math.min(max, Math.max(min, fallback));
      setDraft(String(restored));
      if (restored !== value) onChange(restored);
      return;
    }
    const clamped = Math.min(max, Math.max(min, Number(clean)));
    setDraft(String(clamped));
    if (clamped !== value) onChange(clamped);
  };

  const applyDraftChange = (raw: string) => {
    const clean = raw.replace(/\D+/g, "");
    setDraft(clean);
    if (clean !== "") {
      const parsed = Number(clean);
      if (parsed >= min) {
        const clamped = Math.min(max, parsed);
        if (clamped !== value) onChange(clamped);
      }
    }
  };

  return (
    <input
      ref={inputRef}
      type="text"
      inputMode="numeric"
      pattern="[0-9]*"
      disabled={disabled}
      title={title}
      class={`ui-input is-mono sq-input-sm sq-w-num sq-num-clean ${className}`.trim()}
      value={draft}
      spellcheck={false}
      onInput={(e) => applyDraftChange((e.target as HTMLInputElement).value)}
      onBlur={() => commit(draft)}
      onKeyDown={(e) => {
        if (e.key === "Enter") {
          commit(draft);
          inputRef.current?.blur();
        }
      }}
      onContextMenu={(e) => {
        if (inputRef.current) {
          menu.open(
            e,
            buildTextInputMenu({
              el: inputRef.current,
              value: draft,
              onChange: applyDraftChange,
              ctx,
            }),
          );
        }
      }}
    />
  );
}
