import { useEffect, useRef, useState } from "preact/hooks";
import { createPortal } from "preact/compat";
import { Channel } from "mygo-runtime";
import { BookOpenText, CornerDownLeft, Languages, Square, X } from "lucide-preact";
import { Dictionary, Launcher, Translator, type DictResult, type Result, type TranslateEvent } from "../mygo";
import { renderMarkdown } from "../shared/markdown";
import { Btn, CopyBtn } from "./ui";
import { Defs, SpeakBtn, type Speaker } from "./dictview";
import { guessLang, placePopover, type Box } from "./translateflow";
import type { FeatureProps } from "./types";
import "../shared/menu.css"; // --menu-bg

/** 选中的一个词。 */
export interface Pick {
  id: number;
  word: string;
  /** 它所在的句子；从词典里选的、或者单独一个词时为空。 */
  context: string;
  from: string;
  to: string;
  rect: Box;
}

interface Online {
  text: string;
  busy: boolean;
  result?: Result;
  error?: string;
}

interface Lesson {
  text: string;
  busy: boolean;
  model?: string;
  error?: string;
}

/**
 * 划词浮窗：选中一个词，就在旁边查它。先查离线词典；点了才联网翻译或用 AI 讲解。
 * 和主查询互不影响，点「设为当前查询」才换过去。
 */
export function WordPopover({ pick, provider, serviceNames, sp, ctx, close, setQuery }: {
  pick: Pick;
  provider: string;
  serviceNames: Record<string, string>;
  sp: Speaker;
  ctx: FeatureProps["ctx"];
  close: () => void;
  setQuery: (word: string, pick: Pick) => void;
}) {
  const box = useRef<HTMLDivElement>(null);
  const [word, setWord] = useState(pick.word);
  const [dict, setDict] = useState<DictResult | null>();
  const [online, setOnline] = useState<Online | null>(null);
  const [lesson, setLesson] = useState<Lesson | null>(null);
  const channels = useRef<{ online?: Channel<TranslateEvent>; lesson?: Channel<string> }>({});
  const latest = useRef(close);
  latest.current = close;
  // 在浮窗里换了一个词，原来的句子就对不上了。
  const context = word === pick.word ? pick.context : "";

  const stop = () => {
    channels.current.online?.close();
    channels.current.lesson?.close();
    channels.current = {};
  };

  useEffect(() => {
    let live = true;
    stop();
    setDict(undefined);
    setOnline(null);
    setLesson(null);
    void Dictionary.lookup(word)
      .catch(() => null)
      .then((r) => live && setDict(r));
    return () => {
      live = false;
    };
  }, [word]);

  useEffect(() => {
    const inside = (e: Event) => e.target instanceof Node && box.current?.contains(e.target);
    const away = (e: Event) => {
      if (!inside(e) && !(e.target as Element).closest?.(".pk-ctx")) latest.current();
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || e.isComposing || document.querySelector(".pk-ctx")) return;
      // 只关浮窗，不要连功能页一起退出去。
      e.preventDefault();
      e.stopImmediatePropagation();
      latest.current();
    };
    const gone = () => latest.current();
    window.addEventListener("mousedown", away, true);
    window.addEventListener("scroll", away, true);
    window.addEventListener("keydown", onKey, true);
    window.addEventListener("resize", gone);
    return () => {
      window.removeEventListener("mousedown", away, true);
      window.removeEventListener("scroll", away, true);
      window.removeEventListener("keydown", onKey, true);
      window.removeEventListener("resize", gone);
      stop();
    };
  }, []);

  const translate = () => {
    channels.current.online?.close();
    setOnline({ text: "", busy: true });
    const ch = new Channel<TranslateEvent>((ev) => {
      if (channels.current.online !== ch) return;
      if (ev.kind === "start") setOnline({ text: "", busy: true });
      if (ev.kind === "delta") setOnline((o) => o && { ...o, text: o.text + (ev.text ?? "") });
      if (ev.kind === "result" && ev.result) setOnline({ text: ev.result.text, busy: false, result: ev.result });
    });
    channels.current.online = ch;
    const mine = () => channels.current.online === ch;
    Translator.translate({ text: word, from: pick.from, to: pick.to, provider }, ch)
      .then(() => mine() && setOnline((o) => o && { ...o, busy: false }))
      .catch((e: Error) => mine() && setOnline((o) => ({ text: o?.text ?? "", busy: false, error: e.message })));
  };

  const explain = () => {
    channels.current.lesson?.close();
    let text = "";
    let frame = 0;
    setLesson({ text, busy: true });
    const ch = new Channel<string>((part) => {
      text += part;
      frame ||= requestAnimationFrame(() => {
        frame = 0;
        if (mine()) setLesson((l) => l && { ...l, text });
      });
    });
    const mine = () => channels.current.lesson === ch;
    channels.current.lesson = ch;
    Translator.study({ text: word, from: pick.from, to: pick.to, context, concise: true }, ch)
      .then((model) => mine() && setLesson({ text, model, busy: false }))
      .catch((e: Error) => mine() && setLesson({ text, busy: false, error: e.message }));
  };
  const stopLesson = () => {
    channels.current.lesson?.close();
    channels.current.lesson = undefined;
    setLesson((l) => (l?.text ? { ...l, busy: false } : null));
  };

  const problem = (message: string) => (
    <div class="wp-error">
      {message}
      {message.includes("设置") && <button type="button" class="dv-link" onClick={() => ctx.openSettings("translate")}>去设置</button>}
    </div>
  );

  const place = placePopover(pick.rect, { width: window.innerWidth, height: window.innerHeight });
  const entries = dict?.entries ?? [];
  const hanzi = dict?.hanzi ?? [];
  const phonetic = entries[0]?.phonetic ? `/${entries[0].phonetic}/` : (hanzi[0]?.pinyin ?? "");
  const lang = pick.from === "auto" || word !== pick.word ? guessLang(word) : pick.from;
  const roots = (dict?.roots ?? []).slice(0, 3);
  const synonyms = (dict?.synonyms ?? []).slice(0, 5);

  return createPortal(
    <div
      ref={box}
      class="wp"
      role="dialog"
      aria-label={`查词：${word}`}
      style={{
        left: `${place.left}px`,
        width: `${place.width}px`,
        top: place.top === undefined ? "auto" : `${place.top}px`,
        bottom: place.bottom === undefined ? "auto" : `${place.bottom}px`,
        maxHeight: `${place.maxHeight}px`,
      }}
      // 点按钮不抢焦点：原文框里的选区和光标都还在。
      onMouseDown={(e) => (e.target as Element).closest("button") && e.preventDefault()}
    >
      <header class="wp-head">
        <strong>{word}</strong>
        {phonetic && <span class="dv-phonetic">{phonetic}</span>}
        <SpeakBtn sp={sp} id={`pop:${word}`} text={word} lang={lang} title={`朗读 ${word}`} />
        <span class="fx-spacer" />
        <Btn small ghost icon title="关闭（Esc）" onClick={close}><X size={14} /></Btn>
      </header>
      <div class="wp-body">
        {dict?.note && <p class="wp-note">{dict.note}</p>}
        {entries.map((e, i) => (
          <div class="wp-entry" key={`${e.word}${i}`}>
            {i > 0 && <div class="wp-sub"><strong>{e.word}</strong> {e.phonetic && <span class="dv-phonetic">/{e.phonetic}/</span>}</div>}
            <ul class="dv-meanings">
              {(e.meanings ?? []).slice(0, 5).map((m, j) => <li key={j}>{m.pos && <em>{m.pos}</em>}<span>{m.text}</span></li>)}
            </ul>
            {e.forms && e.forms.length > 0 && <div class="dv-forms">{e.forms.map((f) => <span key={f.name}>{f.name} {f.word}</span>)}</div>}
          </div>
        ))}
        {hanzi.map((h, i) => (
          <div class="wp-entry" key={i}>
            {i > 0 && <div class="wp-sub dv-phonetic">{h.pinyin}</div>}
            <Defs defs={h.defs.slice(0, 5)} sp={sp} />
          </div>
        ))}
        {(roots.length > 0 || synonyms.length > 0) && (
          <div class="wp-tags">
            {roots.map((r) => <span key={r.root} title="词根词缀">{r.root} {r.meaning}</span>)}
            {synonyms.map((w) => <button type="button" key={w} title={`近义词，点一下查 ${w}`} onClick={() => setWord(w)}>{w}</button>)}
          </div>
        )}
        {dict !== undefined && !dict?.found && (
          <div class="wp-miss">
            离线词典里没有。
            {dict?.suggest && dict.suggest.length > 0 && (
              <>是不是要找 {dict.suggest.slice(0, 4).map((s) => <button type="button" class="dv-link" key={s.word} title={s.text} onClick={() => setWord(s.word)}>{s.word}</button>)}</>
            )}
          </div>
        )}
        {online && (
          <section class="wp-part" data-part="online">
            <h5>
              在线翻译 <span class="fx-meta">{serviceNames[online.result?.provider ?? ""] ?? ""}</span>
              <span class="fx-spacer" />
              {online.result && (
                <>
                  <SpeakBtn sp={sp} id="pop:online" text={online.text} lang={online.result.to} title="朗读译文" size={14} />
                  <CopyBtn text={online.text} copy={ctx.copy} />
                </>
              )}
            </h5>
            {online.error ? problem(online.error) : <div>{online.text || <span class="fx-hint">翻译中…</span>}</div>}
            {online.result?.tPhonetic && <div class="dv-phonetic">/{online.result.tPhonetic}/</div>}
            {online.result?.explains?.map((x) => <div class="fx-meta" key={x}>{x}</div>)}
          </section>
        )}
        {lesson && (
          <section class="wp-part" data-part="lesson">
            <h5>
              AI 讲解 <span class="fx-meta">{lesson.model ?? ""}</span>
              <span class="fx-spacer" />
              {lesson.busy ? <Btn small ghost onClick={stopLesson}><Square size={11} /> 停止</Btn> : <CopyBtn text={lesson.text} copy={ctx.copy} />}
            </h5>
            {context && <p class="wp-context" title={context}>结合句子：{context}</p>}
            {lesson.text && (
              <div
                class="fx-study wp-study"
                dangerouslySetInnerHTML={{ __html: renderMarkdown(lesson.text) }}
                onClick={(e) => {
                  const link = (e.target as HTMLElement).closest("a");
                  if (!link) return;
                  e.preventDefault();
                  void Launcher.openExternal(link.href);
                }}
              />
            )}
            {lesson.busy && !lesson.text && <span class="fx-hint">正在讲解…</span>}
            {lesson.error && problem(lesson.error)}
          </section>
        )}
      </div>
      <footer class="wp-foot">
        <Btn small primary={dict !== undefined && !dict?.found && !online} disabled={online?.busy} onClick={translate}><Languages size={14} /> 在线翻译</Btn>
        <Btn small disabled={lesson?.busy} title={context ? "结合所在的句子讲解" : "讲解这个词"} onClick={explain}><BookOpenText size={14} /> AI 讲解</Btn>
        <span class="fx-spacer" />
        <Btn small ghost title="设为当前查询：换到主界面里查，可以返回" onClick={() => setQuery(word, pick)}><CornerDownLeft size={14} /> 设为当前查询</Btn>
      </footer>
    </div>,
    document.body,
  );
}
