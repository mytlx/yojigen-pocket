import { render } from "preact";
import "../shared/tokens.css";
import "../shared/motion.css";
import "../shared/controls.css";
import "./settings.css";
import "./catalog.css";
import { App } from "./app";
import { installTooltips } from "../shared/tooltip";
import { installZoom } from "../shared/zoom";
import { installContextMenu } from "../shared/nativemenu";
import { reportPageErrors } from "../shared/errors";

reportPageErrors("settings");

installTooltips();
installZoom();
installContextMenu();

render(<App />, document.getElementById("app")!);
