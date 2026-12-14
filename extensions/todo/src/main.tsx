import { render } from "preact";
import { useEffect, useState } from "preact/hooks";
import { pocket, type PocketContext } from "../../sdk/pocket";
import "../../../src/shared/tokens.css";
import "../../../src/shared/motion.css";
import "../../../src/shared/controls.css";
import "./todo.css";
import { installTooltips } from "../../../src/shared/tooltip";
import { installZoom } from "../../../src/shared/zoom";
import { startStore } from "./store";
import { App } from "./app";

installTooltips();
installZoom();
// 没有自己菜单的地方也不弹浏览器的；输入框里由主程序给出剪切、复制、粘贴。
window.addEventListener("contextmenu", (e) => {
  if (!(e.target as HTMLElement).closest("input, textarea")) e.preventDefault();
});

function Root() {
  const [ctx, setCtx] = useState<PocketContext | null>(null);
  useEffect(() => pocket.onEnter((c) => setCtx({ ...c })), []);
  return ctx && <App ctx={ctx} />;
}

void pocket.ready.then(startStore);
render(<Root />, document.getElementById("app")!);
