/** hosts 文字的解析，只用来着色和提示；真正写进文件时以 Go 里的为准。 */

const host = /^[A-Za-z0-9_]([A-Za-z0-9_.-]*[A-Za-z0-9_])?\.?$/;

export function isIP(s: string) {
  if (/^\d{1,3}(\.\d{1,3}){3}$/.test(s)) return s.split(".").every((n) => Number(n) <= 255 && String(Number(n)) === n);
  return s.includes(":") && /^[0-9a-f:.]+(%[\w.-]+)?$/i.test(s) && (s.match(/::/g) ?? []).length <= 1;
}

export interface HostsLine {
  /** 注释以外的部分。 */
  body: string;
  ip: string;
  rest: string;
  comment: string;
  error?: string;
}

export function parseHostsLine(line: string): HostsLine {
  const at = line.indexOf("#");
  const body = at < 0 ? line : line.slice(0, at);
  const comment = at < 0 ? "" : line.slice(at);
  const ipPart = /^\s*\S*/.exec(body)![0];
  const out: HostsLine = { body, ip: ipPart, rest: body.slice(ipPart.length), comment };
  const words = body.split(/\s+/).filter(Boolean);
  if (words.length === 0) return out;
  if (!isIP(words[0]!)) out.error = "开头不是 IP 地址，这一行不会生效";
  else if (words.length === 1) out.error = "后面没有域名，这一行不会生效";
  else {
    const bad = words.slice(1).find((w) => !host.test(w));
    if (bad) out.error = bad.includes("*") ? `hosts 不支持通配符：${bad}` : `域名不对：${bad}`;
  }
  return out;
}

/** 给选中的几行加上注释；都已经是注释时去掉。返回要替换的范围和新内容。 */
export function toggleComments(text: string, start: number, end: number) {
  const from = text.lastIndexOf("\n", start - 1) + 1;
  const stop = text.indexOf("\n", Math.max(end > start && text[end - 1] === "\n" ? end - 1 : end, from));
  const to = stop < 0 ? text.length : stop;
  const lines = text.slice(from, to).split("\n");
  const filled = lines.filter((l) => l.trim());
  const off = filled.length > 0 && filled.every((l) => /^\s*#/.test(l));
  const next = lines.map((l) => (off ? l.replace(/^(\s*)# ?/, "$1") : l.trim() || lines.length === 1 ? `# ${l}` : l));
  return { from, to, text: next.join("\n") };
}
