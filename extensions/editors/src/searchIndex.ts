import { pocket, type FileNode, type SearchDoc } from "../../sdk/pocket";
import { isMarkdownFile } from "./host";
import { splitFrontmatter } from "./notes/frontmatter";

const MAX_FILE_SIZE = 128 * 1024;
const MAX_BODY_CHARS = 32 * 1024;
const MAX_PREVIEW_CHARS = 4000;

function flattenFiles(nodes: FileNode[]): FileNode[] {
  const out: FileNode[] = [];
  for (const n of nodes) {
    if (n.isDir) {
      if (n.children?.length) out.push(...flattenFiles(n.children));
    } else {
      out.push(n);
    }
  }
  return out;
}

function fileStem(path: string): string {
  const base = path.slice(path.lastIndexOf("/") + 1);
  return base.replace(/\.[^.]+$/, "");
}

function dirOf(path: string): string {
  const i = path.lastIndexOf("/");
  return i > 0 ? path.slice(0, i) : "";
}

function parseFrontmatterMeta(front: string | null): { title?: string; tags: string[] } {
  if (!front) return { tags: [] };
  let title: string | undefined;
  const tags: string[] = [];
  const lines = front.split(/\r?\n/);
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i] ?? "";
    const titleMatch = /^title:\s*(.+)$/.exec(line.trim());
    if (titleMatch) {
      title = titleMatch[1]!.replace(/^["']|["']$/g, "").trim();
      continue;
    }
    const tagMatch = /^tags:\s*(.*)$/.exec(line.trim());
    if (tagMatch) {
      const rest = tagMatch[1]!.trim();
      if (rest.startsWith("[") && rest.endsWith("]")) {
        tags.push(
          ...rest
            .slice(1, -1)
            .split(",")
            .map((t) => t.replace(/^["']|["']$/g, "").trim())
            .filter(Boolean),
        );
      } else if (rest) {
        tags.push(
          ...rest
            .split(/[\s,]+/)
            .map((t) => t.trim())
            .filter(Boolean),
        );
      } else {
        while (i + 1 < lines.length && /^\s*-\s+/.test(lines[i + 1]!)) {
          i++;
          const v = lines[i]!.replace(/^\s*-\s+/, "").replace(/^["']|["']$/g, "").trim();
          if (v) tags.push(v);
        }
      }
    }
  }
  return { title, tags };
}

function buildDoc(scope: "notes" | "scratch", path: string, content: string, modified = Date.now()): SearchDoc {
  const isNote = scope === "notes";
  const split = isNote ? splitFrontmatter(content) : { front: null, body: content };
  const meta = isNote ? parseFrontmatterMeta(split.front) : { tags: [] };
  const baseTitle = fileStem(path);
  const title = meta.title || baseTitle;
  const dir = dirOf(path);
  const subParts: string[] = [];
  if (dir) subParts.push(dir);
  if (meta.tags.length) subParts.push(meta.tags.map((t) => `#${t}`).join(" "));
  if (!subParts.length) subParts.push(isNote ? "Markdown 笔记" : path);
  const body = split.body.slice(0, MAX_BODY_CHARS);
  const previewText = content.slice(0, MAX_PREVIEW_CHARS);
  return {
    id: path,
    title,
    subtitle: subParts.join(" · "),
    keywords: [baseTitle, ...meta.tags, ...(dir ? dir.split("/") : [])].filter(Boolean),
    body,
    icon: isNote ? "svg:notebook" : "svg:code",
    tool: scope,
    args: { path },
    preview: { type: isNote ? "text" : "code", text: previewText },
    actions: [
      { type: "openTool", title: isNote ? "打开笔记" : "打开草稿", tool: scope, args: { path } },
      { type: "copy", title: "复制正文", text: content.slice(0, MAX_BODY_CHARS) },
    ],
    updatedAt: modified,
  };
}

/** 扫描笔记/草稿目录并全量同步到宿主静态搜索索引。 */
export async function syncWorkspaceIndex(scope: "notes" | "scratch", tree: FileNode[], read: (path: string) => Promise<string>) {
  if (!pocket.search) return;
  const files = flattenFiles(tree).filter((n) => (scope === "notes" ? isMarkdownFile(n.name) : true));
  const docs: SearchDoc[] = [];
  for (const f of files) {
    if (f.size > MAX_FILE_SIZE) {
      docs.push(buildDoc(scope, f.path, "", f.modified));
      continue;
    }
    try {
      const content = await read(f.path);
      docs.push(buildDoc(scope, f.path, content, f.modified));
    } catch {
      // 跳过暂时读不到的文件
    }
  }
  await pocket.search.replace(scope, docs).catch(() => undefined);
}

/** 单文件新增/保存时增量更新搜索索引。 */
export async function upsertWorkspaceDoc(scope: "notes" | "scratch", path: string, content: string, modified = Date.now()) {
  if (!pocket.search) return;
  if (scope === "notes" && !isMarkdownFile(path)) return;
  await pocket.search.upsert(scope, [buildDoc(scope, path, content, modified)]).catch(() => undefined);
}

/** 文件删除或改名时移除旧路径索引。 */
export async function removeWorkspaceDocs(scope: "notes" | "scratch", paths: string[]) {
  if (!pocket.search || paths.length === 0) return;
  await pocket.search.remove(scope, paths).catch(() => undefined);
}
