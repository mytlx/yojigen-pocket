import { useEffect, useState } from "preact/hooks";
import { Settings } from "../mygo";
import type { SectionProps } from "./app";
import { EditorPath } from "./pathcombo";
import { HotkeysOffRow } from "./hotkeys";
import { Button, Hotkey, Row, Section, Segmented, Slider, Toggle } from "./ui";

export function General({ view, info, config, update, flash, navigate }: SectionProps) {
  const [openAtLogin, setOpenAtLogin] = useState(view.openAtLogin);
  const [loginError, setLoginError] = useState("");
  useEffect(() => setOpenAtLogin(view.openAtLogin), [view.openAtLogin]);
  const [trusted, setTrusted] = useState(true);
  const [reset, setReset] = useState(false);
  useEffect(() => {
    void Settings.permissions().then((p) => setTrusted(!!p.accessibility));
  }, []);
  const mac = info.platform === "darwin";
  const selectionModes: { value: string; label: string }[] = [
    { value: "off", label: "关闭" },
    { value: "accessibility", label: "只读取" },
    { value: "auto", label: "读取 + 模拟复制" },
  ];

  return (
    <>
      <Section>
        <Row
          label="唤出快捷键"
          help="在任何地方按下它，打开或隐藏主窗口"
          description={
            <button type="button" class="st-pill-link" style={{ marginLeft: 0 }} onClick={() => navigate("hotkeys")}>
              管理全部直达快捷键 →
            </button>
          }
          error={view.hotkeyErrors?.main}
        >
          <Hotkey
            value={config.hotkey}
            platform={info.platform}
            onChange={(v) =>
              void Settings.setHotkey("main", v).then(
                (msg) => flash(msg || "已保存", !!msg),
                (e: Error) => flash(e.message, true),
              )
            }
          />
        </Row>
        <HotkeysOffRow config={config} update={update} />
        <Row label="开机时启动" error={loginError}>
          <Toggle
            label="开机时启动"
            checked={openAtLogin}
            onChange={(v) => {
              setOpenAtLogin(v);
              Settings.setOpenAtLogin(v).then(
                () => setLoginError(""),
                (err: Error) => {
                  setOpenAtLogin(!v);
                  setLoginError(err.message);
                },
              );
            }}
          />
        </Row>
        <Row label="失去焦点时隐藏">
          <Toggle label="失去焦点时隐藏" checked={config.hideOnBlur} onChange={(v) => update((c) => (c.hideOnBlur = v))} />
        </Row>
      </Section>

      <Section title="窗口位置" help="按住搜索框空白处、标题栏或底栏即可拖动窗口。">
        <Row label="主窗口出现的位置">
          <Segmented
            value={config.panelPosition}
            options={[
              { value: "remember", label: "记住拖动后的位置" },
              { value: "center", label: "每次居中" },
            ]}
            onChange={(v) => update((c) => (c.panelPosition = v))}
          />
        </Row>
        <Row label="回到屏幕中间">
          <Button
            onClick={() => {
              void Settings.resetPanelPosition();
              setReset(true);
            }}
          >
            {reset ? "已复位" : "复位"}
          </Button>
        </Row>
      </Section>

      <Section title="首页">
        <Row
          label="排序方式"
          help="「常用」结合使用频次与近期加权，主力应用位置稳定、新功能用一两次也能上首页；「最近使用」严格按最后打开时间倒序，用过一次立刻排最前。"
        >
          <Segmented
            value={config.homeSort === "recent" ? "recent" : "frecency"}
            options={[
              { value: "frecency", label: "常用" },
              { value: "recent", label: "最近使用" },
            ]}
            onChange={(v) => update((c) => (c.homeSort = v))}
          />
        </Row>
      </Section>

      <Section title="带入内容" help="带入的文字或图片会变成搜索框里的一个块：回车照常搜索，后面输入功能名（如 翻译、md5）即可直接处理，退格键把块变回文字。">
        <Row
          label="带入选中的文字"
          help={
            mac
              ? "唤出主窗口或按直达快捷键时带入选中文字。\n• 只读取：通过辅助功能读取，不碰剪贴板，部分应用读不到。\n• 读取 + 模拟复制：读不到时替你按一次 ⌘C，读完恢复剪贴板。"
              : "唤出主窗口或按直达快捷键时带入选中文字。\n• 只读取：通过 UI 自动化接口读取，不按键也不碰剪贴板，部分应用读不到。\n• 读取 + 模拟复制：读不到时替你按一次复制键，读完恢复剪贴板。终端内从不模拟复制。"
          }
          error={
            mac && !trusted && config.selection.mode !== "off" ? (
              <>
                需要辅助功能权限才能读取。
                <button type="button" class="st-pill-link" onClick={() => navigate("about")}>
                  去环境检查授权 →
                </button>
              </>
            ) : undefined
          }
        >
          <Segmented value={config.selection.mode} options={selectionModes} onChange={(v) => update((c) => (c.selection.mode = v))} />
        </Row>
        <Row label="带入刚复制的内容" help="唤出时带入这段时间内新复制的内容，每次复制只带一次；0 为关闭。">
          <Slider value={config.autoFillSeconds} min={0} max={30} unit=" 秒" onChange={(v) => update((c) => (c.autoFillSeconds = v))} />
        </Row>
      </Section>

      <Section title="输入">
        <Row label="保留上次输入" help="隐藏后这段时间内再次唤出，保留输入框内容。">
          <Slider value={config.rememberSeconds} min={0} max={60} unit=" 秒" onChange={(v) => update((c) => (c.rememberSeconds = v))} />
        </Row>
      </Section>

      <Section title="编辑器">
        <Row label="默认外部编辑器" help="编辑脚本、主题样式与配置文件时使用。可下拉选择、浏览程序或填命令（如 code -n）；留空用系统默认。">
          <EditorPath config={config} update={update} />
        </Row>
      </Section>
    </>
  );
}
