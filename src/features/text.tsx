import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import { CornerDownLeft, Eraser, Forward, Undo2, X } from "lucide-preact";
import { Btn, CopyBtn, useFocus } from "./ui";
import type { FeatureProps } from "./types";
import { opGroups, ops, runSteps, textStats } from "./textops";

const initialSteps = (args: Record<string, string>) => (args.steps ?? args.op ?? "").split(",").filter((id) => ops[id]);

/**
 * 文本处理：左边是原文，右边是结果。点一个操作就在后面加一步，结果跟着原文和步骤实时变；
 * 原文始终不动，中间哪一步不想要了可以单独拿掉。
 */
export function TextTool({ input, args, ctx }: FeatureProps) {
  const [text, setText] = useState(input);
  const [steps, setSteps] = useState(() => initialSteps(args));
  const [out, setOut] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  // “用作输入”之前的样子，可以退回去。
  const [history, setHistory] = useState<{ text: string; steps: string[] }[]>([]);
  const area = useFocus<HTMLTextAreaElement>();
  const seq = useRef(0);
  const outRef = useRef(out);
  outRef.current = out;
  const mod = ctx.platform === "darwin" ? "⌘" : "Ctrl+";
  const chainKey = ctx.platform === "darwin" ? "⌘E" : "Ctrl+E";

  useEffect(() => ctx.registerChain?.(() => {
    if (outRef.current.trim()) ctx.chain(outRef.current);
    else ctx.toast("还没有可继续处理的结果");
  }), [ctx.registerChain]);

  useEffect(() => setText(input), [input]);
  useEffect(() => ctx.remember(text, () => ({ steps: steps.join(",") })), [text, steps]);
  useEffect(() => {
    const my = ++seq.current;
    // 简繁转换第一次要加载词库，等得久一点才显示“处理中”，平时不闪。
    const slow = setTimeout(() => my === seq.current && setBusy(true), 120);
    void runSteps(text, steps)
      .then(
        (r) => my === seq.current && (setOut(r), setError("")),
        (e: Error) => my === seq.current && setError(`处理失败：${e.message}`),
      )
      .finally(() => {
        clearTimeout(slow);
        if (my === seq.current) setBusy(false);
      });
    return () => clearTimeout(slow);
  }, [text, steps]);

  // 再点一次刚加的那个就是取消它；点别的接在后面。
  const toggle = (id: string) => setSteps((s) => (s[s.length - 1] === id ? s.slice(0, -1) : [...s, id]));
  const useAsInput = () => {
    setHistory((h) => [...h.slice(-30), { text, steps }]);
    setText(out);
    setSteps([]);
    area.current?.focus();
  };
  const undo = () => {
    const last = history[history.length - 1];
    if (!last) return;
    setText(last.text);
    setSteps(last.steps);
    setHistory((h) => h.slice(0, -1));
  };
  const before = useMemo(() => textStats(text), [text]);
  const after = useMemo(() => textStats(out), [out]);

  return (
    <div
      class="fx-page fx-text"
      onKeyDown={(e) => {
        if (e.key === "Enter" && (e.metaKey || e.ctrlKey) && !e.altKey && !e.shiftKey && !e.isComposing && out) {
          e.preventDefault();
          void ctx.copy(out, "已复制结果");
        }
      }}
    >
      <div class="fx-text-ops">
        {opGroups.map((g) => (
          <div class="fx-text-group" key={g.name} role="group" aria-label={g.name}>
            <span class="fx-text-group-name">{g.name}</span>
            {Object.entries(g.ops).map(([id, o]) => (
              <button type="button" class={`fx-chip${steps.includes(id) ? " is-on" : ""}`} key={id} title={o.title} onClick={() => toggle(id)}>
                {o.label}
              </button>
            ))}
          </div>
        ))}
      </div>
      <div class="fx-text-steps">
        {steps.length === 0 ? (
          <span class="fx-hint">点上面的按钮处理，可以连着点几个；原文不会被改动</span>
        ) : (
          <>
            <span class="fx-meta">步骤</span>
            {steps.map((id, i) => (
              <button type="button" class="fx-text-step" key={`${i}-${id}`} title="去掉这一步" onClick={() => setSteps((s) => s.filter((_, j) => j !== i))}>
                <em>{i + 1}</em>
                {ops[id]!.label}
                <X size={11} />
              </button>
            ))}
            <Btn small ghost title="去掉全部步骤" onClick={() => setSteps([])}>
              <Eraser size={13} /> 清空步骤
            </Btn>
          </>
        )}
      </div>
      <div class="fx-split fx-grow-1">
        <div class="fx-out">
          <div class="fx-out-title">输入</div>
          <textarea
            ref={area}
            class="ui-area fx-text-area"
            aria-label="输入"
            placeholder="输入或粘贴文字"
            value={text}
            spellcheck={false}
            onInput={(e) => setText((e.target as HTMLTextAreaElement).value)}
          />
          <div class="fx-out-bar">
            <span class="fx-meta fx-ellipsis" title={`${before.bytes} 字节`}>
              {before.chars} 字符 · 不含空白 {before.noSpace} · 汉字 {before.han} · 英文词 {before.words} · {before.lines} 行
            </span>
            <span class="fx-spacer" />
            {history.length > 0 && (
              <Btn small ghost title="退回“用作输入”之前" onClick={undo}>
                <Undo2 size={13} /> 退回
              </Btn>
            )}
            <Btn small ghost icon title="清空输入" disabled={!text} onClick={() => { setText(""); area.current?.focus(); }}>
              <X size={14} />
            </Btn>
          </div>
        </div>
        <div class="fx-out">
          <div class="fx-out-title">输出 {busy && <span class="ui-spinner" />}</div>
          {error ? (
            <div class="fx-out-text is-error">{error}</div>
          ) : (
            <textarea class="ui-area fx-text-area" aria-label="输出" readOnly value={out} placeholder="结果显示在这里" spellcheck={false} />
          )}
          <div class="fx-out-bar">
            <span class="fx-meta fx-ellipsis" title={`不含空白 ${after.noSpace} · 汉字 ${after.han} · 英文词 ${after.words}`}>
              {after.chars} 字符 · {after.lines} 行 · {after.bytes} 字节
            </span>
            <span class="fx-spacer" />
            <Btn small ghost disabled={!steps.length || out === text} title="把结果放到左边，接着处理" onClick={useAsInput}>
              <CornerDownLeft size={13} /> 用作输入
            </Btn>
            <Btn small ghost disabled={!out} title={`带回主搜索框继续处理（${chainKey}）`} onClick={() => ctx.chain(out)}>
              <Forward size={13} /> 继续处理
            </Btn>
            <span title={`${mod}回车`}>
              <CopyBtn text={out} copy={ctx.copy} label="复制" />
            </span>
          </div>
        </div>
      </div>
    </div>
  );
}
