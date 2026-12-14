import { render } from "preact";
import "../shared/tokens.css";
import "../shared/motion.css";
import "../shared/controls.css";
import "./launcher.css";
import { App } from "./app";
import { installTooltips } from "../shared/tooltip";
import { installZoom } from "../shared/zoom";
import { installContextMenu } from "../shared/nativemenu";
import { reportPageErrors } from "../shared/errors";
import { Launcher, type MenuEntry } from "../mygo";

reportPageErrors("launcher");

installTooltips();
installZoom();
installContextMenu();
// 搜索栏的右键菜单用系统的：主窗口只有一条搜索栏那么高时，页面里画的菜单放不下。
(window as unknown as { __pocketMenu: Record<string, unknown> }).__pocketMenu.popup = (target: Element, entries: MenuEntry[], x: number, y: number) =>
  target.closest(".pk-header") ? Launcher.popupMenu(entries, Math.round(x), Math.round(y)) : null;

render(<App />, document.getElementById("app")!);
