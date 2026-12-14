import "./contextmenu.js";
import { Finder, Launcher } from "../mygo";

/** 换掉浏览器自带的右键菜单（contextmenu.js），并告诉它应用自己的页面怎么读写剪贴板。 */
export function installContextMenu() {
  const host = (window as unknown as { __pocketMenu: Record<string, unknown> }).__pocketMenu;
  host.read = () => Finder.clipboardText();
  host.copy = (text: string) => Launcher.copyText(text);
  host.open = (url: string) => Launcher.openExternal(url);
}
