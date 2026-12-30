import { useEffect, useRef, useState } from "preact/hooks";
import { Channel } from "mygo-runtime";
import { ArrowLeft, ArrowLeftRight, BookOpenText, Forward, Settings2, Square } from "lucide-preact";
import { Dictionary, Launcher, Translator, events, type DictResult, type Language, type Result, type ServiceStatus, type StudyStreamEvent, type TranslateConfig, type TranslateEvent } from "../mygo";
import { Btn, CopyBtn, useDebounced, useFocus } from "./ui";
import type { FeatureProps } from "./types";
import { DictView, SpeakBtn, maybeWord, type Speaker } from "./dictview";
import { Splitter } from "./json/splitter";
import "./json/splitter.css";
import { WordPopover, type Pick } from "./wordpop";
import { dictCovers, guessLang, langsFor, pickWord, sentenceAt, swapLangs, wantsOnline, type Area } from "./translateflow";
import { HelpTip } from "../shared/helptip";
import { renderMarkdown } from "../shared/markdown";
import { prepareSpeech, speak, stopSpeaking } from "../shared/speech";

const names: Record<string, string> = { claude: "Claude", openai: "OpenAI 兼容", youdao: "有道", baidu: "百度" };

/** 停手多久算输入完了。太短会在打长句子的中途反复请求。 */
const PAUSE = 800;

const splitKey = "pocket.translate.split";
const defaultSplit = 0.4;
function savedSplit() {
  const v = Number(localStorage.getItem(splitKey));
  return v > 0.1 && v < 0.9 ? v : defaultSplit;
}

interface StudyState {
  source: string;
  text: string;
  model?: string;
  busy: boolean;
  error?: string;
}

/** 离开一个查询时记下的样子。返回时原样放回来，不用重新翻译和精读。 */
interface Snapshot {
  text: string;
  from: string;
  to: string;
  dict: DictResult | null;
  source: string;
  result: Result | null;
  study: StudyState | null;
}

/**
 * 翻译，分三层：
 * 1. 离线词典：边输入边查，不联网；
 * 2. 翻译服务：句子和词典里没有的词自动联网（可以关），其余的按回车；按设置里的优先级从上往下试；
 * 3. AI 精读：只有点了才调用大模型，细讲词义、词源、语法。
 *
 * 在任何地方选中一个词，旁边弹出浮窗查它（wordpop.tsx），不影响当前的查询。
 */
export function TranslateTool({ input, args, ctx }: FeatureProps) {
  const [text, setText] = useState(input);
  const [langs, setLangs] = useState<Language[]>([]);
  const [from, setFrom] = useState(args?.from || "auto");
  const [to, setTo] = useState(args?.to || "auto");
  const [provider, setProvider] = useState(""); // 空：按优先级自动选
  const [status, setStatus] = useState<ServiceStatus | null>(null);
  const [dictReady, setDictReady] = useState<boolean | null>(null);
  const [dict, setDict] = useState<DictResult | null>(null);
  const [trail, setTrail] = useState<Snapshot[]>([]);
  const [result, setResult] = useState<Result | null>(null);
  const [source, setSource] = useState(""); // 译文对应的原文
  const [using, setUsing] = useState("");
  const [partial, setPartial] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [study, setStudy] = useState<StudyState | null>(null);
  const [speaking, setSpeaking] = useState("");
  const [composing, setComposing] = useState(false);
  const [pick, setPick] = useState<Pick | null>(null);
  const [split, setSplit] = useState(savedSplit);
  const [autoRun, setAutoRun] = useState("pause");
  const area = useFocus<HTMLTextAreaElement>();
  const outBox = useRef<HTMLDivElement>(null);
  const studyBox = useRef<HTMLElement>(null);
  const opts = useRef({ autoSpeak: false, dictFirst: true, autoRun: "pause" });
  const channel = useRef<{ close(): void } | null>(null);
  const studyChannel = useRef<{ close(): void } | null>(null);
  const studyIdRef = useRef("");
  const seq = useRef(0);
  const studySeq = useRef(0);
  const lookupSeq = useRef(0);
  const looked = useRef<{ query: string; result: DictResult | null } | null>(null);
  const typedText = useRef(""); // 用户自己输入的内容；点词、返回、带进来的不算
  const pasting = useRef(false);
  const selecting = useRef(false);

  const q = text.trim();
  const mod = ctx.platform === "darwin" ? "⇧⌘↩" : "Ctrl+Shift+Enter";
  const chainKey = ctx.platform === "darwin" ? "⌘E" : "Ctrl+E";
  const output = result?.text ?? partial;
  const outputRef = useRef(output);
  outputRef.current = output;
  useEffect(() => ctx.registerChain?.(() => {
    if (outputRef.current.trim()) ctx.chain(outputRef.current);
    else ctx.toast("还没有可继续处理的译文");
  }), [ctx.registerChain]);
  const online = busy || !!output || !!error;
  const srcLang = from === "auto" ? guessLang(text) : from;
  const dstLang = (source === q && result?.to) || (to === "auto" ? (srcLang === "zh" ? "en" : "zh") : to);
  const services = status?.services ?? [];
  const anyService = status ? services.some((s) => s.ready && s.on) : true;
  const canRun = provider ? !!services.find((s) => s.id === provider)?.ready : anyService;
  // 异步回调里要用最新的值。
  const now = useRef({ from, to, provider, canRun, source, online, busy });
  now.current = { from, to, provider, canRun, source, online, busy };

  const sp: Speaker = {
    speaking,
    say: (id, content, lang) => {
      if (speaking === id) {
        stopSpeaking();
        setSpeaking("");
        return;
      }
      setSpeaking(id);
      const done = () => setSpeaking((s) => (s === id ? "" : s));
      void speak(content, lang, { onEnd: done, onNote: (n) => ctx.toast(n, true) }).catch((e: Error) => {
        done();
        ctx.toast(e.message, true);
      });
    },
  };

  const clearOnline = () => {
    seq.current++;
    channel.current?.close();
    channel.current = null;
    setResult(null);
    setPartial("");
    setError("");
    setBusy(false);
    setSource("");
  };
  /** 停下来，已经讲了的留着。 */
  const stopStudy = (cancelBackend = true) => {
    studySeq.current++;
    studyChannel.current?.close();
    studyChannel.current = null;
    if (cancelBackend && studyIdRef.current) {
      void Translator.cancelStudy(studyIdRef.current);
    }
    setStudy((s) => (s?.text ? { ...s, busy: false } : null));
  };
  const clearStudy = (cancelBackend = true) => {
    stopStudy(cancelBackend);
    studyIdRef.current = "";
    setStudy(null);
  };

  const run = (src = text, o: { from?: string; to?: string; provider?: string } = {}) => {
    const content = src.trim();
    clearOnline();
    if (!content) return;
    const my = seq.current;
    setBusy(true);
    setSource(content);
    prepareSpeech();
    const ch = new Channel<TranslateEvent>((ev) => {
      if (my !== seq.current) return;
      if (ev.kind === "start") {
        setUsing(ev.text ?? "");
        setPartial("");
      }
      if (ev.kind === "delta") setPartial((p) => p + (ev.text ?? ""));
      if (ev.kind === "result" && ev.result) {
        setResult(ev.result);
        if (opts.current.autoSpeak && ev.result.text) {
          setSpeaking("dst");
          // 只清掉自己的状态：这时用户可能已经在听别的了。
          const done = () => setSpeaking((s) => (s === "dst" ? "" : s));
          void speak(ev.result.text, ev.result.to, { onEnd: done, onNote: (n) => ctx.toast(n, true) }).catch(done);
        }
      }
    });
    channel.current = ch;
    Translator.translate({ text: content, from: o.from ?? now.current.from, to: o.to ?? now.current.to, provider: o.provider ?? now.current.provider }, ch)
      .catch((e: Error) => my === seq.current && setError(e.message))
      .finally(() => my === seq.current && setBusy(false));
  };

  const attachStudy = (id: string, sourceText: string) => {
    studyChannel.current?.close();
    studyIdRef.current = id;
    const my = ++studySeq.current;
    let buffer = "";
    let frame = 0;
    const flush = (extra?: Partial<StudyState>) => {
      if (my !== studySeq.current) return;
      setStudy((s) => ({ source: s?.source ?? sourceText, text: buffer, busy: s?.busy ?? true, model: s?.model, error: s?.error, ...extra }));
    };
    setStudy({ source: sourceText, text: "", busy: true });
    const ch = new Channel<StudyStreamEvent>((ev) => {
      if (my !== studySeq.current) return;
      if (ev.kind === "snapshot") {
        buffer = ev.text ?? "";
        flush({ text: buffer, model: ev.model, busy: !ev.done, error: ev.error || undefined });
        return;
      }
      if (ev.kind === "delta") {
        buffer += ev.text ?? "";
        // 生成得快时一帧里会来好几段，合在一起再画。
        if (!frame) {
          frame = requestAnimationFrame(() => {
            frame = 0;
            flush({ text: buffer });
          });
        }
        return;
      }
      if (ev.kind === "done") {
        if (frame) {
          cancelAnimationFrame(frame);
          frame = 0;
        }
        buffer = ev.text ?? buffer;
        flush({ text: buffer, model: ev.model, busy: false, error: ev.error || undefined });
      }
    });
    studyChannel.current = ch;
    Translator.followStudy(id, ch).catch((e: Error) => {
      if (my !== studySeq.current) return;
      flush({ text: buffer, error: e.message, busy: false });
    });
  };

  const runStudy = () => {
    if (!q) return;
    if (studyIdRef.current) {
      void Translator.cancelStudy(studyIdRef.current);
      studyIdRef.current = "";
    }
    studyChannel.current?.close();
    const my = ++studySeq.current;
    setStudy({ source: q, text: "", busy: true });
    Translator.startStudy({ text: q, from, to })
      .then((id) => {
        if (my !== studySeq.current) {
          void Translator.cancelStudy(id);
          return;
        }
        attachStudy(id, q);
      })
      .catch((e: Error) => {
        if (my === studySeq.current) setStudy({ source: q, text: "", error: e.message, busy: false });
      });
    setTimeout(() => studyBox.current?.scrollIntoView({ block: "nearest", behavior: "smooth" }), 60);
  };

  /** 查离线词典。没有结果是 null；查的时候内容又变了是 undefined。 */
  const lookup = async (value: string): Promise<DictResult | null | undefined> => {
    const word = value.trim();
    if (looked.current?.query === word) return looked.current.result;
    const my = ++lookupSeq.current;
    looked.current = null;
    const r = maybeWord(word) ? await Dictionary.lookup(word).catch(() => null) : null;
    if (my !== lookupSeq.current) return undefined;
    const shown = r && (r.found || r.suggest?.length) ? r : null;
    looked.current = { query: word, result: shown };
    setDict(shown);
    return shown;
  };

  /** 换成另一段原文：先查词典；查不到（或设置里要求）才联网。 */
  const load = async (value: string, o?: { from: string; to: string }, keepStudy = false) => {
    typedText.current = "";
    setPick(null);
    setText(value);
    clearOnline();
    if (!keepStudy) clearStudy();
    const r = await lookup(value);
    if (r === undefined) return;
    if (wantsOnline(value, r, { from: o?.from ?? now.current.from, to: o?.to ?? now.current.to, dictFirst: opts.current.dictFirst })) run(value, o);
  };

  /** 用户粘贴了内容，或者输入停下来了：句子和词典里没有的词自动翻译。 */
  const auto = async (value: string, typed: boolean) => {
    const mode = opts.current.autoRun;
    if (mode === "off" || (typed && mode !== "pause") || !value.trim()) return;
    const r = await lookup(value);
    const c = now.current;
    if (r === undefined || !c.canRun || typedText.current !== value) return;
    if (c.online && c.source === value.trim()) return; // 已经按了回车
    if (wantsOnline(value, r, { from: c.from, to: c.to, dictFirst: opts.current.dictFirst, typed })) run(value);
  };

  const edit = (value: string) => {
    const pasted = pasting.current;
    pasting.current = false;
    typedText.current = value;
    setText(value);
    setTrail([]);
    setPick(null);
    if (!value.trim()) {
      clearOnline();
      clearStudy();
      void lookup("");
      return;
    }
    // 停下来会重新翻译，正在跑的这次已经用不上了。
    if (busy && autoRun === "pause") clearOnline();
    if (pasted) void auto(value, false);
  };

  const snapshot = (): Snapshot => ({ text, from, to, dict, source: result ? source : "", result, study: study?.text ? { ...study, busy: false } : null });

  /** 接着查另一个词，可以退回来。 */
  const go = (word: string, o?: { from: string; to: string }) => {
    setTrail([...trail, snapshot()]);
    if (o) {
      setFrom(o.from);
      setTo(o.to);
    }
    void load(word, o);
  };
  const goBack = () => {
    const last = trail[trail.length - 1];
    if (!last) return;
    typedText.current = "";
    setPick(null);
    clearOnline();
    clearStudy();
    setTrail(trail.slice(0, -1));
    setText(last.text);
    setFrom(last.from);
    setTo(last.to);
    lookupSeq.current++;
    looked.current = { query: last.text.trim(), result: last.dict };
    setDict(last.dict);
    setSource(last.source);
    setResult(last.result);
    setStudy(last.study);
  };

  /** 换了语言或服务：已经联网翻译过的才重新翻译，只是在看词典就不动。 */
  const change = (o: { from?: string; to?: string; provider?: string }) => {
    if (o.from !== undefined) setFrom(o.from);
    if (o.to !== undefined) setTo(o.to);
    if (o.provider !== undefined) setProvider(o.provider);
    if (online) run(text, o);
  };

  const swappable = !!result?.text && source === q;
  const swap = () => {
    const next = swapLangs(from, to, srcLang, dstLang, swappable);
    if (swappable) {
      // 译文换到原文框里，反过来译；原来的可以退回去。
      const back = result.text;
      setTrail([...trail, snapshot()]);
      setFrom(next.from);
      setTo(next.to);
      typedText.current = "";
      setPick(null);
      setText(back);
      clearStudy();
      void lookup(back);
      run(back, next);
    } else change(next);
  };

  /** 选中了一个词：在旁边弹出浮窗。 */
  const onSelected = (e: MouseEvent) => {
    const src = area.current;
    let word = "";
    let context = "";
    let where: Area = "other";
    let rect = { left: e.clientX, right: e.clientX, top: e.clientY - 14, bottom: e.clientY + 12 };
    if (src && document.activeElement === src && src.selectionStart !== src.selectionEnd) {
      word = pickWord(src.value.slice(src.selectionStart, src.selectionEnd));
      if (word === q) return; // 整个就是这个词，右边已经在显示它了
      context = sentenceAt(src.value, src.selectionStart, src.selectionEnd);
      where = "src";
    } else {
      const sel = window.getSelection();
      if (!sel || sel.isCollapsed || !sel.rangeCount) return;
      const range = sel.getRangeAt(0);
      const el = range.startContainer instanceof Element ? range.startContainer : range.startContainer.parentElement;
      if (!el || !outBox.current?.contains(el)) return;
      word = pickWord(sel.toString());
      if (el.closest(".fx-translation")) where = "dst";
      const block = el.closest("[data-context], .fx-study p, .fx-study li, .fx-study blockquote, .fx-study h2, .fx-study h3");
      if (block) {
        const before = document.createRange();
        before.setStart(block, 0);
        before.setEnd(range.startContainer, range.startOffset);
        const start = before.toString().length;
        context = sentenceAt(block.textContent ?? "", start, start + range.toString().length);
      }
      const r = range.getBoundingClientRect();
      if (r.width || r.height) rect = { left: r.left, right: r.right, top: r.top, bottom: r.bottom };
    }
    if (!word) return;
    if (pickWord(context) === word) context = "";
    setPick({ id: Date.now(), word, context, rect, ...langsFor(where, word, { from, to, src: srcLang, dst: dstLang }) });
  };
  const selected = useRef(onSelected);
  selected.current = onSelected;
  useEffect(() => {
    const up = (e: MouseEvent) => {
      if (!selecting.current || e.button !== 0) return;
      selecting.current = false;
      // 点在原来的选区上时，松开之后选区才消失。
      setTimeout(() => selected.current(e), 10);
    };
    window.addEventListener("mouseup", up);
    return () => window.removeEventListener("mouseup", up);
  }, []);

  const typed = useDebounced(composing ? "" : text, 140);
  const paused = useDebounced(composing ? "" : text, PAUSE);
  const first = useRef(true);
  useEffect(() => {
    if (first.current) {
      first.current = false;
      return;
    }
    if (!composing && typed === text) void lookup(typed);
  }, [typed]);
  useEffect(() => {
    if (paused && paused === typedText.current) void auto(paused, true);
  }, [paused]);

  useEffect(() => {
    const refresh = () => {
      void Translator.serviceStatus().then(setStatus);
      void Dictionary.status().then((l) => setDictReady(l.some((s) => s.installed)));
    };
    const apply = (t: TranslateConfig) => {
      opts.current = { autoSpeak: t.autoSpeak, dictFirst: t.dictFirst, autoRun: t.autoRun };
      setAutoRun(t.autoRun);
    };
    void Translator.languages().then(setLangs);
    void Launcher.config().then((v) => {
      const t = v.config.translate;
      const initFrom = args?.from || t.from;
      const initTo = args?.to || t.to;
      setFrom(initFrom);
      setTo(initTo);
      apply(t);
      if (args?.studyId) {
        attachStudy(args.studyId, input.trim());
      }
      if (input.trim()) void load(input, { from: initFrom, to: initTo }, !!args?.studyId);
    });
    refresh();
    const offs = [
      events.configChanged.on((v) => {
        apply(v.config.translate);
        refresh();
      }),
      events.dictChanged.on((l) => {
        setDictReady(l.some((s) => s.installed));
        looked.current = null; // 词库变了，同一个词要重新查
      }),
    ];
    // 密钥存在系统钥匙串里，改了没有事件；从设置窗口切回来时再看一次。
    window.addEventListener("focus", refresh);
    return () => {
      offs.forEach((off) => off());
      window.removeEventListener("focus", refresh);
      channel.current?.close();
      studyChannel.current?.close();
      stopSpeaking();
    };
  }, []);

  useEffect(() => {
    if (input && input !== text) {
      setTrail([]);
      void load(input);
    }
  }, [input]);

  useEffect(
    () =>
      ctx.remember(text, () => ({
        from,
        to,
        ...(studyIdRef.current ? { studyId: studyIdRef.current } : {}),
      })),
    [text, from, to],
  );
  useEffect(() => {
    if (split === defaultSplit) localStorage.removeItem(splitKey);
    else localStorage.setItem(splitKey, String(split));
  }, [split]);

  const back = trail[trail.length - 1]?.text.trim().replace(/\s+/g, " ");
  const langName = langs.find((l) => l.code === to)?.name ?? "";

  return (
    <div
      class="fx-page"
      onKeyDown={(e) => {
        if (e.key === "Enter" && e.shiftKey && (e.metaKey || e.ctrlKey) && !e.isComposing) {
          e.preventDefault();
          runStudy();
        }
      }}
    >
      <div class="fx-toolbar">
        <select class="ui-select" aria-label="原文语言" value={from} onChange={(e) => change({ from: (e.target as HTMLSelectElement).value })}>
          {langs.map((l) => <option key={l.code} value={l.code}>{l.name}</option>)}
        </select>
        <Btn small ghost icon title={swappable ? "交换语言，把译文换到左边反过来译" : "交换语言"} disabled={from === "auto" && to === "auto" && !q} onClick={swap}>
          <ArrowLeftRight size={14} />
        </Btn>
        <select class="ui-select" aria-label="目标语言" value={to} onChange={(e) => change({ to: (e.target as HTMLSelectElement).value })}>
          {langs.map((l) => <option key={l.code} value={l.code}>{l.code === "auto" ? "自动（中↔英）" : l.name}</option>)}
        </select>
        <span class="fx-spacer" />
        <select
          class="ui-select"
          aria-label="翻译服务"
          title="自动：按设置里的优先级从上往下试，失败就换下一个。停用的服务只有在这里选了才会用"
          value={provider}
          onChange={(e) => change({ provider: (e.target as HTMLSelectElement).value })}
        >
          <option value="">自动选择服务</option>
          {services.map((s) => <option key={s.id} value={s.id}>{s.name || names[s.id] || s.id}{!s.ready ? "（未配置）" : !s.on ? "（已停用）" : ""}</option>)}
        </select>
        <HelpTip
          text={`单词优先查离线词典；${autoRun === "pause" ? "输入停顿后自动翻译，回车可立即触发" : autoRun === "paste" ? "粘贴自动翻译，手动输入按回车" : "按回车联网翻译"}。\nShift+回车换行。`}
        />
        <Btn small ghost icon title="翻译设置" onClick={() => ctx.openSettings("translate")}>
          <Settings2 size={15} />
        </Btn>
      </div>
      <div
        class="fx-split fx-tr fx-grow-1"
        style={{ gridTemplateColumns: `minmax(0, ${split}fr) 14px minmax(0, ${1 - split}fr)` }}
        onMouseDown={(e) => {
          selecting.current = e.button === 0 && !(e.target as Element).closest("button, .jx-splitter");
        }}
      >
        <div class="fx-out fx-src">
          <textarea
            ref={area}
            class="ui-area fx-translate-src"
            placeholder="输入或粘贴要翻译的内容…"
            value={text}
            onCompositionStart={() => setComposing(true)}
            onCompositionEnd={() => setComposing(false)}
            onPaste={() => {
              pasting.current = true;
              setTimeout(() => (pasting.current = false), 50);
            }}
            onDrop={() => {
              pasting.current = true;
              setTimeout(() => (pasting.current = false), 50);
            }}
            onInput={(e) => edit((e.target as HTMLTextAreaElement).value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && !e.shiftKey && !e.altKey && !e.isComposing) {
                e.preventDefault();
                run();
              }
            }}
          />
          <div class="fx-out-bar">
            <SpeakBtn sp={sp} id="src" text={text} lang={srcLang} title="朗读原文" />
            <span class="fx-meta">{Array.from(text).length} 字</span>
            <span class="fx-spacer" />
            <Btn small title={status?.studyNote || `AI 精读：用大模型细讲词义、词源、语法（${mod}）`} disabled={!q || study?.busy} onClick={runStudy}>
              <BookOpenText size={14} /> 精读
            </Btn>
            <Btn small primary title="联网翻译（回车）" disabled={!q || busy} onClick={() => run()}>
              {busy ? <span class="ui-spinner" /> : null} 翻译
            </Btn>
          </div>
        </div>
        <Splitter label="原文与结果的宽度" ratio={split} resize={setSplit} reset={() => setSplit(defaultSplit)} />
        <div class="fx-out fx-dst fx-scroll" ref={outBox}>
          {back !== undefined && (
            <button type="button" class="fx-tr-back" title={`返回 ${back.slice(0, 200)}`} onClick={goBack}>
              <ArrowLeft size={14} /> <span>{back}</span>
            </button>
          )}
          {dict && (
            <DictView
              result={dict}
              traditional={to === "zh-TW"}
              go={go}
              sp={sp}
              copy={ctx.copy}
            />
          )}
          {online && (
            <section class={source !== q && !busy ? "is-stale" : ""}>
              <header class="fx-tr-head">
                <span>翻译</span>
                {(result || busy) && <span class="fx-meta">{services.find((s) => s.id === (result?.provider ?? using))?.name ?? names[result?.provider ?? using] ?? (result?.provider ?? using)}</span>}
                <span class="fx-spacer" />
                {output && (
                  <>
                    <SpeakBtn sp={sp} id="dst" text={output} lang={result?.to ?? dstLang} title="朗读译文" />
                    <Btn small ghost icon title={`带回主搜索框继续处理（${chainKey}）`} onClick={() => ctx.chain(output)}>
                      <Forward size={13} />
                    </Btn>
                    <CopyBtn text={output} copy={ctx.copy} />
                  </>
                )}
              </header>
              {error ? (
                <div class="fx-translate-error">
                  <p>{error}</p>
                  {error.includes("设置") && <Btn small onClick={() => ctx.openSettings("translate")}>去设置</Btn>}
                </div>
              ) : (
                <div class="fx-translation" key={result ? "done" : "streaming"}>
                  <div data-context>{output || <span class="fx-hint">翻译中…</span>}</div>
                  {result?.tPhonetic && <div class="fx-phonetic">/{result.tPhonetic}/</div>}
                  {result?.phonetic && <div class="fx-phonetic">{result.tPhonetic ? `原文 ${result.phonetic}` : result.phonetic}</div>}
                  {result?.explains && result.explains.length > 0 && (
                    <ul class="fx-explains">
                      {result.explains.map((e, i) => <li key={i}>{e}</li>)}
                    </ul>
                  )}
                  {result?.phrases && result.phrases.length > 0 && (
                    <ul class="fx-explains">
                      {result.phrases.map((p) => <li key={p.key}><strong>{p.key}</strong> {p.values.join("；")}</li>)}
                    </ul>
                  )}
                </div>
              )}
              {result?.failed?.map((f) => (
                <p class="fx-tr-failed" key={f.provider}>{services.find((s) => s.id === f.provider)?.name ?? names[f.provider] ?? f.provider} 没有成功，已换下一个：{f.error}</p>
              ))}
            </section>
          )}
          {study && (
            <section ref={studyBox} class={study.source !== q ? "is-stale" : ""}>
              <header class="fx-tr-head">
                <span>AI 精读</span>
                <span class="fx-meta">{study.model ?? (study.busy ? "生成中…" : "")}</span>
                <span class="fx-spacer" />
                {study.busy ? (
                  <Btn small ghost onClick={() => stopStudy()}><Square size={12} /> 停止</Btn>
                ) : (
                  <CopyBtn text={study.text} copy={ctx.copy} />
                )}
              </header>
              {study.text && (
                <div
                  class="fx-study"
                  dangerouslySetInnerHTML={{ __html: renderMarkdown(study.text) }}
                  onClick={(e) => {
                    const link = (e.target as HTMLElement).closest("a");
                    if (link) {
                      e.preventDefault();
                      void Launcher.openExternal(link.href);
                    }
                  }}
                />
              )}
              {study.busy && !study.text && <p class="fx-hint fx-tr-pad">正在讲解，通常要十几秒…</p>}
              {study.error && (
                <div class="fx-translate-error">
                  <p>{study.error}</p>
                  {study.error.includes("设置") && <Btn small onClick={() => ctx.openSettings("translate")}>去设置</Btn>}
                </div>
              )}
            </section>
          )}
          {!dict && !online && !study && (
            <div class="fx-tr-empty fx-hint">
              <p>{q && anyService ? "按回车联网翻译" : "单词在这里直接显示释义、音标、词根、近义词和例句；句子联网翻译。在任何地方选中一个词，都能在旁边查它。"}</p>
              {dictReady === false && (
                <p>
                  还没有离线词典。<button type="button" class="dv-link" onClick={() => ctx.openSettings("translate")}>去下载</button>
                </p>
              )}
            </div>
          )}
          {dict?.found && !online && (
            <p class="fx-tr-more fx-hint">
              {!anyService ? "配置翻译服务后，按回车可以联网翻译" : dictCovers(from, to) ? `按回车联网翻译，${mod} 用 AI 精读` : `离线词典只有中英对照，按回车翻译成${langName}`}
            </p>
          )}
        </div>
      </div>
      {pick && (
        <WordPopover
          key={pick.id}
          pick={pick}
          provider={provider}
          serviceNames={names}
          sp={sp}
          ctx={ctx}
          close={() => {
            setPick(null);
            if (speaking.startsWith("pop:")) {
              stopSpeaking();
              setSpeaking("");
            }
          }}
          // 中英互译会自己判断方向；选了固定的语言时，方向跟着选中的词走。
          setQuery={(word, p) => go(word, from === "auto" && to === "auto" ? undefined : { from: p.from, to: p.to })}
        />
      )}
    </div>
  );
}
