import { useCallback, useEffect, useMemo, useRef, useState } from "preact/hooks";
import { onFileDrop } from "mygo-runtime";
import { CircleCheck, CircleHelp, FilePlus, FileSearch, FolderOpen, PencilLine, TriangleAlert, Undo2 } from "lucide-preact";
import { FileTypes, Finder, type FormatResult, type Report } from "../mygo";
import { Btn, CopyBtn, Empty, formatBytes, keepVisible } from "./ui";
import { hexRows } from "./filetype/hex";
import type { FeatureProps } from "./types";

import "./filetype/style.css";

/** 结论的颜色：对得上、要注意、认不出。 */
function tone(f: FormatResult): "ok" | "warn" | "none" {
  const v = f.report?.verdict;
  return v === "ok" ? "ok" : v === "wrong" || v === "missing" ? "warn" : "none";
}

function ToneIcon({ kind, size }: { kind: ReturnType<typeof tone>; size: number }) {
  if (kind === "ok") return <CircleCheck size={size} />;
  if (kind === "warn") return <TriangleAlert size={size} />;
  return <CircleHelp size={size} />;
}

const best = (f: FormatResult) => (f.error ? f.error : f.report?.verdict === "empty" ? "空的" : f.report?.verdict === "unknown" ? "认不出" : (f.report?.candidates[0]?.name ?? "认不出"));

/** 结果写成文字，方便发给别人。 */
function plainReport(r: Report): string {
  return [
    `文件：${r.name}（${formatBytes(r.size)}）`,
    `结论：${r.summary}`,
    ...r.candidates.map((c) => `${c.score}%　${c.name}（${c.exts.slice(0, 3).map((e) => `.${e}`).join(" ")}）：${c.why}`),
    ...r.details.map((d) => `${d.label}：${d.value}`),
  ].join("\n");
}

export function FileTypeTool({ args, ctx }: FeatureProps) {
  const [files, setFiles] = useState<FormatResult[]>([]);
  const [current, setCurrent] = useState("");
  const [busy, setBusy] = useState(false);
  const [count, setCount] = useState(0);
  /** 改过名的：现在的路径 → 原来的路径。 */
  const [renamed, setRenamed] = useState<Record<string, string>>({});
  const list = useRef<HTMLDivElement>(null);
  const run = useRef(0);

  /** 分析一批文件，换掉现在的，或者加在后面。 */
  const load = useCallback(
    async (paths: string[], append = false) => {
      if (!paths.length) return;
      const id = ++run.current;
      setBusy(true);
      try {
        const r = await FileTypes.analyze(paths);
        if (id !== run.current) return;
        if (!r.files.length) return ctx.toast("文件夹里没有文件", true);
        setFiles((old) => (append ? [...old.filter((f) => !r.files.some((n) => n.path === f.path)), ...r.files] : r.files));
        setCurrent(r.files[0]!.path);
        if (r.skipped) ctx.toast(`一次最多分析 ${r.files.length} 个，还有 ${r.skipped} 个没有分析`, true);
      } catch (e) {
        ctx.toast((e as Error).message, true);
      } finally {
        if (id === run.current) setBusy(false);
      }
    },
    [ctx],
  );

  useEffect(() => void FileTypes.count().then(setCount), []);
  useEffect(() => void load((args.files ?? "").split("\n").filter(Boolean)), [args.files]);
  // 拖进来的加到列表里；列表里原来只有一个时换掉它，不用先清空。
  useEffect(() => onFileDrop(({ paths }) => void load(paths, files.length > 1)), [load, files.length > 1]);
  useEffect(() => ctx.remember("", () => ({ files: files.map((f) => f.path).join("\n") })), [files]);
  useEffect(() => keepVisible(list.current), [current]);

  const pick = async () => {
    try {
      await load((await FileTypes.pick()) ?? [], files.length > 1);
    } catch (e) {
      ctx.toast((e as Error).message, true);
    }
  };

  /** 改名之后重新分析，放回列表里原来的位置。 */
  const refresh = async (moves: { from: string; to: string }[]) => {
    const r = await FileTypes.analyze(moves.map((m) => m.to));
    const fresh = new Map(r.files.map((f) => [f.path, f]));
    const target = new Map(moves.map((m) => [m.from, m.to]));
    setFiles((old) => old.map((f) => fresh.get(target.get(f.path) ?? "") ?? f));
    setCurrent((c) => target.get(c) ?? c);
  };

  const fixable = files.filter((f) => f.report?.suggest);
  const fix = async (targets: FormatResult[]) => {
    const moves: { from: string; to: string }[] = [];
    const failed: string[] = [];
    for (const f of targets) {
      try {
        moves.push({ from: f.path, to: await FileTypes.rename(f.path, f.report!.suggest) });
      } catch (e) {
        failed.push((e as Error).message);
      }
    }
    setRenamed((old) => ({ ...old, ...Object.fromEntries(moves.map((m) => [m.to, old[m.from] ?? m.from])) }));
    if (moves.length) await refresh(moves);
    if (failed.length) ctx.toast(failed.length === 1 ? failed[0]! : `${failed.length} 个没有改成：${failed[0]}`, true);
    else ctx.toast(moves.length === 1 ? `已改成 ${moves[0]!.to.split(/[\\/]/).pop()}` : `改好了 ${moves.length} 个`);
  };
  const restore = async (path: string) => {
    const original = renamed[path]!;
    try {
      await FileTypes.restore(path, original);
      setRenamed(({ [path]: _, ...rest }) => rest);
      await refresh([{ from: path, to: original }]);
    } catch (e) {
      ctx.toast((e as Error).message, true);
    }
  };

  const shown = files.find((f) => f.path === current) ?? files[0];

  const move = (e: KeyboardEvent) => {
    const step = e.key === "ArrowDown" ? 1 : e.key === "ArrowUp" ? -1 : 0;
    const next = files[files.findIndex((f) => f.path === current) + step];
    if (!step || !next) return;
    e.preventDefault();
    setCurrent(next.path);
  };

  if (!shown) {
    return (
      <div class="fx-page ft-empty">
        <Empty
          icon={<FileSearch size={40} strokeWidth={1.4} />}
          title={busy ? "正在分析…" : "把文件拖进来，看看它到底是什么格式"}
          desc={`只看内容，不看扩展名。没有扩展名、扩展名被改过、打不开的文件都可以试试；可以一次拖很多个，也可以拖整个文件夹。特征库里有 ${count || "几百"} 种格式。`}
        >
          <Btn primary disabled={busy} onClick={() => void pick()}>
            <FilePlus size={15} /> 选择文件
          </Btn>
        </Empty>
      </div>
    );
  }

  return (
    <div class={`fx-page ft-page${files.length > 1 ? " has-list" : ""}`}>
      <div class="ft-body">
        {files.length > 1 && (
          <div class="ft-list" ref={list} role="listbox" aria-label="文件" tabIndex={0} onKeyDown={move}>
            {files.map((f) => (
              <button
                type="button"
                key={f.path}
                role="option"
                tabIndex={-1}
                aria-selected={f === shown}
                class={`ft-item is-${tone(f)}${f === shown ? " is-selected" : ""}`}
                title={f.path}
                onClick={() => setCurrent(f.path)}
              >
                <ToneIcon kind={tone(f)} size={15} />
                <span>
                  <b>{f.name}</b>
                  <small>{f.report?.suggest ? `${best(f)} · 应为 .${f.report.suggest}` : best(f)}</small>
                </span>
              </button>
            ))}
          </div>
        )}
        <Detail key={shown.path} file={shown} original={renamed[shown.path]} ctx={ctx} onFix={() => void fix([shown])} onRestore={() => void restore(shown.path)} />
      </div>
      <div class="fx-toolbar">
        <Btn small disabled={busy} onClick={() => void pick()}>
          <FilePlus size={14} /> {files.length > 1 ? "添加文件" : "换一个文件"}
        </Btn>
        {files.length > 1 && (
          <Btn small ghost onClick={() => (setFiles([]), setRenamed({}))}>
            清空
          </Btn>
        )}
        <span class="fx-meta">{busy ? "正在分析…" : files.length > 1 ? `${files.length} 个文件` : "也可以把文件直接拖进来"}</span>
        <span class="fx-spacer" />
        {fixable.length > 1 && (
          <Btn small primary onClick={() => void fix(fixable)}>
            <PencilLine size={14} /> 改正 {fixable.length} 个扩展名
          </Btn>
        )}
      </div>
    </div>
  );
}

function Detail({ file, original, ctx, onFix, onRestore }: { file: FormatResult; original?: string; ctx: FeatureProps["ctx"]; onFix: () => void; onRestore: () => void }) {
  const [all, setAll] = useState(false);
  const r = file.report;
  const rows = useMemo(() => (r ? hexRows(r.head, r.marks, all ? 16 : 4) : []), [r, all]);
  const kind = tone(file);
  return (
    <div class="ft-detail">
      <div class="ft-head">
        <div class="ft-name">
          <b title={file.path}>{file.name}</b>
          <span>{r ? `${formatBytes(r.size)} · ${r.dir}` : file.path}</span>
        </div>
        {r && <CopyBtn text={plainReport(r)} copy={(t) => ctx.copy(t, "已复制分析结果")} />}
        <Btn small ghost icon title="在文件夹中显示" onClick={() => void Finder.reveal(file.path)}>
          <FolderOpen size={14} />
        </Btn>
      </div>

      <div class={`ft-verdict is-${kind}`} role="status">
        <ToneIcon kind={kind} size={18} />
        <span>{r ? r.summary : `读不了：${file.error}`}</span>
        {original && (
          <Btn small onClick={onRestore} title={`改回 ${original.split(/[\\/]/).pop()}`}>
            <Undo2 size={14} /> 改回去
          </Btn>
        )}
        {r?.suggest && (
          <Btn small primary onClick={onFix}>
            <PencilLine size={14} /> 改成 .{r.suggest}
          </Btn>
        )}
      </div>

      {r && r.candidates.length > 0 && (
        <section>
          <h4>可能的格式</h4>
          <div class="ft-cands">
            {r.candidates.map((c, i) => (
              <div key={c.name} class={`ft-cand${i === 0 ? " is-best" : ""}`}>
                <div class="ft-score" title={`可能性 ${c.score}%`}>
                  <b>{c.score}%</b>
                  <i style={{ "--w": `${c.score}%` }} />
                </div>
                <div class="ft-what">
                  <div>
                    <b>{c.name}</b>
                    {c.exts.slice(0, 4).map((e) => (
                      <code key={e} class={e === r.ext ? "is-on" : ""}>
                        .{e}
                      </code>
                    ))}
                    <small>{c.kind}</small>
                  </div>
                  <p>{c.why}</p>
                </div>
              </div>
            ))}
          </div>
        </section>
      )}

      {r && (r.details.length > 0 || r.candidates[0]?.mime) && (
        <section>
          <h4>文件信息</h4>
          <dl class="ft-info">
            {r.details.map((d) => (
              <div key={d.label} class={d.value.length > 18 ? "is-wide" : ""}>
                <dt>{d.label}</dt>
                <dd>{d.value}</dd>
              </div>
            ))}
            {r.candidates[0]?.mime && (
              <div class="is-wide">
                <dt>MIME 类型</dt>
                <dd>{r.candidates[0].mime}</dd>
              </div>
            )}
          </dl>
        </section>
      )}

      {rows.length > 0 && (
        <section>
          <h4>
            文件开头 {r!.marks.length > 0 && <small>标出的是对上特征的字节</small>}
            <span class="fx-spacer" />
            {r!.head.length > 4 * 32 && (
              <button type="button" class="ft-more" onClick={() => setAll(!all)}>
                {all ? "收起" : "多看一些"}
              </button>
            )}
          </h4>
          <div class="ft-hex">
            {rows.map((row) => (
              <div key={row.offset}>
                <i>{row.offset}</i>
                <span>
                  {row.cells.map((c, j) => (
                    <b key={j} class={c.marked ? "is-hit" : ""}>
                      {c.hex}
                    </b>
                  ))}
                </span>
                <em>
                  {row.cells.map((c, j) => (
                    <b key={j} class={c.marked ? "is-hit" : ""}>
                      {c.char}
                    </b>
                  ))}
                </em>
              </div>
            ))}
          </div>
        </section>
      )}
    </div>
  );
}
