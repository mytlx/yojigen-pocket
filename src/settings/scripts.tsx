import { useEffect, useState } from "preact/hooks";
import { Settings, events, type CommandInfo } from "../mygo";
import { Icon } from "../shared/icons";
import { formatAccelerator } from "../shared/theme";
import type { SectionProps } from "./app";
import { Button, Row, Section, Text } from "./ui";

const languages = [
  { value: "bash", label: "Bash", platforms: ["darwin", "linux", "windows"] },
  { value: "python", label: "Python", platforms: ["darwin", "linux", "windows"] },
  { value: "node", label: "Node.js", platforms: ["darwin", "linux", "windows"] },
  { value: "powershell", label: "PowerShell", platforms: ["windows", "darwin"] },
];

const modeLabel: Record<string, string> = {
  silent: "静默", toast: "通知", text: "文本", detail: "Markdown", list: "列表", filter: "实时过滤", panel: "网页",
};

/**
 * 脚本命令：commands 目录里的脚本。在这里新建、编辑；它们的快捷键和别的快捷键一起在「快捷键」里改，
 * 这里只显示出来，点一下跳过去。
 */
export function Scripts({ info, config, update, arg, navigate }: SectionProps) {
  const [commands, setCommands] = useState<CommandInfo[]>([]);
  const [creating, setCreating] = useState(arg === "new");
  const [name, setName] = useState("");
  const [language, setLanguage] = useState(info.platform === "windows" ? "powershell" : "bash");
  const [createError, setCreateError] = useState("");

  const refresh = () => void Settings.commands().then(setCommands);
  useEffect(() => {
    refresh();
    return events.resultsChanged.on(refresh);
  }, []);
  useEffect(() => setCreating(arg === "new"), [arg]);

  const create = async () => {
    try {
      await Settings.createCommand(language, name);
      setCreating(false);
      setName("");
      setCreateError("");
      refresh();
    } catch (err) {
      setCreateError(err instanceof Error ? err.message : String(err));
    }
  };

  return (
    <>
    <Section
      title="脚本命令"
      description="commands 目录里的任何脚本都是一个命令，保存后马上能搜到。头部写几行 @pocket. 注释就能设置标题、参数、输出方式和默认快捷键。"
      actions={
        <>
          <Button onClick={() => void Settings.openFolder("commands")}>打开目录</Button>
          <Button primary onClick={() => setCreating(!creating)}>新建</Button>
        </>
      }
    >
      {creating && (
        <div class="st-create">
          <Text value={name} width={240} placeholder="命令名称，例如：打开项目" onChange={setName} />
          <select class="st-select" aria-label="语言" value={language} onChange={(e) => setLanguage((e.target as HTMLSelectElement).value)}>
            {languages.filter((l) => l.platforms.includes(info.platform)).map((l) => (
              <option key={l.value} value={l.value}>{l.label}</option>
            ))}
          </select>
          <Button primary disabled={!name.trim()} onClick={() => void create()}>创建并编辑</Button>
          {createError && <span class="st-row-error">{createError}</span>}
        </div>
      )}
      {commands.length === 0 && <div class="st-empty">还没有脚本。点「新建」写第一个。</div>}
      {commands.map((c) => {
        const hotkey = config.hotkeys[c.id] ?? c.hotkey ?? "";
        return (
          <div class="st-item" key={c.id}>
            <Icon icon={c.icon || "svg:terminal"} size={28} />
            <div class="st-item-text">
              <div class="st-row-label">
                {c.title}
                <span class="st-tag">{modeLabel[c.mode] ?? c.mode}</span>
              </div>
              <div class="st-row-desc">{c.desc || c.path}</div>
              {c.problems?.map((p) => <div class="st-row-error" key={p}>{p}</div>)}
            </div>
            <button
              class={`st-kbd-link${hotkey ? "" : " is-empty"}`}
              title={hotkey ? "在「快捷键」里改" : "在「快捷键」里给它设一个"}
              onClick={() => navigate("hotkeys", c.id)}
            >
              {hotkey ? formatAccelerator(hotkey, info.platform).map((k) => <kbd key={k}>{k}</kbd>) : "设快捷键"}
            </button>
            <Button onClick={() => void Settings.editFile(c.path)}>编辑</Button>
          </div>
        );
      })}
    </Section>

    <Section title="编辑器">
      <Row label="外部编辑器" description="点击「编辑」或新建脚本后打开文件所用的命令，例如 code 或 subl；留空用系统默认">
        <Text value={config.editor ?? ""} width={200} placeholder="系统默认" mono onChange={(v) => update((c) => (c.editor = v))} />
      </Row>
    </Section>
    </>
  );
}
