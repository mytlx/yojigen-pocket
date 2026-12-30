import { useCallback, useEffect, useRef, useState } from "preact/hooks";
import {
  AppWindow, ClipboardPaste, Copy, CopyPlus, ExternalLink, Files, Filter, FileSearch, Fingerprint, FolderOpen, FolderPlus, FolderSearch, FolderX, Image, Info, ListRestart,
  PanelRight, Plus, Scissors, ScanText, Search, Settings2, Shield, ShieldAlert, TextSelect, Trash2, X,
} from "lucide-preact";
import { Finder, Settings, type FileHit, type FinderInfo } from "../mygo";
import { HelpTip } from "../shared/helptip";
import { Icon } from "../shared/icons";
import { FilePreview } from "../shared/filepreview";
import { menuOpen, showMenu, showMenuAt, type MenuEntry } from "../shared/menu";
import { Btn, Empty, keepVisible, useDebounced } from "./ui";
import type { FeatureProps } from "./types";

type Sort = "relevance" | "name" | "modified" | "size";
const sorts: { value: Sort; label: string }[] = [
  { value: "relevance", label: "默认顺序" },
  { value: "modified", label: "最近修改" },
  { value: "name", label: "名称" },
  { value: "size", label: "大小" },
];
const engineNames: Record<string, string> = { everything: "Everything", spotlight: "聚焦", index: "内置索引" };

const KIND_KEY = "pocket.find.kind";
const EXCLUDE_KEY = "pocket.find.excludeDirs";
const EXCLUDE_PRESETS = ["node_modules", ".git", "dist", "build", ".cache"];
const stored = (key: string) => {
  try {
    return localStorage.getItem(key) ?? "";
  } catch {
    return "";
  }
};
const store = (key: string, value: string) => {
  try {
    if (value) localStorage.setItem(key, value);
    else localStorage.removeItem(key);
  } catch {
    /* 存不了就只在这次生效 */
  }
};
const parseStringList = (raw?: string): string[] => {
  if (!raw) return [];
  try {
    const arr = JSON.parse(raw);
    return Array.isArray(arr) ? arr.filter((x): x is string => typeof x === "string" && x.trim() !== "") : [];
  } catch {
    return [];
  }
};
const mergeUnique = (prev: string[], added: string[]): string[] => {
  const out = [...prev];
  for (const item of added) {
    const clean = item.trim();
    if (!clean) continue;
    if (!out.some((x) => x.toLowerCase() === clean.toLowerCase())) out.push(clean);
  }
  return out;
};
const baseName = (p: string) => p.replace(/[\\/]+$/, "").split(/[\\/]/).pop() || p;

/** 列表里第一个完整露出来的行：Alt+数字按“现在看得见的第几个”算，滚到下面也一样好用。 */
function firstVisible(box: HTMLElement | null): number {
  if (!box) return 0;
  const top = box.getBoundingClientRect().top;
  const rows = box.querySelectorAll(".fx-find-row");
  for (let i = 0; i < rows.length; i++) if (rows[i]!.getBoundingClientRect().top >= top - 3) return i;
  return 0;
}

/** 高级搜索：左边按类型筛选，中间是文件，右边是预览和属性。 */
export function FindTool({ input, args, ctx }: FeatureProps) {
  const [query, setQuery] = useState(input);
  const [kind, setKind] = useState(() => args.kind || stored(KIND_KEY) || "all");
  const [defaultKind, setDefaultKind] = useState(() => stored(KIND_KEY) || "all");
  // 指定只搜索的文件夹（支持多选）与排除不搜索的文件夹（自动记住，下次打开仍生效）。
  const [includeDirs, setIncludeDirs] = useState<string[]>(() => {
    const fromArgs = parseStringList(args.dirs);
    if (fromArgs.length) return fromArgs;
    return args.dir ? [args.dir] : [];
  });
  const [excludeDirs, setExcludeDirs] = useState<string[]>(() => {
    const fromArgs = parseStringList(args.excludeDirs);
    if (fromArgs.length) return fromArgs;
    return parseStringList(stored(EXCLUDE_KEY));
  });
  const [info, setInfo] = useState<FinderInfo | null>(null);
  const [scope, setScope] = useState("home");
  const [sort, setSort] = useState<Sort>("relevance");
  // “给完全磁盘访问权限才能搜全”的提示：不想给的人点一次“不再提示”就不再出现。
  const [hideDiskHint, setHideDiskHint] = useState(() => stored("pocket.find.noDiskHint") === "1");
  const dismissDiskHint = () => {
    setHideDiskHint(true);
    store("pocket.find.noDiskHint", "1");
  };
  const [hits, setHits] = useState<FileHit[]>([]);
  const [state, setState] = useState<{ busy: boolean; engine: string; note: string; truncated: boolean; searched: boolean; hint?: string }>({ busy: false, engine: "", note: "", truncated: false, searched: false });
  const [selected, setSelected] = useState(0);
  const [panes, setPanes] = useState({ preview: true, meta: true });
  // 按住 Alt 时在行尾标出 1–9；值是标着 1 的那一行，-1 是没按住。
  const [numbered, setNumbered] = useState(-1);
  const [reload, setReload] = useState(0);
  const field = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const seq = useRef(0);
  const debounced = useDebounced(query, 220);

  useEffect(() => {
    field.current?.focus();
    void Finder.info().then((i) => {
      setInfo(i);
      setScope(i.scope || "home");
      setPanes({ preview: i.preview, meta: i.meta });
      setState((s) => ({ ...s, engine: i.engine, note: i.note }));
    });
  }, []);
  useEffect(() => {
    if (input && input !== query) setQuery(input);
  }, [input]);
  useEffect(() => {
    store(EXCLUDE_KEY, excludeDirs.length ? JSON.stringify(excludeDirs) : "");
  }, [excludeDirs]);
  useEffect(
    () =>
      ctx.remember(query, () => ({
        kind,
        dir: includeDirs[0] ?? "",
        dirs: includeDirs.length ? JSON.stringify(includeDirs) : "",
        excludeDirs: excludeDirs.length ? JSON.stringify(excludeDirs) : "",
      })),
    [query, kind, includeDirs, excludeDirs],
  );

  useEffect(() => {
    const my = ++seq.current;
    const q = debounced.trim();
    if (!q && kind === "all" && includeDirs.length === 0) {
      setHits([]);
      setState((s) => ({ ...s, busy: false, truncated: false, searched: false }));
      return;
    }
    setState((s) => ({ ...s, busy: true }));
    void Finder.search({ query: q, kind, scope, dirs: includeDirs, excludeDirs, limit: 300 }).then(
      (r) => {
        if (my !== seq.current) return;
        setHits(r.items ?? []);
        setSelected(0);
        setState({ busy: false, engine: r.engine, note: r.note ?? "", truncated: r.truncated, searched: true, hint: r.hint });
      },
      (err: Error) => {
        if (my !== seq.current) return;
        const msg = err?.message || "文件搜索失败";
        setState((s) => ({ ...s, busy: false, note: msg }));
        ctx.toast(msg, true);
      },
    );
  }, [debounced, kind, scope, includeDirs, excludeDirs, reload]);

  const sorted = (() => {
    if (sort === "relevance") return hits;
    const copy = [...hits];
    if (sort === "name") copy.sort((a, b) => a.name.localeCompare(b.name, "zh"));
    if (sort === "modified") copy.sort((a, b) => b.modified - a.modified);
    if (sort === "size") copy.sort((a, b) => b.size - a.size);
    return copy;
  })();
  const current = sorted[Math.min(selected, sorted.length - 1)];
  useEffect(() => keepVisible(list.current), [selected, sorted]);

  const togglePane = useCallback((which: "preview" | "meta") => {
    setPanes((p) => {
      const next = { ...p, [which]: !p[which] };
      void Finder.setPanes("find", next.preview, next.meta);
      return next;
    });
  }, []);
  const open = (h?: FileHit) => h && void Finder.open(h.path).catch((e: Error) => ctx.toast(e.message, true));
  const reveal = (h?: FileHit) => h && void Finder.reveal(h.path);
  const copyPath = (h?: FileHit) => h && void Finder.copyPath(h.path).then(() => ctx.toast("已复制路径"));
  const copyFile = (h?: FileHit) => h && void Finder.copyFile(h.path).then(() => ctx.toast("已复制文件"), (e: Error) => ctx.toast(e.message, true));

  const copyName = (h: FileHit) => void ctx.copy(h.name, "已复制文件名");
  const runAsAdmin = (h?: FileHit) => h?.admin && void Finder.runAsAdmin(h.path).catch((e: Error) => ctx.toast(e.message, true));
  const properties = (h: FileHit) => void Finder.properties(h.path).catch((e: Error) => ctx.toast(e.message, true));
  const openWith = (h: FileHit) => void Finder.openWith(h.path).catch((e: Error) => ctx.toast(e.message, true));
  const trash = (h: FileHit) =>
    void Finder.trash(h.path).then(
      () => {
        setHits((list) => list.filter((x) => x.path !== h.path));
        ctx.toast(mac ? "已移到废纸篓" : "已移到回收站");
      },
      (e: Error) => ctx.toast(e.message, true),
    );

  const mac = ctx.platform === "darwin";
  const win = ctx.platform === "windows";
  const key = { mod: mac ? "⌘" : "Ctrl+", shift: mac ? "⇧" : "Shift+", alt: mac ? "⌥" : "Alt+" };
  const isImage = (h: FileHit) => (info?.kinds.find((k) => k.id === "image")?.exts ?? []).includes(h.ext.slice(1));

  const focusField = (selectAll = false) => {
    field.current?.focus({ preventScroll: true });
    if (selectAll) field.current?.select();
  };
  const changeSort = (next: Sort) => {
    setSort(next);
    setSelected(0);
  };
  const addIncludeDirs = (dirs: string[]) => {
    if (!dirs.length) return;
    setIncludeDirs((prev) => mergeUnique(prev, dirs));
    setExcludeDirs((prev) => prev.filter((x) => !dirs.some((d) => d.toLowerCase() === x.toLowerCase())));
    focusField();
  };
  const setOnlyIncludeDir = (d: string) => {
    setIncludeDirs([d]);
    setExcludeDirs((prev) => prev.filter((x) => x.toLowerCase() !== d.toLowerCase()));
    focusField(true);
  };
  const addExcludeDirs = (dirs: string[]) => {
    if (!dirs.length) return;
    setExcludeDirs((prev) => mergeUnique(prev, dirs));
    setIncludeDirs((prev) => prev.filter((x) => !dirs.some((d) => d.toLowerCase() === x.toLowerCase())));
    focusField();
  };
  const pickIncludeFolders = () =>
    void Finder.pickFolders("选择要搜索的文件夹（可多选）").then(
      (dirs) => dirs?.length && addIncludeDirs(dirs),
      (e: Error) => ctx.toast(e.message, true),
    );
  const pickExcludeFolders = () =>
    void Finder.pickFolders("选择要排除的文件夹（可多选）").then(
      (dirs) => dirs?.length && addExcludeDirs(dirs),
      (e: Error) => ctx.toast(e.message, true),
    );
  const openExcludeMenu = (e: MouseEvent) => {
    const rect = (e.currentTarget as HTMLElement).getBoundingClientRect();
    const entries: (MenuEntry | false)[] = [
      { label: "选择要排除的文件夹…", icon: <FolderX size={14} />, onSelect: pickExcludeFolders },
      "-",
      { title: "常用排除目录" },
      ...EXCLUDE_PRESETS.map((name) => {
        const active = excludeDirs.some((x) => x.toLowerCase() === name.toLowerCase());
        return {
          label: name,
          checked: active,
          onSelect: () => {
            if (active) setExcludeDirs((prev) => prev.filter((x) => x.toLowerCase() !== name.toLowerCase()));
            else addExcludeDirs([name]);
          },
        };
      }),
      excludeDirs.length > 0 && "-",
      excludeDirs.length > 0 && { label: "清空全部排除目录", icon: <X size={14} />, danger: true, onSelect: () => setExcludeDirs([]) },
    ];
    showMenu({ x: rect.left, y: rect.bottom + 4 }, entries);
  };

  // --- 右键菜单：点在哪里，给哪里用得上的 ---
  const fileMenu = (h: FileHit): (MenuEntry | false)[] => {
    const targetDir = h.isDir ? h.path : h.dir;
    const targetName = baseName(targetDir);
    return [
      { title: h.name },
      { label: "打开", hint: "回车", icon: <ExternalLink size={14} />, onSelect: () => open(h) },
      !h.isDir && { label: "用其他应用打开…", icon: <AppWindow size={14} />, onSelect: () => openWith(h) },
      !!h.admin && { label: "以管理员身份运行", hint: `${key.mod}${key.shift}回车`, icon: <Shield size={14} />, onSelect: () => runAsAdmin(h) },
      { label: mac ? "在访达中显示" : "在文件夹中显示", hint: `${key.mod}回车`, icon: <FolderOpen size={14} />, onSelect: () => reveal(h) },
      "-",
      { label: "复制路径", hint: `${key.mod}${key.shift}C`, icon: <Copy size={14} />, onSelect: () => copyPath(h) },
      { label: h.isDir ? "复制文件夹" : "复制文件", hint: `${key.mod}C`, icon: <Files size={14} />, onSelect: () => copyFile(h) },
      { label: "复制文件名", icon: <TextSelect size={14} />, onSelect: () => copyName(h) },
      { label: "复制所在文件夹的路径", icon: <CopyPlus size={14} />, onSelect: () => void ctx.copy(h.dir, "已复制文件夹路径") },
      "-",
      { label: h.isDir ? "只在这个文件夹里搜" : `只在「${targetName}」里搜`, icon: <FolderSearch size={14} />, onSelect: () => setOnlyIncludeDir(targetDir) },
      includeDirs.length > 0 && !includeDirs.some((d) => d.toLowerCase() === targetDir.toLowerCase()) && {
        label: `加入指定搜索目录（${targetName}）`,
        icon: <FolderPlus size={14} />,
        onSelect: () => addIncludeDirs([targetDir]),
      },
      {
        label: h.isDir ? "不搜索这个文件夹" : `排除「${targetName}」文件夹`,
        icon: <FolderX size={14} />,
        onSelect: () => {
          addExcludeDirs([targetDir]);
          ctx.toast(`已排除「${targetName}」`);
        },
      },
      isImage(h) && { label: "识别图中的文字", icon: <ScanText size={14} />, onSelect: () => ctx.open("ocr", "", { image: h.path }) },
      !h.isDir && { label: "计算哈希", icon: <Fingerprint size={14} />, onSelect: () => ctx.open("hash", "", { file: h.path }) },
      { label: h.isDir ? "分析里面文件的格式" : "分析文件格式", icon: <FileSearch size={14} />, onSelect: () => ctx.open("filetype", "", { files: h.path }) },
      win && "-",
      win && { label: "属性", icon: <Info size={14} />, onSelect: () => properties(h) },
      "-",
      { label: mac ? "移到废纸篓" : "移到回收站", icon: <Trash2 size={14} />, danger: true, confirm: "再点一次，移走这个文件", onSelect: () => trash(h) },
    ];
  };
  const paneEntries = (): MenuEntry[] => [
    { label: "显示预览区", checked: panes.preview, onSelect: () => togglePane("preview") },
    { label: "显示属性区", checked: panes.meta, onSelect: () => togglePane("meta") },
  ];
  const listMenu = (): (MenuEntry | false)[] => [
    { label: "重新搜索", icon: <ListRestart size={14} />, disabled: !state.searched, onSelect: () => setReload((n) => n + 1) },
    { label: `复制全部 ${sorted.length} 个路径`, icon: <Copy size={14} />, disabled: sorted.length === 0, onSelect: () => void ctx.copy(sorted.map((h) => h.path).join("\n"), `已复制 ${sorted.length} 个路径`) },
    "-",
    { title: "排序" },
    ...sorts.map((x) => ({ label: x.label, checked: x.value === sort, onSelect: () => changeSort(x.value) })),
    "-",
    ...paneEntries(),
    "-",
    { label: "文件搜索设置", icon: <Settings2 size={14} />, onSelect: () => ctx.openSettings("sources:files") },
  ];
  const fieldMenu = (): (MenuEntry | false)[] => {
    const el = field.current!;
    const from = el.selectionStart ?? 0;
    const to = el.selectionEnd ?? 0;
    const picked = el.value.slice(from, to);
    const replace = (text: string) => {
      el.focus();
      el.setSelectionRange(from, to);
      // insertText 能撤销；少数情况下不生效，就直接改值。
      if (!document.execCommand(text ? "insertText" : "delete", false, text)) setQuery(el.value.slice(0, from) + text + el.value.slice(to));
    };
    return [
      { label: "剪切", hint: `${key.mod}X`, icon: <Scissors size={14} />, disabled: !picked, onSelect: () => void ctx.copy(picked, "已剪切").then(() => replace("")) },
      { label: "复制", hint: `${key.mod}C`, icon: <Copy size={14} />, disabled: !picked, onSelect: () => void ctx.copy(picked) },
      { label: "粘贴", hint: `${key.mod}V`, icon: <ClipboardPaste size={14} />, onSelect: () => void Finder.clipboardText().then((t) => t && replace(t.replace(/\s*\n\s*/g, " ").trim())) },
      { label: "全选", hint: `${key.mod}L`, icon: <TextSelect size={14} />, disabled: !query, onSelect: () => focusField(true) },
      "-",
      { label: "清空", icon: <X size={14} />, disabled: !query && includeDirs.length === 0, onSelect: () => { setQuery(""); setIncludeDirs([]); focusField(); } },
    ];
  };
  const kindMenu = (k: FinderInfo["kinds"][number]): (MenuEntry | false)[] => [
    { label: k.id === "all" ? "显示所有类型" : `只看${k.title}`, icon: <Filter size={14} />, disabled: k.id === kind, onSelect: () => pickKind(k.id) },
    { label: "打开时默认选这一类", checked: k.id === defaultKind, onSelect: () => { setDefaultKind(k.id); store(KIND_KEY, k.id === "all" ? "" : k.id); } },
    !!k.exts?.length && "-",
    !!k.exts?.length && { label: "复制包含的扩展名", icon: <Copy size={14} />, onSelect: () => void ctx.copy(k.exts!.join(";"), `已复制 ${k.exts!.length} 个扩展名`) },
  ];
  const previewMenu = (h: FileHit, target: HTMLElement): (MenuEntry | false)[] => {
    const picked = String(window.getSelection() ?? "");
    const attr = target.closest(".fp-attrs > div");
    const text = target.closest(".fp")?.querySelector<HTMLElement>(".fp-text, .fp-doc, .fp-entries")?.innerText ?? "";
    const value = attr?.querySelector("dd")?.textContent ?? "";
    const all = [...(target.closest(".fp-attrs")?.children ?? [])].map((row) => `${row.querySelector("dt")?.textContent}：${row.querySelector("dd")?.textContent}`);
    return [
      !!picked.trim() && { label: "复制选中的文字", hint: `${key.mod}C`, icon: <Copy size={14} />, onSelect: () => void ctx.copy(picked) },
      !!attr && { label: `复制${attr.querySelector("dt")?.textContent ?? ""}`, icon: <Copy size={14} />, onSelect: () => void ctx.copy(value) },
      all.length > 0 && { label: "复制全部属性", icon: <CopyPlus size={14} />, onSelect: () => void ctx.copy(all.join("\n"), "已复制全部属性") },
      !attr && !!text && { label: "复制预览里的文字", icon: <TextSelect size={14} />, onSelect: () => void ctx.copy(text) },
      !attr && isImage(h) && { label: "复制图片", icon: <Image size={14} />, onSelect: () => void Finder.copyImage(h.path).then(() => ctx.toast("已复制图片"), (e: Error) => ctx.toast(e.message, true)) },
      !attr && isImage(h) && { label: "识别图中的文字", icon: <ScanText size={14} />, onSelect: () => ctx.open("ocr", "", { image: h.path }) },
      "-",
      { label: "打开", icon: <ExternalLink size={14} />, onSelect: () => open(h) },
      { label: "复制路径", hint: `${key.mod}${key.shift}C`, icon: <Copy size={14} />, onSelect: () => copyPath(h) },
      "-",
      ...paneEntries(),
    ];
  };
  const pickKind = (id: string) => {
    setKind(id);
    focusField();
  };
  /** 键盘打开的菜单：贴着选中的那一行弹出，第一项已经选好。 */
  const menuForCurrent = () => {
    const row = list.current?.querySelector(".fx-find-row.is-selected")?.getBoundingClientRect();
    if (!current || !row) return;
    showMenu({ x: row.left + 44, y: row.bottom - 6 }, fileMenu(current), { keyboard: true });
  };

  // --- 键盘：挂在整个窗口上，焦点在哪都管用 ---
  // 以前只有搜索框听方向键：点过列表、滚动条或预览之后焦点离开了搜索框，方向键就只剩浏览器默认的滚动。
  const pane = useRef<HTMLDivElement>(null);
  const keyMenu = useRef(false);
  const onKey = useRef<(e: KeyboardEvent) => void>(() => {});
  onKey.current = (e) => {
    keyMenu.current = false;
    if (e.defaultPrevented || e.isComposing || e.keyCode === 229 || menuOpen()) return;
    const mod = mac ? e.metaKey : e.ctrlKey;
    const target = e.target as HTMLElement;
    const inField = target === field.current;
    const done = (fn: () => void) => {
      e.preventDefault();
      e.stopPropagation();
      fn();
    };
    if (e.key === "Alt") setNumbered(firstVisible(list.current));

    if ((mod && !e.shiftKey && !e.altKey && e.code === "KeyL") || (!mac && e.altKey && !e.ctrlKey && !e.shiftKey && e.code === "KeyD")) return done(() => focusField(true));
    if ((mod && !e.shiftKey && !e.altKey && e.code === "KeyK") || e.key === "ContextMenu" || (e.shiftKey && e.key === "F10")) {
      keyMenu.current = e.key === "ContextMenu" || e.key === "F10"; // Windows 随后还会派发一次 contextmenu，别让它换成搜索框的菜单
      return done(menuForCurrent);
    }
    if (mod && e.code === "KeyC" && (e.shiftKey || (mac && e.altKey))) return done(() => copyPath(current));
    if (mod && e.code === "KeyC" && !e.shiftKey && !e.altKey) {
      const picked = inField ? field.current!.selectionStart !== field.current!.selectionEnd : !!String(window.getSelection() ?? "");
      if (!picked && current) return done(() => copyFile(current));
      return;
    }
    if (e.altKey && !e.ctrlKey && !e.metaKey && !e.shiftKey && /^Digit[1-9]$/.test(e.code)) {
      return done(() => {
        const i = firstVisible(list.current) + Number(e.code.slice(5)) - 1;
        if (i < sorted.length) setSelected(i);
        focusField();
      });
    }
    // 下拉框、播放器自己要用方向键；按钮要用回车。
    if (/^(SELECT|VIDEO|AUDIO)$/.test(target.tagName)) return;
    const last = sorted.length - 1;
    const move = (to: number) =>
      done(() => {
        if (last >= 0) setSelected(Math.max(0, Math.min(to, last)));
        focusField();
      });
    const at = Math.min(selected, last);
    const page = () => Math.max(1, Math.floor((list.current?.clientHeight ?? 0) / (list.current?.querySelector<HTMLElement>(".fx-find-row")?.offsetHeight || 46)) - 1);
    const emacs = e.ctrlKey && !e.metaKey && !e.altKey && !e.shiftKey;
    if ((e.key === "ArrowDown" && !e.shiftKey && !e.altKey) || (emacs && e.code === "KeyN")) return move(mod && e.key === "ArrowDown" ? last : at + 1);
    if ((e.key === "ArrowUp" && !e.shiftKey && !e.altKey) || (emacs && e.code === "KeyP")) return move(mod && e.key === "ArrowUp" ? 0 : at - 1);
    if (e.key === "PageDown") return move(at + page());
    if (e.key === "PageUp") return move(at - page());
    if (e.key === "Enter" && mod && e.shiftKey && current?.admin) return done(() => runAsAdmin(current));
    if (e.key === "Enter" && target.tagName !== "BUTTON") return done(() => (mod ? reveal(current) : open(current)));
    if (e.key === "Backspace" && inField && !query && includeDirs.length > 0) return done(() => setIncludeDirs((prev) => prev.slice(0, -1)));
  };
  useEffect(() => {
    const down = (e: KeyboardEvent) => onKey.current(e);
    const up = (e: KeyboardEvent) => e.key === "Alt" && setNumbered(-1);
    const menu = (e: MouseEvent) => {
      if (!keyMenu.current) return;
      keyMenu.current = false;
      e.preventDefault();
      e.stopPropagation();
    };
    const blur = () => {
      setNumbered(-1);
      // PDF 预览加载好时会把焦点抢进它自己的框里，之后的按键页面都收不到。不是用户点进去的就拿回来。
      setTimeout(() => {
        const el = document.activeElement;
        if (el?.tagName === "IFRAME" && pane.current?.contains(el) && !pane.current.matches(":hover")) field.current?.focus({ preventScroll: true });
      });
    };
    window.addEventListener("keydown", down, true);
    window.addEventListener("keyup", up, true);
    window.addEventListener("contextmenu", menu, true);
    window.addEventListener("blur", blur);
    return () => {
      window.removeEventListener("keydown", down, true);
      window.removeEventListener("keyup", up, true);
      window.removeEventListener("contextmenu", menu, true);
      window.removeEventListener("blur", blur);
    };
  }, []);

  const showPane = (panes.preview || panes.meta) && !!current;
  return (
    // 没有专门菜单的地方（工具栏、状态栏、空隙）也不出系统自带的菜单。
    <div class={`fx-page fx-find${showPane ? " has-pane" : ""}`} onContextMenu={(e) => showMenuAt(e, listMenu())}>
      <div class="fx-toolbar">
        <label class="fx-search" onContextMenu={(e) => showMenuAt(e, fieldMenu())}>
          <Search size={15} />
          <input
            ref={field}
            class="fx-search-input"
            placeholder="搜索文件名…"
            value={query}
            spellcheck={false}
            onInput={(e) => setQuery((e.target as HTMLInputElement).value)}
          />
          {state.busy && <span class="ui-spinner" />}
          <HelpTip
            text={
              state.engine === "everything"
                ? "支持 Everything 语法：\n*.pdf  ext:docx  size:>10mb  dm:today"
                : "支持通配符（如 报告*.pdf），多个关键词用空格隔开"
            }
          />
          {state.engine && <span class="fx-find-engine" title={state.note}>{engineNames[state.engine] ?? state.engine}</span>}
        </label>
        <Btn
          small
          ghost={includeDirs.length === 0}
          on={includeDirs.length > 0}
          title={includeDirs.length ? `已指定 ${includeDirs.length} 个搜索文件夹，点此继续添加` : "选择只在指定文件夹里搜索（可多选）"}
          onClick={pickIncludeFolders}
        >
          <FolderPlus size={14} />
          {includeDirs.length > 0 ? `指定 ${includeDirs.length}` : "指定目录"}
        </Btn>
        <button
          type="button"
          class={`ui-btn is-small${excludeDirs.length === 0 ? " is-ghost" : " is-on"}`}
          title={excludeDirs.length ? `已排除 ${excludeDirs.length} 个文件夹，点此管理` : "排除不搜索的文件夹或目录名"}
          onClick={openExcludeMenu}
        >
          <FolderX size={14} />
          {excludeDirs.length > 0 ? `排除 ${excludeDirs.length}` : "排除目录"}
        </button>
        {info?.scopes && state.engine === "spotlight" && includeDirs.length === 0 && (
          <select class="ui-select" aria-label="搜索范围" value={scope} onChange={(e) => { const v = (e.target as HTMLSelectElement).value; setScope(v); void Finder.setScope(v); }}>
            <option value="home">个人文件夹</option>
            <option value="all">整台电脑</option>
          </select>
        )}
        <select class="ui-select" aria-label="排序" value={sort} onChange={(e) => changeSort((e.target as HTMLSelectElement).value as Sort)}>
          {sorts.map((s) => <option key={s.value} value={s.value}>{s.label}</option>)}
        </select>
        <Btn small ghost icon title={panes.preview ? "隐藏预览区" : "显示预览区"} on={panes.preview} onClick={() => togglePane("preview")}>
          <PanelRight size={15} />
        </Btn>
        <Btn small ghost icon title={panes.meta ? "隐藏属性区" : "显示属性区"} on={panes.meta} onClick={() => togglePane("meta")}>
          <Info size={15} />
        </Btn>
        <Btn small ghost icon title="文件搜索设置" onClick={() => ctx.openSettings("sources:files")}>
          <Settings2 size={15} />
        </Btn>
      </div>
      {(includeDirs.length > 0 || excludeDirs.length > 0) && (
        <div class="fx-find-filters">
          {includeDirs.length > 0 && (
            <div class="fx-find-filter-group">
              <span class="fx-find-filter-label">只搜</span>
              {includeDirs.map((d) => (
                <button
                  key={d}
                  type="button"
                  class="fx-find-dirchip"
                  title={`只在 ${d} 里搜索\n点一下移除`}
                  onClick={() => {
                    setIncludeDirs((prev) => prev.filter((x) => x !== d));
                    focusField();
                  }}
                >
                  <FolderSearch size={12} />
                  <span>{baseName(d)}</span>
                  <X size={11} />
                </button>
              ))}
              <button type="button" class="fx-find-diradd" title="添加更多指定文件夹" onClick={pickIncludeFolders}>
                <Plus size={11} />
              </button>
            </div>
          )}
          {excludeDirs.length > 0 && (
            <div class="fx-find-filter-group">
              <span class="fx-find-filter-label is-exclude">排除</span>
              {excludeDirs.map((d) => (
                <button
                  key={d}
                  type="button"
                  class="fx-find-dirchip is-exclude"
                  title={`不搜索 ${d}\n点一下移除`}
                  onClick={() => {
                    setExcludeDirs((prev) => prev.filter((x) => x !== d));
                    focusField();
                  }}
                >
                  <FolderX size={12} />
                  <span>{baseName(d)}</span>
                  <X size={11} />
                </button>
              ))}
              <button type="button" class="fx-find-diradd is-exclude" title="添加更多排除文件夹" onClick={openExcludeMenu}>
                <Plus size={11} />
              </button>
            </div>
          )}
          <span class="fx-spacer" />
          <button
            type="button"
            class="fx-find-clear"
            onClick={() => {
              setIncludeDirs([]);
              setExcludeDirs([]);
              focusField();
            }}
          >
            清空目录筛选
          </button>
        </div>
      )}
      {state.searched && state.hint === "disk" && !hideDiskHint && (
        <div class="fx-warn fx-find-hint">
          <ShieldAlert size={15} />
          <span>聚焦能搜到、这里搜不到的文件，多半在其他应用的数据目录里（比如微信收到的文件）。系统只把这部分结果给有“完全磁盘访问权限”的应用。</span>
          <Btn small onClick={() => void Finder.openFullDisk()}>去授权</Btn>
          <Btn small onClick={() => void Settings.relaunch()}>重启应用</Btn>
          <Btn small ghost onClick={dismissDiskHint}>不再提示</Btn>
        </div>
      )}
      <div class="fx-find-body">
        <nav class="fx-find-kinds" aria-label="类型">
          {(info?.kinds ?? []).map((k) => (
            <button key={k.id} type="button" class={`fx-find-kind${k.id === kind ? " is-on" : ""}`} onClick={() => pickKind(k.id)} onContextMenu={(e) => showMenuAt(e, kindMenu(k))}>
              <Icon icon={k.icon} size={20} />
              <span>{k.title}</span>
            </button>
          ))}
        </nav>
        <div
          class={`fx-out fx-find-list${numbered >= 0 ? " is-numbered" : ""}`}
          ref={list}
          tabIndex={-1}
          onScroll={() => numbered >= 0 && setNumbered(firstVisible(list.current))}
          // 点列表不抢走搜索框的焦点，接着就能继续打字或按方向键（点在滚动条上时不拦，不然拖不动）。
          onMouseDown={(e) => {
            if (!(e.target as HTMLElement).closest(".fx-find-row")) return;
            e.preventDefault();
            focusField();
          }}
        >
          {sorted.length === 0 ? (
            <Empty
              title={state.busy ? "正在搜索…" : state.searched ? "没有找到文件" : "输入文件名开始搜索"}
              desc={state.searched || state.busy ? undefined : state.note}
            />
          ) : (
            sorted.map((h, i) => (
              <div
                key={h.path}
                class={`fx-find-row${h === current ? " is-selected" : ""}`}
                onClick={() => setSelected(i)}
                onDblClick={() => open(h)}
                onContextMenu={(e) => {
                  setSelected(i);
                  showMenuAt(e, fileMenu(h));
                }}
              >
                <img class="fx-find-icon" src={h.icon} alt="" loading="lazy" draggable={false} />
                <div class="fx-find-text">
                  <div class="fx-find-name">{h.name}</div>
                  <div class="fx-find-dir">{h.dir}</div>
                </div>
                <div class="fx-find-meta">
                  <span>{h.isDir ? "文件夹" : h.sizeText}</span>
                  <span>{h.modText}</span>
                </div>
                {numbered >= 0 && i >= numbered && i < numbered + 9 && <kbd class="fx-find-no">{i - numbered + 1}</kbd>}
              </div>
            ))
          )}
        </div>
        {showPane && current && (
          <div class="fx-out fx-find-pane" ref={pane}>
            <div class="fx-find-pane-body" onContextMenu={(e) => showMenuAt(e, previewMenu(current, e.target as HTMLElement))}>
              <FilePreview key={current.path} path={current.path} showPreview={panes.preview} showMeta={panes.meta} />
            </div>
            <div class="fx-out-bar">
              <Btn small primary onClick={() => open(current)}>
                <ExternalLink size={13} /> 打开
              </Btn>
              <Btn small onClick={() => reveal(current)}>
                <FolderOpen size={13} /> 所在文件夹
              </Btn>
              <span class="fx-spacer" />
              <Btn small ghost title={`复制路径（${key.mod}${key.shift}C）`} onClick={() => copyPath(current)}>
                <Copy size={13} /> 路径
              </Btn>
              {!current.isDir && (
                <Btn small ghost title="复制文件本身，可以粘贴到别的文件夹或聊天窗口" onClick={() => copyFile(current)}>
                  <Copy size={13} /> 文件
                </Btn>
              )}
            </div>
          </div>
        )}
      </div>
      <div class="fx-meta fx-find-status" title={state.truncated ? "结果较多，只显示了前面的，再输入几个字缩小范围" : undefined}>
        {state.searched ? `${state.truncated ? "前 " : ""}${sorted.length} 项 · ` : ""}
        ↑↓ 或 {key.alt}1…9 选择 · 回车打开 · {key.mod}K 菜单 · {key.mod}{key.shift}C 复制路径 · {key.mod}L 回到搜索框
        {state.searched && state.note ? ` · ${state.note}` : ""}
      </div>
    </div>
  );
}
