import { Info } from "lucide-preact";

/** 轻量信息提示图标：收起啰嗦的说明文字，鼠标悬停或键盘聚焦时立即显示。 */
export function HelpTip({ text, size = 14 }: { text?: string; size?: number }) {
  if (!text) return null;
  return (
    <span class="ui-help" data-tip={text} tabIndex={0} role="note" aria-label={text}>
      <Info size={size} strokeWidth={1.85} />
    </span>
  );
}
