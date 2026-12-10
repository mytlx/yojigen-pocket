import { useCallback, useEffect, useRef, useState } from "preact/hooks";
import { Channel } from "mygo-runtime";
import { ArrowLeftRight, BookOpenText, Settings2, Square, Volume2 } from "lucide-preact";
import { Dictionary, Launcher, Translator, events, type DictResult, type Language, type Result, type TranslateEvent } from "../mygo";
import { Btn, CopyBtn, useDebounced, useFocus } from "./ui";
import type { FeatureProps } from "./types";
import { DictView, maybeWord } from "./dictview";
import { renderMarkdown } from "../shared/markdown";
import { speak, stopSpeaking } from "../shared/speech";

const names: Record<string, string> = { claude: "Claude", openai: "OpenAI 兼容", youdao: "有道", baidu: "百度" };

function guessLang(text: string) {
  const han = (text.match(/\p{Script=Han}/gu) ?? []).length;
  const kana = (text.match(/[぀-ヿ]/g) ?? []).length;
  const hangul = (text.match(/[가-힯]/g) ?? []).length;
  if (kana > 0) return "ja";
  if (hangul > 0) return "ko";
  return han / Math.max(text.replace(/\s/g, "").length, 1) > 0.2 ? "zh" : "en";
}

interface StudyState {
  source: string;
  text: string;
  model?: string;
  busy: boolean;
  error?: string;
}

/**
 * 翻译，分三层：
 * 1. 离线词典：边输入边查，不联网；
 * 2. 翻译服务：按回车才联网，按设置里的优先级从上往下试；
 * 3. AI 精读：只有点了才调用大模型，细讲词义、词源、语法。
 */
export function TranslateTool({ input, ctx }: FeatureProps) {
  const [text, setText] = useState(input);
  const [langs, setLangs] = useState<Language[]>([]);
  const [from, setFrom] = useState("auto");
  const [to, setTo] = useState("auto");
  const [provider, setProvider] = useState(""); // 空：按优先级自动选
  const [order, setOrder] = useState<string[]>([]);
  const [ready, setReady] = useState<Record<string, boolean> | null>(null);
  const [dictReady, setDictReady] = useState<boolean | null>(null);
  const [dict, setDict] = useState<DictResult | null>(null);
  const [trail, setTrail] = useState<string[]>([]);
  const [result, setResult] = useState<Result | null>(null);
  const [source, setSource] = useState(""); // 译文对应的原文
  const [using, setUsing] = useState("");
  const [partial, setPartial] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [study, setStudy] = useState<StudyState | null>(null);
  const [speaking, setSpeaking] = useState("");
  const [composing, setComposing] = useState(false);
  const area = useFocus<HTMLTextAreaElement>();
  const studyBox = useRef<HTMLElement>(null);
  const opts = useRef({ autoSpeak: false, dictFirst: true });
  const channel = useRef<{ close(): void } | null>(null);
  const studyChannel = useRef<{ close(): void } | null>(null);
  const seq = useRef(0);
  const studySeq = useRef(0);
  const lookupSeq = useRef(0);

  const q = text.trim();
  const mod = ctx.platform === "darwin" ? "⇧⌘↩" : "Ctrl+Shift+Enter";

  const say = (id: string, content: string, lang: string) => {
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
  };

  const clearOnline = () => {
    seq.current++;
    channel.current?.close();
    setResult(null);
    setPartial("");
    setError("");
    setBusy(false);
  };
  const stopStudy = () => {
    studySeq.current++;
    studyChannel.current?.close();
    setStudy((s) => (s ? (s.text ? { ...s, busy: false } : null) : null));
  };

  const run = useCallback(
    (src = text, o: { from?: string; to?: string; provider?: string } = {}) => {
      const content = src.trim();
      clearOnline();
      if (!content) return;
      const my = seq.current;
      setBusy(true);
      setSource(content);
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
            void speak(ev.result.text, ev.result.to, { onEnd: () => setSpeaking(""), onNote: (n) => ctx.toast(n, true) }).catch(() => setSpeaking(""));
          }
        }
      });
      channel.current = ch;
      Translator.translate({ text: content, from: o.from ?? from, to: o.to ?? to, provider: o.provider ?? provider }, ch)
        .catch((e: Error) => my === seq.current && setError(e.message))
        .finally(() => my === seq.current && setBusy(false));
    },
    [text, from, to, provider],
  );

  const runStudy = () => {
    if (!q) return;
    studyChannel.current?.close();
    const my = ++studySeq.current;
    let buffer = "";
    let frame = 0;
    setStudy({ source: q, text: "", busy: true });
    const ch = new Channel<string>((part) => {
      buffer += part;
      // 生成得快时一帧里会来好几段，合在一起再画。
      if (!frame) {
        frame = requestAnimationFrame(() => {
          frame = 0;
          if (my === studySeq.current) setStudy((s) => s && { ...s, text: buffer });
        });
      }
    });
    studyChannel.current = ch;
    Translator.study(q, ch)
      .then((model) => my === studySeq.current && setStudy((s) => s && { ...s, text: buffer, model, busy: false }))
      .catch((e: Error) => my === studySeq.current && setStudy((s) => s && { ...s, text: buffer, error: e.message, busy: false }));
    setTimeout(() => studyBox.current?.scrollIntoView({ block: "nearest", behavior: "smooth" }), 60);
  };

  const lookup = async (word: string): Promise<DictResult | null> => {
    const my = ++lookupSeq.current;
    if (!maybeWord(word)) {
      setDict(null);
      return null;
    }
    const r = await Dictionary.lookup(word).catch(() => null);
    if (my !== lookupSeq.current) return null;
    const shown = r && (r.found || r.suggest?.length) ? r : null;
    setDict(shown);
    return shown;
  };

  /** 换成另一段原文：先查词典；查不到（或设置里要求）才联网。 */
  const load = async (value: string, o?: { from: string; to: string }) => {
    setText(value);
    clearOnline();
    stopStudy();
    setStudy(null);
    const r = await lookup(value);
    if (value.trim() && !(r?.found && opts.current.dictFirst)) run(value, o);
  };

  /** 点词典里的词：接着查它，不联网，可以退回来。 */
  const go = (word: string) => {
    setTrail((t) => [...t, text]);
    setText(word);
    clearOnline();
    setStudy(null);
    void lookup(word);
  };
  const goBack = () => {
    const word = trail[trail.length - 1];
    if (word === undefined) return;
    setTrail(trail.slice(0, -1));
    setText(word);
    clearOnline();
    setStudy(null);
    void lookup(word);
  };

  const typed = useDebounced(composing ? "" : text, 140);
  const first = useRef(true);
  useEffect(() => {
    if (first.current) {
      first.current = false;
      return;
    }
    if (!composing && typed.trim() !== (dict?.query ?? "")) void lookup(typed);
  }, [typed]);

  useEffect(() => {
    const status = () => {
      void Translator.serviceStatus().then(setReady);
      void Dictionary.status().then((l) => setDictReady(l.some((s) => s.installed)));
    };
    void Translator.languages().then(setLangs);
    void Launcher.config().then((v) => {
      const t = v.config.translate;
      setFrom(t.from);
      setTo(t.to);
      setOrder(t.services.map((s) => s.id));
      opts.current = { autoSpeak: t.autoSpeak, dictFirst: t.dictFirst };
      if (input.trim()) void load(input, { from: t.from, to: t.to });
    });
    status();
    const offs = [
      events.configChanged.on((v) => {
        const t = v.config.translate;
        opts.current = { autoSpeak: t.autoSpeak, dictFirst: t.dictFirst };
        setOrder(t.services.map((s) => s.id));
        status();
      }),
      events.dictChanged.on((l) => setDictReady(l.some((s) => s.installed))),
    ];
    // 密钥存在系统钥匙串里，改了没有事件；从设置窗口切回来时再看一次。
    window.addEventListener("focus", status);
    return () => {
      offs.forEach((off) => off());
      window.removeEventListener("focus", status);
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

  useEffect(() => ctx.remember(text), [text]);
  const output = result?.text ?? partial;
  const srcLang = from === "auto" ? guessLang(text) : from;
  const dstLang = result?.to ?? (to === "auto" ? (srcLang === "zh" ? "en" : "zh") : to);
  const online = busy || !!output || !!error;
  const anyService = ready ? order.some((id) => ready[id]) : true;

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
        <select class="ui-select" aria-label="原文语言" value={from} onChange={(e) => { const v = (e.target as HTMLSelectElement).value; setFrom(v); run(text, { from: v }); }}>
          {langs.map((l) => <option key={l.code} value={l.code}>{l.name}</option>)}
        </select>
        <Btn small ghost icon title="交换语言" disabled={from === "auto"} onClick={() => { const f = to === "auto" ? "auto" : to; setFrom(f); setTo(from); run(text, { from: f, to: from }); }}>
          <ArrowLeftRight size={14} />
        </Btn>
        <select class="ui-select" aria-label="目标语言" value={to} onChange={(e) => { const v = (e.target as HTMLSelectElement).value; setTo(v); run(text, { to: v }); }}>
          {langs.map((l) => <option key={l.code} value={l.code}>{l.code === "auto" ? "自动（中↔英）" : l.name}</option>)}
        </select>
        <span class="fx-spacer" />
        <select
          class="ui-select"
          aria-label="翻译服务"
          title="自动：按设置里的优先级从上往下试，失败就换下一个"
          value={provider}
          onChange={(e) => { const v = (e.target as HTMLSelectElement).value; setProvider(v); run(text, { provider: v }); }}
        >
          <option value="">自动选择服务</option>
          {order.map((id) => <option key={id} value={id}>{names[id]}{ready && !ready[id] ? "（未配置）" : ""}</option>)}
        </select>
        <Btn small ghost icon title="翻译设置" onClick={() => ctx.openSettings("translate")}>
          <Settings2 size={15} />
        </Btn>
      </div>
      <div class="fx-split fx-tr fx-grow-1">
        <div class="fx-out fx-src">
          <textarea
            ref={area}
            class="ui-area fx-translate-src"
            placeholder="输入单词或句子。单词直接查离线词典；按回车联网翻译（Shift+回车换行）"
            value={text}
            onCompositionStart={() => setComposing(true)}
            onCompositionEnd={() => setComposing(false)}
            onInput={(e) => {
              setText((e.target as HTMLTextAreaElement).value);
              setTrail([]);
            }}
            onKeyDown={(e) => {
              if (e.key === "Enter" && !e.shiftKey && !e.isComposing) {
                e.preventDefault();
                run();
              }
            }}
          />
          <div class="fx-out-bar">
            <Btn small ghost icon title={speaking === "src" ? "停止" : "朗读原文"} disabled={!q} on={speaking === "src"} onClick={() => say("src", text, srcLang)}>
              {speaking === "src" ? <Square size={13} /> : <Volume2 size={15} />}
            </Btn>
            <span class="fx-meta">{Array.from(text).length} 字</span>
            <span class="fx-spacer" />
            <Btn small title={`AI 精读：用大模型细讲词义、词源、语法（${mod}）`} disabled={!q || study?.busy} onClick={runStudy}>
              <BookOpenText size={14} /> 精读
            </Btn>
            <Btn small primary title="联网翻译（回车）" disabled={!q || busy} onClick={() => run()}>
              {busy ? <span class="ui-spinner" /> : null} 翻译
            </Btn>
          </div>
        </div>
        <div class="fx-out fx-dst fx-scroll">
          {dict && (
            <DictView
              result={dict}
              traditional={to === "zh-TW"}
              back={trail.length ? { word: trail[trail.length - 1]!, run: goBack } : undefined}
              go={go}
              speak={(t, lang) => say(`dict:${t}`, t, lang)}
              copy={ctx.copy}
            />
          )}
          {online && (
            <section class={source !== q && !busy ? "is-stale" : ""}>
              <header class="fx-tr-head">
                <span>翻译</span>
                {(result || busy) && <span class="fx-meta">{names[result?.provider ?? using] ?? ""}</span>}
                <span class="fx-spacer" />
                {output && (
                  <>
                    <Btn small ghost icon title={speaking === "dst" ? "停止" : "朗读译文"} on={speaking === "dst"} onClick={() => say("dst", output, dstLang)}>
                      {speaking === "dst" ? <Square size={13} /> : <Volume2 size={15} />}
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
                  {output || <span class="fx-hint">翻译中…</span>}
                  {result?.phonetic && <div class="fx-phonetic">{result.phonetic}</div>}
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
                <p class="fx-tr-failed" key={f.provider}>{names[f.provider]} 没有成功，已换下一个：{f.error}</p>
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
                  <Btn small ghost onClick={stopStudy}><Square size={12} /> 停止</Btn>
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
              <p>{q && anyService ? "按回车联网翻译" : "单词在这里直接显示释义、音标、词根、近义词和例句；句子按回车翻译。"}</p>
              {dictReady === false && (
                <p>
                  还没有离线词典。<button type="button" class="dv-link" onClick={() => ctx.openSettings("translate")}>去下载</button>
                </p>
              )}
            </div>
          )}
          {dict?.found && !online && (
            <p class="fx-tr-more fx-hint">
              {anyService ? <>按回车联网翻译，{mod} 用 AI 精读</> : <>配置翻译服务后，按回车可以联网翻译</>}
            </p>
          )}
        </div>
      </div>
    </div>
  );
}
