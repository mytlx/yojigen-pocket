import type { ComponentChildren } from "preact";
import { Check } from "lucide-preact";

const CHECK_RE = /^(\s*-\s*\[)([ xX])(\]\s*)(.*)$/;
const BULLET_RE = /^(\s*)[-*]\s+(.*)$/;
const ORDERED_RE = /^(\s*)(\d+)\.\s+(.*)$/;
const HEADING_RE = /^(#{1,3})\s+(.*)$/;
const HR_RE = /^\s*(-{3,}|\*{3,})\s*$/;

// 行内语法：`code`、**bold**、~~strike~~、*italic*、<u>underline</u>
const INLINE_RE = /(`[^`]+`|\*\*[^*]+\*\*|~~[^~]+~~|\*[^*]+\*|<u>[^<]+<\/u>)/g;

function renderInline(text: string): ComponentChildren[] {
  const out: ComponentChildren[] = [];
  let last = 0;
  let k = 0;
  INLINE_RE.lastIndex = 0;
  let m: RegExpExecArray | null;
  while ((m = INLINE_RE.exec(text)) !== null) {
    if (m.index > last) out.push(text.slice(last, m.index));
    const tok = m[0];
    if (tok.startsWith("`")) {
      out.push(<code class="sk-code" key={k++}>{tok.slice(1, -1)}</code>);
    } else if (tok.startsWith("**")) {
      out.push(<strong key={k++}>{tok.slice(2, -2)}</strong>);
    } else if (tok.startsWith("~~")) {
      out.push(<del key={k++}>{tok.slice(2, -2)}</del>);
    } else if (tok.startsWith("*")) {
      out.push(<em key={k++}>{tok.slice(1, -1)}</em>);
    } else if (tok.startsWith("<u>") && tok.endsWith("</u>")) {
      out.push(<u key={k++}>{tok.slice(3, -4)}</u>);
    }
    last = m.index + tok.length;
  }
  if (last < text.length) out.push(text.slice(last));
  return out;
}

/** 轻量安全的 Markdown 渲染器（零 innerHTML，支持标题、粗斜体、删除线、行内代码、列表、引用与可点击待办）。 */
export function StickyMarkdown({
  text,
  onToggleCheck,
}: {
  text: string;
  onToggleCheck: (lineIdx: number) => void;
}) {
  const lines = text.split("\n");
  return (
    <div class="sk-md">
      {lines.map((line, i) => {
        if (HR_RE.test(line)) {
          return <hr class="sk-hr" key={i} />;
        }
        const ck = CHECK_RE.exec(line);
        if (ck) {
          const done = ck[2] !== " ";
          return (
            <div class={`sk-check-line${done ? " is-done" : ""}`} key={i}>
              <button
                type="button"
                class="sk-check-box"
                onMouseDown={(e) => e.stopPropagation()}
                onClick={(e) => {
                  e.stopPropagation();
                  onToggleCheck(i);
                }}
              >
                {done && <Check class="sk-check-icon" strokeWidth={3} />}
              </button>
              <span class="sk-check-text">{ck[4] ? renderInline(ck[4]) : "\u00a0"}</span>
            </div>
          );
        }
        const h = HEADING_RE.exec(line);
        if (h) {
          const lvl = h[1]!.length;
          return (
            <div class={`sk-h sk-h${lvl}`} key={i}>
              {renderInline(h[2]!)}
            </div>
          );
        }
        if (line.startsWith("> ")) {
          return (
            <div class="sk-quote" key={i}>
              {renderInline(line.slice(2))}
            </div>
          );
        }
        const bl = BULLET_RE.exec(line);
        if (bl) {
          return (
            <div class="sk-list-line" key={i}>
              <span class="sk-bullet">•</span>
              <span>{renderInline(bl[2]!)}</span>
            </div>
          );
        }
        const ol = ORDERED_RE.exec(line);
        if (ol) {
          return (
            <div class="sk-list-line" key={i}>
              <span class="sk-ol-num">{ol[2]}.</span>
              <span>{renderInline(ol[3]!)}</span>
            </div>
          );
        }
        return (
          <div class="sk-line" key={i}>
            {line ? renderInline(line) : "\u00a0"}
          </div>
        );
      })}
    </div>
  );
}
