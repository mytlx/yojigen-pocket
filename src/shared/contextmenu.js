// 没有专门菜单的地方点右键时用的菜单，代替浏览器自带的那个。
//
// 输入框和编辑区：剪切、复制、粘贴、全选。选中了文字：复制。链接：打开、复制地址。其余地方什么都不弹。
// 已经有自己菜单的地方（事件被 preventDefault 或拦下了）不受影响。
//
// 这个文件不依赖任何东西，三处共用：应用自己的页面（nativemenu.ts 引入）、扩展页面（Go 把它接在
// /__pocket.js 后面）、脚本的 panel 页面（pluginframe.tsx 写进页面里）。所以只能用普通脚本的写法，
// 样式也写在元素上，不指望页面里有什么 CSS。
(() => {
  if (window.__pocketMenu) return;
  const mac = /Mac/.test(navigator.platform);
  // 页面能帮上忙的事。没有的就不显示对应的项。
  const host = (window.__pocketMenu = {});
  const api = (name) => {
    const p = window.pocket;
    if (host[name]) return host[name];
    if (p && name === "read") return p.readClipboard;
    if (p && name === "copy") return p.copyText;
    if (p && name === "open") return p.openExternal;
    return undefined;
  };

  let close = null;

  const textField = (el) => {
    const f = el.closest("input, textarea");
    if (!f || f.disabled) return null;
    return f.tagName === "TEXTAREA" || /^(text|search|url|tel|email|password|number|)$/.test(f.getAttribute("type") || "") ? f : null;
  };

  function entries(target) {
    const key = (k) => (mac ? "⌘" : "Ctrl+") + k;
    const field = textField(target);
    const rich = !field && target.isContentEditable ? target.closest('[contenteditable]:not([contenteditable="false"])') : null;
    const box = field || rich;
    const secret = !!field && field.type === "password";
    let text = "";
    if (field) {
      // 数字、邮箱输入框拿不到选区。
      const a = field.selectionStart, b = field.selectionEnd;
      text = a === null ? String(getSelection() || "") : field.value.slice(a, b);
    } else {
      const sel = getSelection();
      if (sel && !sel.isCollapsed && (rich || sel.containsNode(target, true))) text = String(sel);
    }
    const focus = () => box && document.activeElement !== box && !box.contains(document.activeElement) && box.focus();
    const command = (name) => {
      try {
        return document.execCommand(name);
      } catch {
        return false;
      }
    };
    const copy = () => {
      if (!command("copy") && api("copy")) void api("copy")(text);
    };
    if (box) {
      const locked = !!field && field.readOnly;
      const list = [
        { label: "剪切", hint: key("X"), sc: "mod+x", off: !text || locked || secret, run: () => { focus(); if (!command("cut")) { copy(); command("delete"); } } },
        { label: "复制", hint: key("C"), sc: "mod+c", off: !text || secret, run: () => { focus(); copy(); } },
      ];
      if (api("read")) {
        list.push({
          label: "粘贴", hint: key("V"), sc: "mod+v", off: locked, run: () => {
            void Promise.resolve(api("read")()).then((value) => {
              focus();
              const at = box.contains(document.activeElement) ? document.activeElement : box;
              const data = new DataTransfer();
              if (value) data.setData("text/plain", value);
              // 先让页面自己的粘贴处理（编辑器、能贴图片的搜索框），没人处理再当作普通文字插进去。
              const left = at.dispatchEvent(new ClipboardEvent("paste", { clipboardData: data, bubbles: true, cancelable: true }));
              if (left && value) document.execCommand("insertText", false, value);
            });
          },
        });
      }
      list.push(null, {
        label: "全选", hint: key("A"), sc: "mod+a", off: field ? !field.value : false, run: () => { focus(); if (field) field.select(); else command("selectAll"); },
      });
      return list;
    }
    const list = [];
    if (text.trim()) list.push({ label: "复制", hint: key("C"), sc: "mod+c", run: copy });
    const link = target.closest("a[href]");
    const url = link && typeof link.href === "string" && /^https?:/.test(link.href) && !link.href.startsWith(location.origin) ? link.href : "";
    if (url) {
      if (list.length) list.push(null);
      if (api("open")) list.push({ label: "打开链接", run: () => void api("open")(url) });
      if (api("copy")) list.push({ label: "复制链接地址", run: () => void api("copy")(url) });
    }
    return list;
  }

  function show(x, y, list) {
    if (close) close();
    const root = document.documentElement;
    const dark = root.dataset.theme ? root.dataset.theme === "dark" : matchMedia("(prefers-color-scheme: dark)").matches;
    const menu = document.createElement("div");
    menu.className = "pk-ctx is-basic"; // 页面里的弹层按 .pk-ctx 判断菜单开着没有
    menu.setAttribute("role", "menu");
    menu.style.cssText =
      "all:initial;position:fixed;z-index:2147483000;box-sizing:border-box;min-width:168px;max-width:calc(100vw - 12px);max-height:calc(100vh - 12px);overflow-y:auto;padding:5px;border-radius:12px;" +
      "user-select:none;-webkit-user-select:none;cursor:default;font:12.5px/1.4 var(--font-ui, system-ui, sans-serif);" +
      (dark
        ? "background:#2d3038;color:var(--text, #f1f2f5);box-shadow:0 10px 30px rgba(0,0,0,.45), inset 0 0 0 .5px rgba(255,255,255,.16);"
        : "background:#fff;color:var(--text, #1d1f24);box-shadow:0 10px 30px rgba(0,0,0,.18), 0 0 0 .5px rgba(0,0,0,.12);");
    const rows = [];
    let active = -1;
    const mark = (i) => {
      active = i;
      rows.forEach((r, j) => (r.el.style.background = j === i ? `var(--sel-fill, ${dark ? "rgba(255,255,255,.12)" : "rgba(0,0,0,.07)"})` : "transparent"));
    };
    const choose = (i) => {
      const r = rows[i];
      if (!r) return;
      done();
      r.run();
    };
    for (const e of list) {
      const el = document.createElement("div");
      if (!e) {
        el.style.cssText = `height:1px;margin:4px 8px;background:${dark ? "rgba(255,255,255,.12)" : "rgba(0,0,0,.09)"}`;
        menu.append(el);
        continue;
      }
      el.setAttribute("role", "menuitem");
      el.style.cssText = `display:flex;align-items:center;min-height:28px;padding:0 10px;border-radius:7px;white-space:nowrap;${e.off ? "opacity:.4" : ""}`;
      const label = document.createElement("span");
      label.textContent = e.label;
      label.style.flex = "1";
      el.append(label);
      if (e.hint) {
        const hint = document.createElement("span");
        hint.textContent = e.hint;
        hint.style.cssText = "margin-left:24px;font-size:11px;opacity:.55";
        el.append(hint);
      }
      if (e.off) el.setAttribute("aria-disabled", "true");
      else {
        const i = rows.push({ el, run: e.run }) - 1;
        el.addEventListener("mousemove", () => active !== i && mark(i));
        el.addEventListener("click", () => choose(i));
      }
      menu.append(el);
    }
    menu.addEventListener("mouseleave", () => mark(-1));
    // 不抢焦点，不动选区。
    menu.addEventListener("mousedown", (e) => e.preventDefault());
    menu.addEventListener("contextmenu", (e) => { e.preventDefault(); e.stopPropagation(); });

    const onKey = (e) => {
      if (["Shift", "Control", "Alt", "Meta"].includes(e.key)) return;
      if (["Escape", "ArrowDown", "ArrowUp", "Enter", "Tab"].includes(e.key)) {
        e.preventDefault();
        e.stopImmediatePropagation();
        if (e.key === "ArrowDown") return mark((active + 1) % rows.length);
        if (e.key === "ArrowUp") return mark((active <= 0 ? rows.length : active) - 1);
        if (e.key === "Enter" && active >= 0) return choose(active);
      }
      done();
    };
    const away = (e) => { if (!menu.contains(e.target)) done(); };
    const listen = (on) => {
      const f = on ? "addEventListener" : "removeEventListener";
      window[f]("keydown", onKey, true);
      window[f]("mousedown", away, true);
      window[f]("wheel", away, true);
      window[f]("blur", done);
      window[f]("resize", done);
    };
    const done = () => {
      listen(false);
      menu.remove();
      if (close === done) close = null;
    };
    close = done;
    (document.body || root).append(menu);
    menu.style.left = Math.max(6, Math.min(x, innerWidth - menu.offsetWidth - 6)) + "px";
    menu.style.top = Math.max(6, Math.min(y, innerHeight - menu.offsetHeight - 6)) + "px";
    listen(true);
  }

  window.addEventListener("contextmenu", (e) => {
    if (e.defaultPrevented) return;
    e.preventDefault();
    const at = e.composedPath()[0];
    const target = at instanceof Element ? at : at instanceof Node ? at.parentElement : null;
    const list = target ? entries(target) : [];
    if (!list.length) return void (close && close());
    let { clientX: x, clientY: y } = e;
    if (!x && !y) {
      // 键盘上的菜单键：没有鼠标位置。
      const r = target.getBoundingClientRect();
      x = r.left + 12;
      y = r.top + Math.min(r.height, 28);
    }
    // 页面可以改用系统的菜单（主窗口的搜索栏：窗口矮，画在页面里会被挤住）。返回 null 表示不用。
    const native = host.popup && host.popup(target, list.map((e) => (e ? { label: e.label, shortcut: e.sc || "", disabled: !!e.off } : { label: "" })), x, y);
    if (native) {
      if (close) close();
      void Promise.resolve(native).then((i) => {
        const e = list[i];
        if (e && !e.off) e.run();
      });
      return;
    }
    show(x, y, list);
  });

  // Windows 上按一下 Alt 再松开，焦点会跑到窗口左上角的系统菜单里，接着打字就没反应了。
  window.addEventListener("keyup", (e) => { if (!mac && e.key === "Alt") e.preventDefault(); });
})();
