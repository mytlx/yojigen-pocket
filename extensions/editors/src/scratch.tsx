import { useCallback, useEffect, useMemo, useRef, useState } from "preact/hooks";
import type { EditorView } from "@codemirror/view";
import { selectAll, toggleComment } from "@codemirror/commands";
import { openSearchPanel } from "@codemirror/search";
import {
  AppWindow, ClipboardPaste, Copy, CopyPlus, CornerDownLeft, CornerLeftUp, Eraser, ExternalLink, FilePlus2, FileText, FolderOpen, Link, MessageSquareCode, PanelLeftClose, PanelLeftOpen,
  Pencil, Play, Plus, RefreshCw, RotateCcw, Scissors, Search, Sparkles, Square, TextSelect, Trash2, WrapText, X,
} from "lucide-preact";
import { editorClipboard, Scratch, type FeatureProps, type Node, type RunEvent, type ScratchLang } from "./host";
import { removeWorkspaceDocs, syncWorkspaceIndex, upsertWorkspaceDoc } from "./searchIndex";
import { CodeEditor } from "./code/editor";
import { LangPicker } from "./code/langpick";
import { languages } from "./code/languages";
import { canFormatLocally, formatCode } from "./code/format";
import { AnsiParser, stripAnsi } from "./code/ansi";
import { completeStatement, newLineAbove } from "./code/smartenter";
import { clamp, clampDragWidth, compileFileSearch, computePanelWidths, DEFAULT_SIDEBAR_W, sortTreeNodes } from "./notes/sidebar";
import { Btn, Empty } from "../../../src/features/ui";
import { Splitter } from "../../../src/features/json/splitter";
import { menuOpen, showMenu, showMenuAt, type MenuEntry } from "../../../src/shared/menu";

/** 新建草稿时放进去的几行，点一下运行就能看到结果。 */
const templates: Record<string, string> = {
  python: 'print("你好，Pocket")\n',
  javascript: 'console.log("你好，Pocket");\n',
  typescript: 'const who: string = "Pocket";\nconsole.log(`你好，${who}`);\n',
  go: 'package main\n\nimport "fmt"\n\nfunc main() {\n\tfmt.Println("你好，Pocket")\n}\n',
  shell: 'echo "你好，Pocket"\n',
  powershell: 'Write-Output "你好，Pocket"\n',
  batch: "@echo off\necho 你好，Pocket\n",
  java: 'public class Main {\n    public static void main(String[] args) {\n        System.out.println("你好，Pocket");\n    }\n}\n',
  c: '#include <stdio.h>\n\nint main(void) {\n    printf("你好，Pocket\\n");\n    return 0;\n}\n',
  cpp: '#include <iostream>\n\nint main() {\n    std::cout << "你好，Pocket" << std::endl;\n    return 0;\n}\n',
  rust: 'fn main() {\n    println!("你好，Pocket");\n}\n',
  ruby: 'puts "你好，Pocket"\n',
  php: '<?php\necho "你好，Pocket\\n";\n',
  lua: 'print("你好，Pocket")\n',
  perl: 'print "你好，Pocket\\n";\n',
  swift: 'print("你好，Pocket")\n',
  kotlin: 'println("你好，Pocket")\n',
  r: 'cat("你好，Pocket\\n")\n',
  html: "<!doctype html>\n<html>\n  <body>\n    <h1>你好，Pocket</h1>\n  </body>\n</html>\n",
  sql: "SELECT id, name\nFROM users\nWHERE created_at > '2026-01-01'\nORDER BY id DESC;\n",
  json: '{\n  "name": "pocket"\n}\n',
};

interface Line {
  kind: "stdout" | "stderr" | "info";
  text: string;
}

const extOf = (path: string) => (path.includes(".") ? path.slice(path.lastIndexOf(".")).toLowerCase() : "");
const stemOf = (path: string) => (path.includes(".") ? path.slice(0, path.lastIndexOf(".")) : path);

/** 编辑中的草稿。改名只换 path，对象还是同一个，排着队的保存就不会写回旧名字。 */
interface Doc {
  id: number;
  path: string;
  code: string;
  dirty: boolean;
}

interface Layout {
  sideHidden: boolean;
  sideWidth: number;
  /** 编辑区占编辑区和输出区总高度的比例。 */
  split: number;
  sort: "modified" | "name";
  wrap: boolean;
}
const defaultLayout: Layout = { sideHidden: false, sideWidth: DEFAULT_SIDEBAR_W, split: 0.62, sort: "modified", wrap: false };

/** 选中一段就能单独运行的语言（不用 main 函数、不用编译）。 */
const snippetLangs = new Set(["python", "javascript", "typescript", "shell", "powershell", "batch", "ruby", "lua", "perl", "swift", "kotlin", "r"]);

/** 代码草稿：像 IDEA 的 Scratches，随手写一段、跑一下，文件一直留着。 */
export function ScratchTool({ input, args, ctx }: FeatureProps) {
  const [langs, setLangs] = useState<ScratchLang[]>([]);
  const [files, setFiles] = useState<Node[]>([]);
  const [docId, setDocId] = useState(0);
  const [path, setPath] = useState("");
  const [code, setCode] = useState("");
  const [loaded, setLoaded] = useState(false);
  const [layout, setLayoutState] = useState<Layout>(defaultLayout);
  const [dragWidth, setDragWidth] = useState<number | null>(null);
  const [pageWidth, setPageWidth] = useState(0);
  const [query, setQuery] = useState("");
  const [running, setRunning] = useState(false);
  const [lines, setLines] = useState<Line[]>([]);
  // 输出里的终端颜色码画成颜色（标准输出和错误输出各记各的样式）。
  const rendered = useMemo(() => {
    const parsers = { stdout: new AnsiParser(), stderr: new AnsiParser() };
    return lines.flatMap((l) => (l.kind === "info" ? [{ kind: l.kind, text: l.text, cls: "", color: undefined as string | undefined }] : parsers[l.kind].push(l.text).map((sp) => ({ kind: l.kind, text: sp.text, cls: sp.cls, color: sp.color }))));
  }, [lines]);
  const [exit, setExit] = useState<RunEvent | null>(null);
  const [stdin, setStdin] = useState("");
  const [showStdin, setShowStdin] = useState(false);
  const [preview, setPreview] = useState("");
  const [cursor, setCursor] = useState({ line: 1, col: 1, selected: 0 });
  const [renaming, setRenaming] = useState("");
  const [confirmDelete, setConfirmDelete] = useState("");
  const [menuFor, setMenuFor] = useState("");
  const view = useRef<EditorView | null>(null);
  const page = useRef<HTMLDivElement>(null);
  const listBox = useRef<HTMLDivElement>(null);
  const outBox = useRef<HTMLPreElement>(null);
  const saveTimer = useRef<ReturnType<typeof setTimeout>>();
  const confirmTimer = useRef<ReturnType<typeof setTimeout>>();
  const layoutTimer = useRef<ReturnType<typeof setTimeout>>();
  const doc = useRef<Doc>({ id: 0, path: "", code: "", dirty: false });
  const layoutRef = useRef(layout);
  const renamingRef = useRef("");
  const queue = useRef<Promise<unknown>>(Promise.resolve());
  const mac = ctx.platform === "darwin";
  const mod = mac ? "⌘" : "Ctrl+";
  const fail = (e: unknown) => ctx.toast(e instanceof Error ? e.message : String(e), true);

  const langOf = useCallback((p: string) => langs.find((l) => l.ext === extOf(p) || (l.id === "javascript" && extOf(p) === ".mjs") || (l.id === "yaml" && extOf(p) === ".yml"))?.id ?? "text", [langs]);
  const nameOf = (id: string) => langs.find((l) => l.id === id)?.name ?? id;
  const lang = langOf(path);
  const info = langs.find((l) => l.id === lang);
  const picker = useMemo(() => languages.filter((l) => langs.some((x) => x.id === l.id)), [langs]);

  const setLayout = (patch: Partial<Layout>) => {
    layoutRef.current = { ...layoutRef.current, ...patch };
    setLayoutState(layoutRef.current);
    // 拖动时一秒变几十次，停下来再存。
    clearTimeout(layoutTimer.current);
    layoutTimer.current = setTimeout(() => Scratch.setLayout(layoutRef.current), 250);
  };

  /**
   * 写入、改名、删除排成一队，一个做完再做下一个。
   * 以前保存和改名是同时发出去的：保存晚到一步，就会照旧名字把文件又写出来，看着像是“改语言变成了新建文件”。
   */
  const enqueue = <T,>(job: () => Promise<T>): Promise<T> => {
    const next = queue.current.then(job);
    queue.current = next.catch(() => undefined);
    return next;
  };
  const writeNow = async (d: Doc) => {
    if (!d.path || !d.dirty) return;
    d.dirty = false;
    try {
      await Scratch.write(d.path, d.code);
      void upsertWorkspaceDoc("scratch", d.path, d.code);
    } catch (e) {
      d.dirty = true;
      throw e;
    }
  };
  const refresh = () => Scratch.list().then((list) => setFiles((list ?? []).filter((n) => !n.isDir)), fail);
  // 保存当前这份。成功（或没有要存的）返回 true；失败时提示一下、保留未保存的状态，返回 false。
  const flush = (): Promise<boolean> => {
    clearTimeout(saveTimer.current);
    const d = doc.current;
    return enqueue(() => writeNow(d)).then(
      () => true,
      (e) => {
        fail(e);
        return false;
      },
    );
  };
  const show = (d: Omit<Doc, "id">) => {
    doc.current = { ...d, id: doc.current.id + 1 };
    setDocId(doc.current.id);
    setPath(d.path);
    setCode(d.code);
    setLines([]);
    setExit(null);
    setPreview("");
    Scratch.setLast(d.path);
  };
  const open = async (p: string) => {
    // 这份没存上就不切走：切过去会用另一份的内容替换编辑器，没存的改动就丢了。
    if (!(await flush())) {
      setLoaded(true);
      return;
    }
    try {
      const text = await enqueue(() => Scratch.read(p));
      show({ path: p, code: text, dirty: false });
    } catch (e) {
      fail(e);
      void refresh();
    }
    setLoaded(true);
  };
  const create = async (id: string, content?: string) => {
    try {
      void flush();
      const ext = langs.find((l) => l.id === id)?.ext ?? ".txt";
      const p = await enqueue(() => Scratch.createFile(`scratch${ext}`, content ?? templates[id] ?? ""));
      setQuery("");
      await refresh();
      await open(p);
      view.current?.focus();
    } catch (e) {
      fail(e);
    }
  };

  useEffect(() => {
    void Promise.all([Scratch.languages(), Scratch.list(), Scratch.getLast(), Scratch.getLayout<Partial<Layout>>()]).then(([ls, list, last, saved]) => {
      layoutRef.current = { ...defaultLayout, ...(saved ?? {}) };
      setLayoutState(layoutRef.current);
      setLangs(ls ?? []);
      const all = (list ?? []).filter((n) => !n.isDir);
      setFiles(all);
      void syncWorkspaceIndex("scratch", all, Scratch.read);
      const first = all.find((f) => f.path === (last ?? "")) ?? [...all].sort((a, b) => b.modified - a.modified)[0];
      const targetPath = args?.path;
      if (targetPath && all.some((f) => f.path === targetPath)) void open(targetPath);
      else if (input.trim()) void create("text", input);
      else if (first) void open(first.path);
      else setLoaded(true);
    }, fail);
    return () => {
      void flush();
      void Scratch.stop();
    };
  }, []);
  useEffect(() => {
    const el = page.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setPageWidth(el.clientWidth));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  // 窗口开着时再次从搜索打开指定草稿。
  const firstScratchArgs = useRef(true);
  useEffect(() => {
    if (firstScratchArgs.current) {
      firstScratchArgs.current = false;
      return;
    }
    if (args?.path) {
      void open(args.path);
    }
  }, [args?.path, args?._ts]);
  // 另一个窗口里（或者这个页面自己）动了草稿：列表跟着变，正开着的这份改了名也接着编辑同一份。
  useEffect(
    () =>
      Scratch.onChange((c) => {
        const d = doc.current;
        if (c.op !== "write") {
          if (c.op === "delete" || c.op === "rename") {
            void removeWorkspaceDocs("scratch", [c.path]);
          }
          void Scratch.list().then((list) => {
            const all = (list ?? []).filter((n) => !n.isDir);
            setFiles(all);
            void syncWorkspaceIndex("scratch", all, Scratch.read);
          }, fail);
        }
        if (!d.path || c.path !== d.path) return;
        if (c.op === "rename" && c.to) {
          d.path = c.to;
          setPath(c.to);
          Scratch.setLast(c.to);
        } else if (c.op === "write" && !d.dirty) {
          const before = d.code;
          void Scratch.read(c.path).then((text) => {
            if (doc.current !== d || d.dirty || d.code !== before || text === before) return;
            d.code = text;
            setCode(text);
          }, () => undefined);
        }
      }),
    [],
  );

  const onChange = (value: string) => {
    doc.current.code = value;
    doc.current.dirty = true;
    setCode(value);
    clearTimeout(saveTimer.current);
    saveTimer.current = setTimeout(() => void flush(), 500);
  };
  useEffect(() => ctx.remember(code), [code]);
  useEffect(() => {
    const el = outBox.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [lines, exit]);

  const stop = () => void Scratch.stop();
  const run = (part?: string) => {
    if (!path) return false;
    if (lang === "html") {
      setPreview(part ?? doc.current.code);
      return true;
    }
    if (!info?.tool) {
      ctx.toast(info ? `这台电脑上没有找到运行 ${info.name} 的程序` : "这种文件不能运行", true);
      return true;
    }
    if (running) return true;
    void flush();
    setPreview("");
    setLines([]);
    setExit(null);
    setRunning(true);
    Scratch.run({ lang, code: part ?? doc.current.code, stdin: showStdin ? stdin : "", timeout: 0 }, (ev) => {
      if (ev.kind === "stdout" || ev.kind === "stderr") setLines((l) => [...l, { kind: ev.kind as "stdout" | "stderr", text: ev.text ?? "" }]);
      else if (ev.kind === "start") setLines((l) => [...l, { kind: "info", text: `▸ ${ev.text}\n` }]);
      else if (ev.kind === "exit") setExit(ev);
    })
      .catch((e: Error) => setLines((l) => [...l, { kind: "stderr", text: e.message + "\n" }]))
      .finally(() => setRunning(false));
    return true;
  };
  const format = () => {
    if (!path) return true;
    const d = doc.current;
    const before = d.code;
    void formatCode(lang, before).then((out) => {
      // 等格式化的这会儿又改了内容或换了文件，就不拿旧的结果盖上去。
      if (doc.current !== d || d.code !== before) return;
      if (out !== before) onChange(out);
      ctx.toast("已格式化");
    }, fail);
    return true;
  };

  /** 改名并接着编辑同一份：先把没存的写完，再改名。 */
  const moveTo = (d: Doc, name: string) =>
    enqueue(async () => {
      await writeNow(d);
      const p = await Scratch.rename(d.path, name);
      d.path = p;
      if (doc.current === d) {
        setPath(p);
        Scratch.setLast(p);
      }
      return p;
    });
  /** 换语言就是改这个文件的扩展名。新名字被占了就加个序号，不去碰已有的那份。 */
  const changeLang = (id: string) => {
    const target = langs.find((l) => l.id === id);
    const d = doc.current;
    if (!target || !d.path || id === lang) return;
    // 示例代码一个字没动过，换成新语言的示例；写过东西的保持原样。
    const fresh = templates[lang] !== undefined && d.code === templates[lang] ? templates[id] : undefined;
    if (fresh !== undefined) onChange(fresh);
    clearTimeout(saveTimer.current);
    void (async () => {
      const taken = new Set(((await Scratch.list()) ?? []).map((n) => n.name.toLowerCase()));
      const stem = stemOf(d.path);
      let name = stem + target.ext;
      for (let i = 2; taken.has(name.toLowerCase()); i++) name = `${stem.replace(/ \d+$/, "")} ${i}${target.ext}`;
      await moveTo(d, name);
      await refresh();
      view.current?.focus();
    })().catch(fail);
  };
  const startRename = (p: string) => {
    renamingRef.current = p;
    setRenaming(p);
  };
  const rename = (p: string, name: string) => {
    // 回车提交之后输入框被拿掉，还会再来一次失焦，只认第一次。
    if (renamingRef.current !== p) return;
    startRename("");
    if (!name.trim() || name.trim() === p) return;
    void (p === doc.current.path ? moveTo(doc.current, name.trim()) : enqueue(() => Scratch.rename(p, name.trim()))).then(refresh, fail);
  };
  const duplicate = async (p: string) => {
    try {
      await flush();
      const text = await Scratch.read(p);
      const ext = p.includes(".") ? p.slice(p.lastIndexOf(".")) : "";
      const np = await enqueue(() => Scratch.createFile(`${stemOf(p)} 副本${ext}`, text));
      await refresh();
      await open(np);
    } catch (e) {
      fail(e);
    }
  };
  const askDelete = (p: string) => {
    if (confirmDelete === p) return remove(p);
    setConfirmDelete(p);
    clearTimeout(confirmTimer.current);
    confirmTimer.current = setTimeout(() => setConfirmDelete(""), 2500);
  };
  const remove = (p: string) => {
    setConfirmDelete("");
    const d = doc.current;
    const current = p === d.path;
    const unsaved = d.dirty;
    const at = shown.findIndex((f) => f.path === p);
    const next = shown[at + 1] ?? shown[at - 1];
    if (current) {
      clearTimeout(saveTimer.current);
      d.dirty = false;
    }
    void enqueue(() => Scratch.delete(p)).then(async () => {
      if (current && doc.current === d) {
        if (next) await open(next.path);
        else show({ path: "", code: "", dirty: false });
      }
      await refresh();
    }, (e) => {
      if (current) d.dirty = unsaved;
      fail(e);
    });
  };

  // --- 侧栏 ---
  const match = compileFileSearch(query, false);
  const shown = useMemo(() => {
    const list = layout.sort === "name" ? (sortTreeNodes(files) as Node[]) : [...files].sort((a, b) => b.modified - a.modified);
    return match ? list.filter((f) => match.test(f.name)) : list;
  }, [files, layout.sort, query]);
  const sideOpen = !layout.sideHidden;
  const sideWidth = computePanelWidths({ containerWidth: pageWidth, sidebarOpen: sideOpen, outlineOpen: false, sidebarWidth: dragWidth ?? layout.sideWidth, outlineWidth: 0 }).sidebar;
  const limitSide = (raw: number) => clampDragWidth({ which: "sidebar", rawWidth: raw, containerWidth: pageWidth, otherWidth: 0, otherOpen: false });
  const drag = useRef<{ id: number; x: number; width: number; last: number } | null>(null);

  const step = (delta: number) => {
    const at = shown.findIndex((f) => f.path === path);
    const next = shown[clamp(at < 0 ? 0 : at + delta, 0, shown.length - 1)];
    if (next && next.path !== path) void open(next.path);
  };
  useEffect(() => {
    // 只滚列表自己：scrollIntoView 会连着整个窗口一起滚。
    const box = listBox.current;
    const row = box?.querySelector<HTMLElement>(".is-selected");
    if (!box || !row) return;
    const b = box.getBoundingClientRect();
    const r = row.getBoundingClientRect();
    if (r.top < b.top) box.scrollTop -= b.top - r.top + 5;
    else if (r.bottom > b.bottom) box.scrollTop += r.bottom - b.bottom + 5;
  }, [path, shown]);
  const onListKey = (e: KeyboardEvent) => {
    if (menuOpen() || (e.target as HTMLElement).tagName === "INPUT") return;
    const plain = !e.metaKey && !e.ctrlKey && !e.altKey;
    if (e.key === "ArrowDown" && plain) step(1);
    else if (e.key === "ArrowUp" && plain) step(-1);
    else if (e.key === "Enter" && plain) view.current?.focus();
    else if (e.key === "F2" && path) startRename(path);
    else if ((e.key === "Delete" || (mac && e.metaKey && e.key === "Backspace")) && path) askDelete(path);
    else if ((e.key === "ContextMenu" || (e.key === "F10" && e.shiftKey)) && path) {
      const r = listBox.current?.querySelector(".is-selected")?.getBoundingClientRect();
      if (r) openFileMenu({ x: r.left + 24, y: r.bottom }, path, true);
    } else return;
    e.preventDefault();
    e.stopPropagation();
  };

  // --- 右键菜单 ---
  const reveal = mac ? "在访达中显示" : "在文件夹中显示";
  const openFileMenu = (at: { x: number; y: number }, p: string, keyboard = false) => {
    const f = files.find((x) => x.path === p);
    if (!f) return;
    setMenuFor(p);
    // 正开着的这份可能还有没存的改动，先存再交给别的程序。
    const saved = (job: () => Promise<unknown>) => void flush().then(job).catch(fail);
    showMenu(
      at,
      [
        p !== path && { label: "打开", icon: <FileText size={14} />, onSelect: () => void open(p) },
        { label: "重命名", icon: <Pencil size={14} />, hint: "F2", onSelect: () => startRename(p) },
        { label: "创建副本", icon: <CopyPlus size={14} />, onSelect: () => void duplicate(p) },
        "-",
        { label: "复制代码", icon: <Copy size={14} />, onSelect: () => saved(async () => ctx.copy(await Scratch.read(p))) },
        { label: "复制文件名", icon: <FileText size={14} />, onSelect: () => void ctx.copy(f.name) },
        { label: "复制路径", icon: <Link size={14} />, onSelect: () => void Scratch.abs(p).then((x) => ctx.copy(x)).catch(fail) },
        "-",
        { label: "用默认应用打开", icon: <ExternalLink size={14} />, onSelect: () => saved(() => Scratch.open(p)) },
        { label: "选择其他应用打开…", icon: <AppWindow size={14} />, onSelect: () => saved(() => Scratch.openWith(p)) },
        { label: reveal, icon: <FolderOpen size={14} />, onSelect: () => void Scratch.reveal(p).catch(fail) },
        "-",
        { label: mac ? "移到废纸篓" : "移到回收站", icon: <Trash2 size={14} />, hint: mac ? "⌘⌫" : "Del", danger: true, confirm: "再点一次确认删除", onSelect: () => remove(p) },
      ],
      { keyboard, onClose: () => setMenuFor("") },
    );
  };
  const newEntries = (): MenuEntry[] => [
    { title: "新建草稿" },
    ...[...quick, "text"].map((id): MenuEntry => ({ label: nameOf(id), icon: <FilePlus2 size={14} />, onSelect: () => void create(id) })),
  ];
  const sideMenu = (e: MouseEvent) =>
    showMenuAt(e, [
      ...newEntries(),
      "-",
      { label: "按修改时间排序", checked: layout.sort === "modified", onSelect: () => setLayout({ sort: "modified" }) },
      { label: "按名称排序", checked: layout.sort === "name", onSelect: () => setLayout({ sort: "name" }) },
      "-",
      { label: "刷新", icon: <RefreshCw size={14} />, onSelect: () => void refresh() },
      { label: "打开草稿文件夹", icon: <FolderOpen size={14} />, onSelect: () => void Scratch.reveal().catch(fail) },
      layout.sideWidth !== DEFAULT_SIDEBAR_W && { label: "恢复默认宽度", icon: <RotateCcw size={14} />, onSelect: () => setLayout({ sideWidth: DEFAULT_SIDEBAR_W }) },
      { label: "收起文件栏", icon: <PanelLeftClose size={14} />, onSelect: () => setLayout({ sideHidden: true }) },
    ]);
  const editorMenu = (e: MouseEvent) => {
    const v = view.current;
    if (!v || (e.target as HTMLElement).closest(".cm-panels")) return;
    e.preventDefault();
    // 点在选区外面就把光标移过去，和系统菜单一样。
    const pos = v.posAtCoords({ x: e.clientX, y: e.clientY });
    const main = v.state.selection.main;
    if (pos !== null && (pos < main.from || pos > main.to)) v.dispatch({ selection: { anchor: pos } });
    v.focus();
    const sel = v.state.selection.main;
    const picked = v.state.sliceDoc(sel.from, sel.to);
    const line = v.state.doc.lineAt(sel.head);
    const put = (text: string, kind: string) => {
      v.dispatch(v.state.replaceSelection(text), { userEvent: kind, scrollIntoView: true });
      v.focus();
    };
    const act = (fn: (v: EditorView) => unknown) => () => {
      fn(v);
      v.focus();
    };
    showMenuAt(e, [
      { label: "剪切", icon: <Scissors size={14} />, hint: `${mod}X`, disabled: !picked, onSelect: () => void editorClipboard.write(picked).then(() => put("", "delete.cut"), fail) },
      { label: picked ? "复制" : "复制这一行", icon: <Copy size={14} />, hint: `${mod}C`, onSelect: () => void editorClipboard.write(picked || `${line.text}\n`).catch(fail) },
      { label: "粘贴", icon: <ClipboardPaste size={14} />, hint: `${mod}V`, onSelect: () => void editorClipboard.read().then((t) => t && put(t.replace(/\r\n?/g, "\n"), "input.paste"), fail) },
      { label: "全选", icon: <TextSelect size={14} />, hint: `${mod}A`, onSelect: act(selectAll) },
      "-",
      runnable && { label: lang === "html" ? "预览" : "运行", icon: <Play size={14} />, hint: `${mod}↩`, disabled: running, onSelect: () => void run() },
      !!picked.trim() && runnable && snippetLangs.has(lang) && { label: "只运行选中的代码", icon: <Play size={14} />, disabled: running, onSelect: () => void run(picked) },
      canFormat && { label: "格式化", icon: <Sparkles size={14} />, hint: mac ? "⇧⌥F" : "Shift+Alt+F", onSelect: () => void format() },
      { label: "注释 / 取消注释", icon: <MessageSquareCode size={14} />, hint: `${mod}/`, onSelect: act(toggleComment) },
      { label: "补全当前语句", icon: <CornerDownLeft size={14} />, hint: mac ? "⇧⌘↩" : "Ctrl+Shift+↩", onSelect: act((x) => completeStatement(x, lang)) },
      { label: "在上面插入一行", icon: <CornerLeftUp size={14} />, hint: mac ? "⌥⌘↩" : "Ctrl+Alt+↩", onSelect: act(newLineAbove) },
      "-",
      { label: "查找和替换", icon: <Search size={14} />, hint: `${mod}F`, onSelect: () => void openSearchPanel(v) },
      { label: "自动换行", checked: layout.wrap, onSelect: () => setLayout({ wrap: !layout.wrap }) },
    ]);
  };
  const outText = () => stripAnsi(lines.filter((l) => l.kind !== "info").map((l) => l.text).join(""));
  const clearOut = () => {
    setLines([]);
    setExit(null);
    setShowStdin(false);
  };
  const outMenu = (e: MouseEvent) => {
    const picked = String(window.getSelection() ?? "");
    showMenuAt(e, [
      !!picked && { label: "复制选中的文字", icon: <Copy size={14} />, hint: `${mod}C`, onSelect: () => void ctx.copy(picked) },
      { label: "复制全部输出", icon: <Copy size={14} />, disabled: lines.length === 0, onSelect: () => void ctx.copy(outText()) },
      "-",
      running ? { label: "停止", icon: <Square size={14} />, onSelect: stop } : { label: "重新运行", icon: <Play size={14} />, hint: `${mod}↩`, disabled: !runnable, onSelect: () => void run() },
      { label: "标准输入", checked: showStdin, onSelect: () => setShowStdin(!showStdin) },
      "-",
      { label: "恢复默认高度", icon: <RotateCcw size={14} />, disabled: layout.split === defaultLayout.split, onSelect: () => setLayout({ split: defaultLayout.split }) },
      { label: "清空输出", icon: <Eraser size={14} />, disabled: running, onSelect: clearOut },
    ]);
  };
  const statusMenu = (e: MouseEvent) =>
    showMenuAt(e, [
      { label: "复制路径", icon: <Link size={14} />, onSelect: () => void Scratch.abs(path).then((x) => ctx.copy(x)).catch(fail) },
      { label: reveal, icon: <FolderOpen size={14} />, onSelect: () => void Scratch.reveal(path).catch(fail) },
    ]);

  const canFormat = canFormatLocally(lang) || !!info?.formatter;
  const runnable = lang === "html" || !!info?.tool;
  const quick = ["python", "javascript", "go", "shell", "sql", "json"].filter((id) => langs.some((l) => l.id === id));
  const hasOut = !!preview || lines.length > 0 || !!exit || running || showStdin;
  const openSide = !sideOpen && (
    <Btn small ghost icon title="展开文件栏" onClick={() => setLayout({ sideHidden: false })}>
      <PanelLeftOpen size={15} />
    </Btn>
  );

  return (
    <div
      class={`fx-page fx-scratch${dragWidth !== null ? " is-resizing" : ""}`}
      ref={page}
      onContextMenu={(e) => {
        // 输入框里留着系统菜单（粘贴、拼写），其他地方不弹 WebView 自带的那个。
        if (!(e.target as HTMLElement).closest("input, textarea")) e.preventDefault();
      }}
    >
      <aside class={`fx-out fx-side fx-scratch-side${sideOpen ? "" : " is-collapsed"}`} style={{ width: `${sideWidth}px` }} inert={!sideOpen}>
        <div class="fx-side-head fx-scratch-side-head">
          <Btn small ghost icon title="收起文件栏" onClick={() => setLayout({ sideHidden: true })}>
            <PanelLeftClose size={15} />
          </Btn>
          <span class="fx-spacer" />
          <Btn small ghost icon title="打开草稿所在的文件夹" onClick={() => void Scratch.reveal().catch(fail)}>
            <FolderOpen size={13} />
          </Btn>
          <span class="fx-scratch-add" onContextMenu={(e) => showMenuAt(e, newEntries())}>
            <Btn small ghost icon title="新建草稿（和当前同一种语言；点右键选别的语言）" onClick={() => void create(path ? lang : "python")}>
              <Plus size={14} />
            </Btn>
          </span>
        </div>
        <label class="fx-scratch-search">
          <Search size={12} />
          <input
            value={query}
            placeholder="搜索草稿"
            spellcheck={false}
            onInput={(e) => setQuery((e.target as HTMLInputElement).value)}
            onKeyDown={(e) => {
              if (e.key === "Escape" && query) {
                e.preventDefault();
                e.stopPropagation();
                setQuery("");
              } else if (e.key === "Enter" && !e.isComposing && shown[0]) void open(shown[0].path);
              else if (e.key === "ArrowDown") {
                e.preventDefault();
                listBox.current?.focus();
              }
            }}
          />
          {query && (
            <button type="button" class="fx-side-del" title="清除" onClick={() => setQuery("")}>
              <X size={12} />
            </button>
          )}
        </label>
        <div class="fx-side-list" ref={listBox} tabIndex={0} onKeyDown={onListKey} onContextMenu={sideMenu}>
          {shown.map((f) => (
            <div
              key={f.path}
              class={`fx-side-item${f.path === path ? " is-selected" : ""}${f.path === menuFor ? " is-menu" : ""}`}
              onClick={() => f.path !== path && void open(f.path)}
              onDblClick={() => startRename(f.path)}
              onContextMenu={(e) => {
                if (renaming === f.path) return e.stopPropagation();
                e.preventDefault();
                e.stopPropagation();
                openFileMenu({ x: e.clientX, y: e.clientY }, f.path);
              }}
            >
              {renaming === f.path ? (
                <input
                  class="fx-side-rename"
                  defaultValue={f.name}
                  ref={(el) => {
                    if (!el || el === document.activeElement) return;
                    el.focus();
                    el.setSelectionRange(0, stemOf(f.name).length);
                  }}
                  spellcheck={false}
                  onClick={(e) => e.stopPropagation()}
                  onDblClick={(e) => e.stopPropagation()}
                  onBlur={(e) => rename(f.path, (e.target as HTMLInputElement).value)}
                  onKeyDown={(e) => {
                    e.stopPropagation();
                    if (e.isComposing || (e.key !== "Enter" && e.key !== "Escape")) return;
                    e.preventDefault();
                    if (e.key === "Enter") rename(f.path, (e.target as HTMLInputElement).value);
                    else startRename("");
                    listBox.current?.focus();
                  }}
                />
              ) : (
                <>
                  <span class="fx-side-name" title={`${f.name}\n双击或按 F2 改名`}>{f.name}</span>
                  {confirmDelete === f.path ? (
                    <Btn small danger onClick={() => remove(f.path)}>删除</Btn>
                  ) : (
                    <button type="button" class="fx-side-del" title={mac ? "删除（移到废纸篓）" : "删除（移到回收站）"} onClick={(e) => { e.stopPropagation(); askDelete(f.path); }}>
                      <Trash2 size={12} />
                    </button>
                  )}
                </>
              )}
            </div>
          ))}
          {shown.length === 0 && <div class="fx-side-empty">{query ? "没有找到" : "还没有草稿"}</div>}
        </div>
      </aside>
      <div
        class={`fx-scratch-resizer${sideOpen ? "" : " is-collapsed"}`}
        role="separator"
        aria-orientation="vertical"
        aria-label="文件栏宽度"
        title="拖动调整宽度，双击复位"
        onPointerDown={(e) => {
          if (e.button !== 0) return;
          e.preventDefault();
          drag.current = { id: e.pointerId, x: e.clientX, width: sideWidth, last: sideWidth };
          e.currentTarget.setPointerCapture(e.pointerId);
          setDragWidth(sideWidth);
        }}
        onPointerMove={(e) => {
          const d = drag.current;
          if (!d || d.id !== e.pointerId) return;
          d.last = limitSide(d.width + e.clientX - d.x);
          setDragWidth(d.last);
        }}
        onLostPointerCapture={() => {
          const d = drag.current;
          drag.current = null;
          setDragWidth(null);
          if (d && d.last !== d.width) setLayout({ sideWidth: d.last });
        }}
        onDblClick={() => setLayout({ sideWidth: DEFAULT_SIDEBAR_W })}
      />

      {!path ? (
        <div class="fx-scratch-main">
          {openSide && <div class="fx-toolbar">{openSide}</div>}
          <div class="fx-out fx-grow-1 fx-scratch-empty" onContextMenu={(e) => showMenuAt(e, newEntries())}>
            {loaded && (
              <Empty title="写点什么" desc="选一种语言开始。草稿会一直留着，下次打开还在。">
                <div class="fx-scratch-quick">
                  {quick.map((id) => (
                    <Btn key={id} small onClick={() => void create(id)}>
                      {nameOf(id)}
                    </Btn>
                  ))}
                  <LangPicker value="text" list={picker} onChange={(id) => void create(id)} />
                </div>
              </Empty>
            )}
          </div>
        </div>
      ) : (
        <div class="fx-scratch-main">
          <div class="fx-toolbar">
            {openSide}
            <LangPicker value={lang} list={picker} onChange={changeLang} note={(id) => (id === "html" ? "可预览" : langs.find((l) => l.id === id)?.tool ? "可运行" : "")} />
            {running ? (
              <Btn small danger onClick={stop}>
                <Square size={12} /> 停止
              </Btn>
            ) : (
              <Btn small primary disabled={!runnable} title={runnable ? `${mod}回车` : info?.tool === "" && info ? `这台电脑上没有装运行 ${info.name} 的程序` : "这种文件不能运行"} onClick={() => void run()}>
                <Play size={12} /> {lang === "html" ? "预览" : "运行"}
              </Btn>
            )}
            <Btn small disabled={!canFormat} title={canFormat ? "格式化（Shift+Alt+F）" : "这种语言需要先装对应的格式化工具"} onClick={format}>
              <Sparkles size={13} /> 格式化
            </Btn>
            <span class="fx-spacer" />
            {info?.tool && <span class="fx-meta" title="用这个程序运行">{info.tool}</span>}
            <Btn small ghost icon title={`注释 / 取消注释（${mod}/）`} onClick={() => { if (view.current) { toggleComment(view.current); view.current.focus(); } }}>
              <MessageSquareCode size={14} />
            </Btn>
            <Btn small ghost icon title={`查找和替换（${mod}F）`} onClick={() => view.current && openSearchPanel(view.current)}>
              <Search size={14} />
            </Btn>
            <Btn small ghost icon title="自动换行" on={layout.wrap} onClick={() => setLayout({ wrap: !layout.wrap })}>
              <WrapText size={14} />
            </Btn>
            <Btn small ghost icon title="复制全部代码" onClick={() => void ctx.copy(code)}>
              <Copy size={14} />
            </Btn>
          </div>
          <div class="fx-scratch-split">
            <div class="fx-out fx-scratch-editor" style={hasOut ? { flexGrow: layout.split } : undefined} onContextMenu={editorMenu}>
              <CodeEditor
                key={docId}
                value={code}
                lang={lang}
                wrap={layout.wrap}
                tabSize={["python", "java", "c", "cpp", "rust", "kotlin", "swift", "php"].includes(lang) ? 4 : 2}
                onChange={onChange}
                onReady={(v) => (view.current = v)}
                onCursor={setCursor}
                keys={[
                  // IDEA 的两个换行键。macOS 上 IDEA 用的是 ⌘，Ctrl 的写法也认。
                  ...["Ctrl-Shift-Enter", "Mod-Shift-Enter"].map((key) => ({ key, run: () => !!view.current && completeStatement(view.current, lang) })),
                  ...["Ctrl-Alt-Enter", "Mod-Alt-Enter"].map((key) => ({ key, run: () => !!view.current && newLineAbove(view.current) })),
                  { key: "Mod-Enter", run: () => run() },
                  { key: "Shift-Alt-f", run: format },
                ]}
                autoFocus={!menuOpen() && document.activeElement !== listBox.current}
              />
            </div>
            {hasOut && <Splitter label="编辑区和输出区的高度" orientation="horizontal" ratio={layout.split} resize={(split) => setLayout({ split })} reset={() => setLayout({ split: defaultLayout.split })} />}
            {preview ? (
              <div class="fx-out fx-scratch-out" style={{ flexGrow: 1 - layout.split }}>
                <div class="fx-out-title">
                  预览
                  <span class="fx-spacer" />
                  <Btn small ghost onClick={() => setPreview("")}>关闭</Btn>
                </div>
                {/* 不给脚本权限以外的任何权限：草稿里的页面碰不到应用自己的接口 */}
                <iframe class="fx-scratch-frame" sandbox="allow-scripts" srcdoc={preview} title="预览" />
              </div>
            ) : (
              hasOut && (
                <div class="fx-out fx-scratch-out" style={{ flexGrow: 1 - layout.split }}>
                  <div class="fx-out-title" onContextMenu={outMenu}>
                    输出
                    {running && <span class="ui-spinner" />}
                    {exit && (
                      <span class={`fx-scratch-exit${exit.code === 0 && !exit.stopped ? "" : " is-bad"}`}>
                        {exit.note || (exit.code === 0 ? "运行完成" : `退出码 ${exit.code}`)} · {exit.millis && exit.millis >= 1000 ? `${(exit.millis / 1000).toFixed(2)} 秒` : `${exit.millis ?? 0} 毫秒`}
                      </span>
                    )}
                    <span class="fx-spacer" />
                    <Btn small ghost on={showStdin} title="运行时从标准输入读到的内容" onClick={() => setShowStdin(!showStdin)}>输入</Btn>
                    <Btn small ghost icon title="复制输出" disabled={lines.length === 0} onClick={() => void ctx.copy(outText())}>
                      <Copy size={13} />
                    </Btn>
                    <Btn small ghost onClick={clearOut}>清空</Btn>
                  </div>
                  {showStdin && <textarea class="ui-area fx-scratch-stdin" placeholder="程序从标准输入读到的内容（input()、read、Scanner…）" value={stdin} spellcheck={false} onInput={(e) => setStdin((e.target as HTMLTextAreaElement).value)} />}
                  <pre class="fx-scratch-log" ref={outBox} onContextMenu={outMenu}>
                    {rendered.map((l, i) => (
                      <span key={i} class={`is-${l.kind}${l.cls ? ` ${l.cls}` : ""}`} style={l.color ? { color: l.color } : undefined}>{l.text}</span>
                    ))}
                    {!running && !exit && lines.length === 0 && <span class="is-info">点“运行”或按 {mod}回车</span>}
                  </pre>
                </div>
              )
            )}
          </div>
          <div class="fx-meta fx-scratch-status" onContextMenu={statusMenu}>
            <span>{path}</span>
            <span class="fx-spacer" />
            <span>
              第 {cursor.line} 行，第 {cursor.col} 列{cursor.selected ? `（选中 ${cursor.selected}）` : ""} · {code.split("\n").length} 行 · {Array.from(code).length} 字符 · 自动保存
            </span>
          </div>
        </div>
      )}
    </div>
  );
}
