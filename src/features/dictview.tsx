import type { ComponentChildren } from "preact";
import { useEffect, useState } from "preact/hooks";
import { ArrowLeft, Volume2 } from "lucide-preact";
import type { DictResult, Entry, Example } from "../mygo";
import { Btn, CopyBtn } from "./ui";
import { convert } from "./textops";

/** 词典能查的内容：几个英文单词，或十个字以内的中文。真正的判断在 Go 里，这里只为了不白跑一趟。 */
export function maybeWord(text: string) {
  const t = text.trim();
  return t.length > 0 && t.length <= 64 && !t.includes("\n");
}

/** 复制用的纯文本。 */
function plain(r: DictResult) {
  const out: string[] = [];
  for (const e of r.entries ?? []) {
    out.push([e.word, e.phonetic && `/${e.phonetic}/`].filter(Boolean).join(" "));
    for (const m of e.meanings ?? []) out.push([m.pos, m.text].filter(Boolean).join(" "));
  }
  for (const h of r.hanzi ?? []) out.push(`${h.simp} ${h.pinyin}`, ...h.defs.map((d, i) => `${i + 1}. ${d}`));
  return out.join("\n");
}

function Block({ title, children }: { title: string; children: ComponentChildren }) {
  return (
    <div class="dv-block">
      <h4>{title}</h4>
      {children}
    </div>
  );
}

function Words({ words, go }: { words: string[]; go: (w: string) => void }) {
  return (
    <div class="dv-words">
      {words.map((w) => (
        <button type="button" key={w} class="dv-word" onClick={() => go(w)}>{w}</button>
      ))}
    </div>
  );
}

function EntryView({ entry: e, speak, go }: { entry: Entry; speak: (t: string, lang: string) => void; go: (w: string) => void }) {
  const marks = [...(e.oxford ? ["牛津核心"] : []), ...(e.tags ?? [])];
  return (
    <div class="dv-entry">
      <div class="dv-head">
        <strong>{e.word}</strong>
        {e.phonetic && <span class="dv-phonetic">/{e.phonetic}/</span>}
        <Btn small ghost icon title={`朗读 ${e.word}`} onClick={() => speak(e.word, "en")}><Volume2 size={15} /></Btn>
      </div>
      {(marks.length > 0 || !!e.collins || !!e.rank) && (
        <div class="dv-marks">
          {marks.map((m) => <span key={m}>{m}</span>)}
          {!!e.collins && <span title={`柯林斯 ${e.collins} 星：星越多越常用`}>{"★".repeat(e.collins)}</span>}
          {!!e.rank && <span title="在当代语料库里按使用次数排第几">词频 {e.rank}</span>}
        </div>
      )}
      <ul class="dv-meanings">
        {(e.meanings ?? []).map((m, i) => (
          <li key={i}>{m.pos && <em>{m.pos}</em>}<span>{m.text}</span></li>
        ))}
      </ul>
      {e.forms && e.forms.length > 0 && (
        <div class="dv-forms">
          {e.forms.map((f) => (
            <span key={f.name}>{f.name} <button type="button" class="dv-link" onClick={() => go(f.word)}>{f.word}</button></span>
          ))}
        </div>
      )}
    </div>
  );
}

/** 例句库里简体繁体混着，按目标语言统一成一种。 */
function useExamples(list: Example[] | undefined, traditional: boolean) {
  const [shown, setShown] = useState<Example[]>(list ?? []);
  useEffect(() => {
    let live = true;
    setShown(list ?? []);
    if (list?.length) {
      void convert(list.map((e) => e.zh).join("\n"), traditional ? "t" : "cn")
        .then((s) => live && setShown(list.map((e, i) => ({ en: e.en, zh: s.split("\n")[i] ?? e.zh }))))
        .catch(() => undefined);
    }
    return () => {
      live = false;
    };
  }, [list, traditional]);
  return shown;
}

/** 离线词典的查询结果。点里面的词接着查，左上角可以退回去。 */
export function DictView({ result: r, traditional, back, go, speak, copy }: {
  result: DictResult;
  traditional: boolean;
  /** 上一个查的词；没有时不显示返回。 */
  back?: { word: string; run: () => void };
  go: (word: string) => void;
  speak: (text: string, lang: string) => void;
  copy: (t: string) => Promise<void>;
}) {
  const [all, setAll] = useState(false);
  useEffect(() => setAll(false), [r]);
  const examples = useExamples(r.examples, traditional);
  const senses = r.senses ?? [];
  return (
    <section class="dv">
      <header class="fx-tr-head">
        {back && <Btn small ghost icon title={`返回 ${back.word}`} onClick={back.run}><ArrowLeft size={14} /></Btn>}
        <span>{r.found ? "离线词典" : "词典里没有这个词"}</span>
        <span class="fx-spacer" />
        {r.found && <CopyBtn text={plain(r)} copy={copy} />}
      </header>
      {r.note && <p class="dv-note">{r.note}</p>}
      {(r.entries ?? []).map((e, i) => <EntryView key={`${e.word}${i}`} entry={e} speak={speak} go={go} />)}
      {(r.hanzi ?? []).map((h, i) => (
        <div class="dv-entry" key={i}>
          <div class="dv-head">
            <strong>{traditional && h.trad ? h.trad : h.simp}</strong>
            {h.trad && <span class="dv-trad">{traditional ? h.simp : h.trad}</span>}
            <span class="dv-phonetic">{h.pinyin}</span>
            <Btn small ghost icon title={`朗读 ${h.simp}`} onClick={() => speak(h.simp, "zh")}><Volume2 size={15} /></Btn>
          </div>
          <ol class="dv-defs">{h.defs.map((d, j) => <li key={j}>{d}</li>)}</ol>
        </div>
      ))}
      {r.roots && r.roots.length > 0 && (
        <Block title="词根词缀">
          {r.roots.map((x) => (
            <div class="dv-root" key={x.root}>
              <div><strong>{x.root}</strong> {x.meaning}<span class="fx-meta"> {[x.origin, x.class].filter(Boolean).join(" · ")}</span></div>
              {x.words && x.words.length > 0 && <Words words={x.words} go={go} />}
            </div>
          ))}
        </Block>
      )}
      {r.synonyms && r.synonyms.length > 0 && <Block title="近义词"><Words words={r.synonyms} go={go} /></Block>}
      {r.antonyms && r.antonyms.length > 0 && <Block title="反义词"><Words words={r.antonyms} go={go} /></Block>}
      {r.compare && (
        <Block title="近义词辨析">
          {r.compare.intro && <p class="dv-intro">{r.compare.intro}</p>}
          <ul class="dv-compare">
            {r.compare.items.map((m, i) => (
              <li key={i}>{m.pos && <button type="button" class="dv-link" onClick={() => go(m.pos!)}>{m.pos}</button>} {m.text}</li>
            ))}
          </ul>
        </Block>
      )}
      {examples.length > 0 && (
        <Block title="例句">
          <ul class="dv-examples">
            {examples.map((e) => (
              <li key={e.en}>
                <div>{e.en}<Btn small ghost icon title="朗读例句" onClick={() => speak(e.en, "en")}><Volume2 size={13} /></Btn></div>
                <div class="fx-meta">{e.zh}</div>
              </li>
            ))}
          </ul>
        </Block>
      )}
      {senses.length > 0 && (
        <Block title="英英释义">
          <ol class="dv-senses">
            {(all ? senses : senses.slice(0, 3)).map((s, i) => (
              <li key={i}>
                {s.pos && <em>{s.pos}</em>} {s.gloss}
                {s.examples?.map((x) => <div class="fx-meta" key={x}>“{x}”</div>)}
              </li>
            ))}
          </ol>
          {senses.length > 3 && !all && <button type="button" class="dv-link" onClick={() => setAll(true)}>还有 {senses.length - 3} 条</button>}
        </Block>
      )}
      {r.suggest && r.suggest.length > 0 && (
        <Block title={r.found ? "相关的词" : "是不是要找"}>
          <div class="dv-suggest">
            {r.suggest.map((s) => (
              <button type="button" key={s.word} onClick={() => go(s.word)}><strong>{s.word}</strong><span>{s.text}</span></button>
            ))}
          </div>
        </Block>
      )}
    </section>
  );
}
