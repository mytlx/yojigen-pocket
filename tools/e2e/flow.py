#!/usr/bin/env python3
"""端到端测试：通过 mygo 的自动化接口驱动正在运行的应用。由 tools/e2e/run.sh 启动。

按键都是在页面里派发的合成事件，不会向系统发送真实按键。"""
import base64, json, os, socket, sys, time
os.chdir(os.environ['POCKET_E2E_DIR'])
HOME = os.path.abspath('home')
os.makedirs('shots', exist_ok=True)
def call(method, params=None, timeout=20):
    s = socket.socket(socket.AF_UNIX); s.settimeout(timeout); s.connect('app.sock')
    s.sendall((json.dumps({"id":1,"method":method,"params":params or {}})+"\n").encode())
    buf=b""
    while not buf.endswith(b"\n"):
        c=s.recv(1<<20)
        if not c: break
        buf+=c
    s.close()
    r=json.loads(buf)
    if 'error' in r: raise RuntimeError(r['error'])
    return r['result']
PANEL=None
def windows(): return call('windows')['windows']
def panel_id():
    for w in windows():
        if w['url'].rstrip('/').endswith('localhost') or 'settings' not in w['url']: return w['id']
def js(code, win=None):
    p={'script':code}
    p['window']=win or panel_id()
    return call('eval',p).get('value')
def shot(name, win=None):
    r=call('capture',{'window':win or panel_id()}); open(f'shots/{name}.png','wb').write(base64.b64decode(r['png'])); return name
def wait(t=0.35): time.sleep(t)
def show():
    js('mygo.call("Settings.PreviewPanel",true)'); wait(0.4)
def visible():
    return [w for w in windows() if w['id']==panel_id()][0]['visible']
def typed(text):
    # 停在功能页或命令输出里时，再次唤出会原样回到那里（没有搜索框）；先按 Esc 回到搜索。
    for _ in range(3):
        if js('!!document.querySelector(".pk-input")'): break
        js('(()=>{const t=document.activeElement&&document.activeElement!==document.body?document.activeElement:document.querySelector(".pk-panel");t.dispatchEvent(new KeyboardEvent("keydown",{key:"Escape",code:"Escape",bubbles:true,cancelable:true}));return 1})()'); time.sleep(0.3)
    js('''(()=>{const i=document.querySelector(".pk-input");const s=Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,"value").set;s.call(i,%s);i.dispatchEvent(new Event("input",{bubbles:true}));return 1})()''' % json.dumps(text)); wait()
def press(key, code=None, **mods):
    init=dict(key=key,code=code or ('Key'+key.upper() if len(key)==1 and key.isalpha() else key),bubbles=True,cancelable=True,**mods)
    js('''(()=>{const t=document.activeElement&&document.activeElement!==document.body?document.activeElement:document.querySelector(".pk-panel");t.dispatchEvent(new KeyboardEvent("keydown",%s));return 1})()''' % json.dumps(init)); wait()
def rows():
    return js('[...document.querySelectorAll(".pk-row")].map(r=>r.querySelector(".pk-row-title").innerText)')
def text_of(sel):
    return (js('(document.querySelector(%s)||{}).innerText||""' % json.dumps(sel)) or '').strip()

def fill(sel, value, win=None):
    """给输入框或文本框填值，并触发 input 事件（不发真实按键）。"""
    return js('''(()=>{const el=document.querySelector(%s);if(!el)return false;const proto=el.tagName==="TEXTAREA"?HTMLTextAreaElement.prototype:HTMLInputElement.prototype;Object.getOwnPropertyDescriptor(proto,"value").set.call(el,%s);el.dispatchEvent(new Event("input",{bubbles:true}));return true})()''' % (json.dumps(sel), json.dumps(value)), win)
def texts(sel, win=None):
    return js('[...document.querySelectorAll(%s)].map(e=>e.innerText.trim())' % json.dumps(sel), win) or []
def window_by(part):
    for w in windows():
        if part in w['url']:
            return w
    return None
def open_feature(keyword, wait_s=0.6):
    typed(keyword)
    # 等结果列表稳定下来再回车：机器忙的时候，结果晚到一点，回车就会打开上一次列表里的第一项。
    last=None
    for _ in range(12):
        cur=rows()[:3]
        if cur and cur==last: break
        last=cur; time.sleep(0.12)
    press('Enter'); wait(wait_s)
fails=[]
def check(name, ok, detail=""):
    print(('ok  ' if ok else 'FAIL'), name, '' if ok else detail)
    if not ok: fails.append(name)

def soft(name, ok, detail=""):
    """依赖联网或本机环境的检查：不通过只提示，不算失败。"""
    print(('ok  ' if ok else 'WARN'), name, '' if ok else detail)
def click(sel, win=None):
    return js('(()=>{const el=document.querySelector(%s);if(!el)return false;el.click();return true})()' % json.dumps(sel), win)
def click_text(sel, text, win=None):
    return js('(()=>{const el=[...document.querySelectorAll(%s)].find(e=>e.innerText.trim()===%s);if(!el)return false;el.click();return true})()' % (json.dumps(sel), json.dumps(text)), win)
def wait_for(expr, timeout=4.0, win=None):
    t=time.time()
    while time.time()-t<timeout:
        if js(expr, win): return True
        time.sleep(0.15)
    return False
def close_window(w):
    js('setTimeout(()=>mygo.call("Windows.Control","close",0),30);1', w['id']); wait(0.8)

EXT=os.environ.get('POCKET_E2E_EXT','')
def ext_eval(code, win=None, timeout=8):
    """在扩展页面里面执行一段代码（只有测试构建允许）。"""
    return js('window.__pluginEval(%s)' % json.dumps(code), win)
def ext_error(code, win=None):
    try:
        ext_eval(code, win); return None
    except RuntimeError as e:
        return str(e)
def installed(): return {p['id']:p for p in (js('mygo.call("Extensions.List")') or [])}

show()
# --- 计算器
typed('1+2*3'); r=rows(); check('计算器', r[:1]==['7'], r)
press('Enter'); wait(0.2); check('回车后隐藏窗口', not visible())
show()
check('再次唤出时窗口可见', visible())
clip=js('mygo.call("Launcher.Config").then(()=>1)')
typed('b64 hello'); r=rows(); check('小工具：b64', r[:1]==['aGVsbG8='], r)
typed('255 to hex'); r=rows(); check('进制换算', r[:1]==['0xff'], r)
typed('10 km to mi'); r=rows(); check('单位换算', r[:1]==['6.2137119224 mi'], r)
typed('uuid'); r=rows(); check('UUID（功能页在前，结果在后）', r[0]=='UUID 与密码' and any(len(x)==36 and x.count('-')==4 for x in r), r[:2])
# --- 拼音
typed('calc'); r=rows(); check('英文找应用', 'Calculator' in r[:3] or '计算器' in r[:3], r[:5])
typed('hdjsq'); r=rows(); check('拼音首字母找系统命令（活动监视器）', '活动监视器' in r[:2], r[:5])
typed('xtxx'); r=rows(); check('拼音找脚本（系统信息）', '系统信息' in r[:2], r[:5])
typed('qksyjl'); r=rows(); check('拼音找内置命令', '清空使用记录' in r[:2], r[:5])
# --- 动作面板
typed('打开配置'); r=rows(); check('中文搜索', r[0]=='打开配置目录', r[:3])
press('k', metaKey=True); wait(0.2)
titles=js('[...document.querySelectorAll(".pk-action span:first-child")].map(x=>x.innerText)')
check('动作面板列出动作', '执行' in titles and '固定到首页' in titles and '复制标题' in titles, titles)
shot('actions')
press('Escape'); wait(0.2); check('Esc 关闭动作面板', js('!document.querySelector(".pk-actions")'))
# --- 固定
press('p', metaKey=True, shiftKey=True); wait(0.5)
typed(''); wait(0.2)
home=js('[...document.querySelectorAll(".pk-tile")].map(t=>t.querySelector(".pk-tile-title").innerText+(t.querySelector(".pk-tile-pin")?"*":""))')
check('固定到首页', '打开配置目录*' in home, home)
# --- 作用域
typed('剪贴板'); r=rows(); check('剪贴板入口', r[0]=='剪贴板历史', r[:3])
press('Tab'); wait(0.3)
check('Tab 进入作用域', text_of('.pk-scope')=='剪贴板历史', text_of('.pk-scope'))
r=rows(); check('作用域内有历史（刚才复制的 7）', '7' in r, r[:6])
shot('clipboard')
press('Escape'); wait(0.2); check('Esc 退出作用域', not js('!!document.querySelector(".pk-scope")'))
# --- 前缀
typed('cb 7'); r=rows(); check('前缀 cb', '7' in r, r[:3])
typed('> echo 你好'); r=rows(); check('命令行前缀', r[:1]==['echo 你好'], r)
press('Enter'); wait(0.8)
check('命令输出显示在文本视图', '你好' in text_of('.pk-text'), text_of('.pk-text'))
shot('shell')
press('Escape'); wait(0.2); check('Esc 返回', not js('!!document.querySelector(".pk-text")'))
# --- 脚本
typed('系统信息')
# 系统自带的应用也叫“系统信息”，而且应用排在前面：先移到脚本那一行再回车，免得把应用打开。
idx=js('[...document.querySelectorAll(".pk-row")].findIndex(r=>((r.querySelector(".pk-row-subtitle")||{}).innerText||"").includes("text 模式"))')
check('同名时应用排在脚本前面，脚本仍然搜得到', idx is not None and idx>=0, idx)
for _ in range(max(idx or 0, 0)): press('ArrowDown')
press('Enter'); wait(1.2)
out=text_of('.pk-text'); check('text 模式脚本', 'CPU' in out, out[:80]); shot('script-text')
press('Escape'); wait(0.2)
lp=os.path.join(HOME,'commands','列表测试.sh')
open(lp,'w').write('#!/bin/bash\n# @pocket.title 列表测试\n# @pocket.icon 📚\n# @pocket.mode list\nprintf "苹果\\t水果\\tcopy:apple\\n香蕉\\t水果\\tcopy:banana\\n白菜\\t蔬菜\\tcopy:cabbage\\n"\n')
os.chmod(lp,0o755); wait(0.6)
typed('列表测试'); press('Enter'); wait(0.8)
check('list 模式进入作用域', '列表测试' in text_of('.pk-scope'), text_of('.pk-scope'))
r=rows(); check('list 模式列出结果', r==['苹果','香蕉','白菜'], r)
typed('xj'); r=rows(); check('list 模式拼音过滤', r==['香蕉'], r)
shot('script-list')
press('Escape'); press('Escape'); wait(0.2); os.remove(lp); wait(0.4)
typed('进程查询'); press('Enter'); wait(0.9)
r=rows(); check('filter 模式首屏', len(r)>0, r)
typed('launchd'); wait(0.7); r=rows(); check('filter 模式随输入重跑', r[:1]==['launchd'], r[:3])
press('Escape'); press('Escape'); wait(0.2)
# --- 热重载
p=os.path.join(HOME,'commands','热重载测试.sh')
open(p,'w').write('#!/bin/bash\n# @pocket.title 热重载测试\n# @pocket.mode detail\necho "# 标题"\necho "**粗体** 和 \\`代码\\`"\n')
os.chmod(p,0o755); t=time.time(); ok=False
while time.time()-t<1.5:
    typed('热重载测试')
    if rows()[:1]==['热重载测试']: ok=True; break
check(f'新脚本 {time.time()-t:.2f}s 内可搜到', ok)
press('Enter'); wait(1.0)
html=js('(document.querySelector(".pk-markdown")||{}).innerHTML||""')
check('detail 模式渲染 Markdown', '<h1>' in html and '<strong>' in html and '<code>' in html, html)
shot('script-detail')
press('Escape'); wait(0.2); os.remove(p)
# --- 表单参数
p=os.path.join(HOME,'commands','参数测试.sh')
open(p,'w').write('#!/bin/bash\n# @pocket.title 参数测试\n# @pocket.keywords cs\n# @pocket.mode text\n# @pocket.arg1 {"name":"名字","placeholder":"输入名字"}\n# @pocket.arg2 {"name":"语气","type":"dropdown","options":["开心","平静"],"optional":true}\necho "$1/$2"\n')
os.chmod(p,0o755); wait(0.6)
typed('参数测试'); press('Enter'); wait(0.4)
check('缺参数时显示表单', js('document.querySelectorAll(".pk-field").length')==2)
shot('form')
press('Escape'); wait(0.2)
typed('cs 小明'); r=rows(); check('关键词 + 参数', r[:1]==['参数测试'], r[:3])
press('Enter'); wait(0.7); check('内联参数传给脚本', text_of('.pk-text').startswith('小明/'), text_of('.pk-text'))
press('Escape'); wait(0.2); os.remove(p); wait(0.5)
# --- 配置写错
cfgp=os.path.join(HOME,'config.json'); good=open(cfgp).read()
open(cfgp,'w').write('{\n  "hotkey": \n}'); wait(0.6)
typed('z'); check('配置写错时显示错误', '配置文件有误' in text_of('.pk-banner'), text_of('.pk-banner'))
open(cfgp,'w').write(good); wait(0.6)
typed('zz'); check('修好后错误消失', not js('!!document.querySelector(".pk-banner")'))
# --- 扩展：不再预装示例（早期附带的 color-tool 和内置的「颜色转换」重复），用「新建扩展」按模板生成一个
check('不再预装 color-tool 示例', not os.path.exists(os.path.join(HOME,'plugins','color-tool')))
info=js('mygo.call("Extensions.Scaffold","e2e-sample","示例扩展")') or {}
check('新建扩展：按模板生成并加载', info.get('id')=='e2e-sample' and info.get('title')=='示例扩展' and os.path.exists(os.path.join(HOME,'plugins','e2e-sample','index.html')), info)
try:
    js('mygo.call("Extensions.Scaffold","e2e-sample","")'); dup=None
except RuntimeError as e:
    dup=str(e)
check('同名的扩展不会被覆盖', dup is not None and '已经有' in dup, dup)
typed('e2e-sample'); r=rows(); check('扩展可搜到', r[:1]==['示例扩展'], r[:3])
press('Enter'); wait(1.6)
check('扩展在 iframe 中打开', js('!!document.querySelector(".pk-frame")'))
shot('plugin')
store=os.path.join(HOME,'data','plugins','e2e-sample.json')
check('扩展脚本运行并通过 window.pocket 写入存储', os.path.exists(store) and '"text"' in open(store).read())
check('视图标题图标是扩展图标', js('document.querySelector(".pk-view-title .glyph")?.innerText')=='🧩')
press('Escape'); wait(0.2)
# --- 插件无法调用 Go
pr=js('''new Promise(res=>{const f=document.createElement("iframe");f.sandbox="allow-scripts";f.srcdoc=`<script>parent.postMessage(typeof window.mygo==="undefined"?"nomygo":"hasmygo:"+(typeof window.mygo.call),"*")<\\/script>`;const h=e=>{if(e.source===f.contentWindow){removeEventListener("message",h);f.remove();res(e.data)}};addEventListener("message",h);document.body.append(f);setTimeout(()=>res("timeout"),1500)})''')
print('    iframe 内的 mygo:', pr)
# --- 图片预览（用剪贴板里的图片条目，没有就跳过）
typed('cb '); 
idx=js('[...document.querySelectorAll(".pk-row-title")].findIndex(x=>x.innerText==="图片")')
if idx is not None and idx>=0:
    for _ in range(idx): press('ArrowDown')
    wait(0.5)
    ok=js('(()=>{const i=document.querySelector(".pk-preview-image img");return i&&i.complete&&i.naturalWidth>0})()')
    check('图片预览通过 pocketicon 协议加载', bool(ok))
    shot('image-preview')
typed('')


# ================= 功能页 =================
show()
# md5 + 内容：回车复制保留；Ctrl/⌘+回车 打开哈希面板并带上内容
typed('md5 hello'); r=rows()
check('md5 + 内容 的第一项是结果', r[:1]==['5d41402abc4b2a76b9719d911017c592'], r[:2])
press('Enter', metaKey=True); wait(0.6)
check('⌘+回车 打开哈希面板', js('!!document.querySelector(".pk-feature .fx-kv")'))
check('面板带上了输入', js('document.querySelector(".pk-feature textarea")?.value')=='hello')
vals=texts('.pk-feature .fx-kv-val'); check('面板里算出 MD5', '5d41402abc4b2a76b9719d911017c592' in vals, vals)
check('MD5 行被选中', 'MD5' in js('document.querySelector(".fx-kv.is-focus")?.innerText||""'))
shot('feature-hash')
press('Escape'); wait(0.3); check('Esc 从功能页返回搜索', not js('!!document.querySelector(".pk-feature")'))
# 只输入 md5：回车打开功能页
typed('md5'); r=rows(); check('只输入 md5 时第一项是哈希计算', r[:1]==['哈希计算'], r[:3])
press('Enter'); wait(0.5); check('回车打开哈希面板', js('!!document.querySelector(".pk-feature")'))
press('Escape'); wait(0.3)

# 各开发工具
def open_json():
    """打开 JSON 工具，等编辑器挂好。"""
    open_feature('json')
    return wait_for('!!document.querySelector(".jx-work:not([hidden]) .cm-content")')
def fill_json(value):
    js('(()=>{const v=document.querySelector(".jx-work:not([hidden]) .cm-content").cmTile.root.view;v.dispatch({changes:{from:0,to:v.state.doc.length,insert:%s}});return true})()'%json.dumps(value))
open_json(); fill_json('{"b":1,"a":[true,null]}')  # 第一次打开要加载编辑器，等它挂好再填
check('JSON 节点树', wait_for('document.querySelectorAll(".jx-row").length===2'))
click_text('.jx-modes button','格式化')
check('JSON 格式化', wait_for('document.querySelector(".jx-result")?.textContent.includes(\"\\\"a\\\": [\")'))
fill_json('{"a":1,}')
check('JSON 错误指出行列', wait_for('(document.querySelector(".jx-diag-wrap.is-open .jx-err-badge")?.textContent||"").includes("L1:7")'), js('document.querySelector(".jx-diag-wrap")?.innerText'))
click('.jx-err')
check('JSON 错误定位', js('document.querySelector(".jx-editor .cm-content").cmTile.root.view.state.selection.main.from')==6)
# 错误条展开动画的头一百来毫秒里按钮还没露出来：等它出现再点。
def diag_button(label): return wait_for('[...document.querySelectorAll(".jx-diag-wrap.is-open button")].some(b=>b.innerText.trim()===%s)' % json.dumps(label))
diag_button('移除尾逗号')
fixed=click_text('.jx-diagnostic button','移除尾逗号')
check('JSON 修复尾逗号',wait_for('document.querySelector(".jx-result")?.textContent.includes("1") && !document.querySelector(".jx-diag-wrap.is-open")'), (fixed, js('[...document.querySelectorAll(".jx-diagnostic button")].map(b=>b.innerText)'), js('document.querySelector(".jx-work:not([hidden]) .jx-editor .cm-content").cmTile.root.view.state.doc.toString()')))
def jsdoc(): return js('document.querySelector(".jx-work:not([hidden]) .jx-editor .cm-content").cmTile.root.view.state.doc.toString()')
fill_json('{"a": "hello, "b": 2}')
check('JSON 报错定位到真正缺引号的地方', wait_for('(document.querySelector(".jx-diag-wrap.is-open .jx-err-badge")?.textContent||"").includes("L1:13")') and '字符串缺少结束引号' in (js('document.querySelector(".jx-err-title")?.textContent') or ''), js('document.querySelector(".jx-diag-wrap")?.innerText'))
diag_button('补上引号'); click_text('.jx-diagnostic button','补上引号')
check('一键补上引号就合法了', wait_for('!document.querySelector(".jx-diag-wrap.is-open")') and jsdoc()=='{"a": "hello", "b": 2}', jsdoc())
fill_json("{\n  foo: 'bar'\n  baz: True,\n}")
wait_for('[...document.querySelectorAll(".jx-diag-wrap.is-open button")].some(b=>b.textContent.includes("修复全部"))')
js('[...document.querySelectorAll(".jx-diag-wrap.is-open button")].find(b=>b.textContent.includes("修复全部"))?.click();1')
check('修复全部：JS 风格的对象一次修好', wait_for('!document.querySelector(".jx-diag-wrap.is-open")', 6) and json.loads(jsdoc() or 'null')=={"foo":"bar","baz":True}, jsdoc())
shot('feature-json'); press('Escape'); wait(0.2)
open_feature('b64'); fill('.pk-feature textarea', '你好'); wait(0.2)
check('Base64 编码中文', js('document.querySelector(".pk-feature .fx-out-text")?.innerText')=='5L2g5aW9')
press('Escape'); wait(0.2)
open_feature('ts'); fill('.pk-feature input', '1700000000'); wait(0.3)
vals=texts('.pk-feature .fx-kv-val'); check('时间戳转换', any(v.startswith('2023-11-1') for v in vals), vals[:3])
shot('feature-timestamp'); press('Escape'); wait(0.2)
open_feature('regex'); fill('.pk-feature .fx-regex-bar input', r'\d+'); fill('.pk-feature textarea', 'a1 b22 c333'); wait(0.3)
check('正则高亮匹配', js('document.querySelectorAll(".fx-mark").length')==3)
check('没开全局匹配 g 时只标出第一处，和替换一致', click_text('.pk-feature .fx-regex-bar button', 'g') and wait_for('document.querySelectorAll(".fx-mark").length===1') and '第一处' in text_of('.pk-feature .fx-out-bar'), text_of('.pk-feature .fx-out-bar'))
click_text('.pk-feature .fx-regex-bar button', 'g'); click_text('.pk-feature .fx-regex-bar button', 'u')
fill('.pk-feature .fx-regex-bar input', '(?:)'); fill('.pk-feature textarea', 'a😀b'); wait(0.3)
check('开了 u 时空匹配按整个字符前进，不把表情劈开', js('document.querySelectorAll(".fx-mark").length')==4 and '😀' in text_of('.pk-feature .fx-out-text'), (js('document.querySelectorAll(".fx-mark").length'), text_of('.pk-feature .fx-out-text')))
fill('.pk-feature .fx-regex-bar input', '.'); fill('.pk-feature textarea', 'x'*600); wait(0.3)
check('超过 500 处时说至少 500 处', '至少 500' in text_of('.pk-feature .fx-out-bar'), text_of('.pk-feature .fx-out-bar'))
press('Escape'); wait(0.2)
open_feature('jwt'); fill('.pk-feature textarea', 'eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjMiLCJleHAiOjEwMDAwMDAwMDB9.x'); wait(0.3)
check('JWT 解码并提示已过期', '已过期' in js('document.querySelector(".fx-jwt")?.innerText||""'))
press('Escape'); wait(0.2)
open_feature('uuid'); wait(0.2)
vals=texts('.pk-feature .fx-kv-val'); check('批量生成 UUID', len(vals)==5 and all(len(v)==36 for v in vals), vals[:1])
press('Escape'); wait(0.2)
open_feature('hsl'); fill('.pk-feature input:not([type=color]):not([type=range]):not([type=number])', 'rgb(255, 0, 0)'); wait(0.3)
check('颜色转换', '#ff0000' in texts('.pk-feature .fx-kv-val'), (texts('.pk-feature .fx-kv-val'), rows()[:2] if js('!!document.querySelector(".pk-input")') else text_of('.pk-view-title')))
shot('feature-color'); press('Escape'); wait(0.2)
open_feature('urlp'); fill('.pk-feature input', 'https://a.com/p?q=%E5%8F%A3%E8%A2%8B&n=2'); wait(0.3)
check('URL 解析查询参数', '口袋' in texts('.pk-feature .fx-kv-val'))
press('Escape'); wait(0.2)
open_feature('text'); fill('.pk-feature textarea', 'hello world'); wait(0.2)
js('[...document.querySelectorAll(".fx-chip")].find(b=>b.innerText==="camelCase").click();1'); wait(0.2)
tv=lambda: js('[...document.querySelectorAll(".pk-feature textarea")].map(t=>t.value)')
check('文本处理：原文不动，结果在右边', tv()==['hello world','helloWorld'], tv())
js('document.querySelector(".fx-text-step").click();1'); fill('.pk-feature textarea', '头发 发财 皇后 后面'); wait(0.2)
js('[...document.querySelectorAll(".fx-chip")].find(b=>b.innerText==="简 → 繁").click();1')
check('文本处理：简转繁按词区分', wait_for('document.querySelectorAll(".pk-feature textarea")[1].value==="頭髮 發財 皇后 後面"'), tv())
press('Escape'); wait(0.2)

# Hosts 切换：测试构建用的是测试目录里的假 hosts 文件和假授权框，不碰系统的
open_feature('hosts', 0.9)
check('Hosts 切换：显示文件里原有的内容', 'old.example.com' in (js('document.querySelector(".hs-code textarea")?.value') or ''))
js('[...document.querySelectorAll(".hs-start button")].at(-1).click();1'); wait(0.6)
fill('.hs-code textarea', '10.0.0.1 api.example.com'); wait(1.0)
js('document.querySelector(".hs-item [aria-label=\'启用 开发\']").click();1'); wait(0.4)
hs=lambda: js('document.querySelector(".hs-bar")?.innerText||""')
check('Hosts 切换：勾选后等着应用', '还没写入' in hs(), hs())
js('document.querySelector(".hs-bar .ui-btn").click();1'); wait(0.6)
check('Hosts 切换：应用后生效，原有内容还在', '已生效：开发' in hs() and js('mygo.call("Hosts.Preview").then(p=>p.current.includes("10.0.0.1 api.example.com")&&p.current.includes("old.example.com"))'), hs())
shot('feature-hosts'); press('Escape'); wait(0.2)

# 翻译：没有配置密钥时，提示去设置（翻译接口本身由 Go 单元测试覆盖）
open_feature('fy hello world', 1.2)
check('fy + 内容 进入翻译并带上原文', js('document.querySelector(".fx-translate-src")?.value')=='hello world')
err=js('document.querySelector(".fx-translate-error")?.innerText||""')
check('未配置时提示去设置', '设置' in err, err[:60])
shot('feature-translate'); press('Escape'); wait(0.2)

# 文字识别：用主窗口的截图当测试图片，走系统离线识别
cap=call('capture',{'window':panel_id()}); img=os.path.abspath('shots/ocr-input.png'); open(img,'wb').write(base64.b64decode(cap['png']))
res=js('mygo.call("OCR.Recognize",%s).then(r=>r.text)' % json.dumps(img))
check('系统离线识别出界面上的文字', bool(res) and ('Esc' in res or '返回' in res or '搜索' in res or 'Pocket' in res), (res or '')[:80])
open_feature('tpsb'); check('图片识别页面', js('!!document.querySelector(".fx-ocr-actions")')); shot('feature-ocr'); press('Escape'); wait(0.2)

# 摸鱼阅读：导入 GBK 编码的 txt，读章节，翻章
book=os.path.abspath('测试小说.txt')
open(book,'wb').write(('第一章 开端\n' + '这是第一章的内容。\n'*40 + '第二章 继续\n' + '这是第二章的内容。\n'*40).encode('gbk'))
r=js('mygo.call("Library.ImportPaths",[%s]).then(b=>b.map(x=>x.title+"/"+x.chapters).join(","))' % json.dumps(book))
check('导入 GBK 小说', r=='测试小说/2', r)
typed('my'); first=rows()[:2]; press('Enter')
for _ in range(30):
    if js('!!document.querySelector(".rd-book")'): break
    wait(0.1)
check('书库列出这本书', '测试小说' in (js('document.querySelector(".rd-books")?.innerText||""') or ''), (first, text_of('.pk-view-title'), (js('document.querySelector(".pk-body")?.innerText||""') or '')[:80]))
js('document.querySelector(".rd-book").click();1'); wait(0.8)
check('打开后显示第一章', js('document.querySelector(".rd-content h2")?.innerText')=='第一章 开端')
shot('feature-reader')
press(']', code='BracketRight', metaKey=True); wait(0.6)
check('⌘] 翻到下一章', js('document.querySelector(".rd-content h2")?.innerText')=='第二章 继续')
press('Escape'); wait(0.2)
r=js('mygo.call("Library.Books").then(b=>b[0].chapter)'); check('记住阅读进度', r==1, r)

# ================= 分离成独立窗口 =================
before=len(windows())
open_json(); fill_json('[1,2]'); wait(0.2)
press('d', metaKey=True); wait(1.4)
w=window_by('feature.html'); check('⌘D 分离成独立窗口', w is not None and len(windows())==before+1)
check('分离后主窗口收起', not visible())
if w:
    wait(0.4)
    check('独立窗口里是 JSON 工具', (js('document.querySelector(".dt-title")?.innerText', w['id']) or '').strip()=='JSON 工具')
    check('分离时带上已经输入的内容', js('document.querySelector(".jx-work:not([hidden]) .jx-editor .cm-content")?.cmTile.root.view.state.doc.toString()', w['id'])=='[1,2]')
    check('独立窗口里功能可用', js('!!document.querySelector(".fx-page")', w['id']))
    shot('detached-json', w['id'])
    show(); typed('JSON'); r=rows()
    check('搜索里能切换到已分离的窗口', 'JSON 工具' in r and js('[...document.querySelectorAll(".pk-row-subtitle")].some(e=>e.innerText.includes("切换到"))'), r[:4])
    open_feature('json'); wait(0.6)
    check('再次打开同一个功能时切过去，不重复开窗', len(windows())==before+1)
    lst=js('mygo.call("Windows.List").then(l=>l.map(x=>x.title))', panel_id()); check('窗口列表', 'JSON 工具' in (lst or []), lst)
    js('setTimeout(()=>mygo.call("Windows.Control","close",0),30);1', w['id']); wait(0.8)
    check('关闭独立窗口', window_by('feature.html') is None)

# ⌘D 不管焦点在哪都能用：页面空白处、编辑器里（编辑器自己也占着 ⌘D）、输入法开着（e.key 是 Process）
def cmd_d(target_js, key='d'):
    return js('(()=>{const t=%s;const e=new KeyboardEvent("keydown",{key:%s,code:"KeyD",metaKey:true,bubbles:true,cancelable:true});t.dispatchEvent(e);return e.defaultPrevented})()' % (target_js, json.dumps(key)))
for label, target, key in [
    ('焦点落在页面空白处', '(document.activeElement&&document.activeElement.blur(),document.body)', 'd'),
    ('焦点在 JSON 编辑器里', 'document.querySelector(".jx-editor .cm-content")', 'd'),
    ('输入法开着', 'document.querySelector(".jx-editor .cm-content")', 'Process'),
]:
    show(); open_json(); fill_json('{"k":1}'); wait(0.3)
    before=len(windows())
    taken=cmd_d(target, key); wait(1.4)
    w=window_by('feature.html')
    check('⌘D 分离（%s）' % label, taken is True and w is not None and len(windows())==before+1, (taken, len(windows()), before))
    if w:
        js('setTimeout(()=>mygo.call("Windows.Control","close",0),30);1', w['id'])
        # 等窗口真的关掉：不然下一轮搜 json 会变成“切换到已分离的窗口”。
        for _ in range(25):
            if window_by('feature.html') is None: break
            wait(0.2)

# 摸鱼小窗 + 老板键
show()
js('mygo.call("Windows.Detach",{feature:"reader",mode:"stealth",title:"摸鱼阅读",icon:"svg:book-open"})', panel_id()); wait(1.6)
sw=window_by('m=stealth'); check('打开摸鱼小窗', sw is not None)
if sw:
    check('小窗显示正文', '这是第二章' in (js('document.querySelector(".rd-stealth-text")?.innerText||""', sw['id']) or ''))
    shot('stealth', sw['id'])
    js('mygo.call("Library.ToggleBoss")', panel_id()); wait(0.6)
    check('老板键隐藏阅读窗口', not [x for x in windows() if x['id']==sw['id']][0]['visible'])
    js('mygo.call("Library.ToggleBoss")', panel_id()); wait(0.6)
    check('再按一次显示回来', [x for x in windows() if x['id']==sw['id']][0]['visible'])
    js('setTimeout(()=>mygo.call("Windows.Control","close",0),30);1', sw['id']); wait(0.6)

# ================= 拖动和位置 =================
show(); typed('')
region=lambda sel: (js('getComputedStyle(document.querySelector(%s)).getPropertyValue("--app-region").trim()' % json.dumps(sel)) or '')
check('标题栏和底栏是拖动区域', region('.pk-header')=='drag' and region('.pk-footer')=='drag', (region('.pk-header'), region('.pk-footer')))
pos0=js('mygo.call("E2E.PanelPosition")')
# 在输入框的空白处按住拖动（合成的鼠标事件，不动真实的鼠标）
js('''(()=>{const i=document.querySelector(".pk-input");const r=i.getBoundingClientRect();
 i.dispatchEvent(new MouseEvent("mousedown",{button:0,bubbles:true,clientX:r.right-30,clientY:r.top+10,screenX:500,screenY:300}));
 window.dispatchEvent(new MouseEvent("mousemove",{screenX:540,screenY:325}));return 1})()'''); wait(0.5)
js('window.dispatchEvent(new MouseEvent("mouseup",{}));1'); wait(0.3)
pos1=js('mygo.call("E2E.PanelPosition")')
check('拖动输入框空白处能移动窗口', pos1==[pos0[0]+40, pos0[1]+25], (pos0,pos1))
js('mygo.call("Launcher.Hide")'); wait(0.6); show()
check('再次唤出时回到拖动后的位置', js('mygo.call("E2E.PanelPosition")')==pos1, pos1)
open_feature('json'); check('功能页里标题栏也能拖动', region('.pk-header')=='drag' and region('.pk-view-title')=='drag'); press('Escape'); wait(0.2)
js('mygo.call("Settings.ResetPanelPosition")'); wait(0.3)
js('mygo.call("Launcher.Hide")'); wait(0.4); show()
check('复位后回到居中', js('mygo.call("E2E.PanelPosition")')==pos0, (pos0, js('mygo.call("E2E.PanelPosition")')))

# ================= 带入选中的文字、文字块 =================
chip=lambda: (js('document.querySelector(".pk-chip")?.innerText||""') or '').strip()
js('mygo.call("E2E.Summon","report-final.pdf")'); wait(0.9)
check('选中的文字变成搜索框里的一个块', chip()=='report-final.pdf' and js('document.querySelector(".pk-input").value')=='', chip())
r=rows(); check('块后面没输入时，列出能处理它的功能', '翻译' in r and '文本处理' in r and any('搜索' in x for x in r), r[:8])
check('底栏说明带入了什么', '选中的文字' in text_of('.pk-footer-left'), text_of('.pk-footer-left'))
shot('payload-text')
typed('wbcl'); r=rows(); check('块后面输入功能名（拼音首字母）', r[:1]==['文本处理'], r[:3])
press('Enter'); wait(0.6)
check('进入功能后，带入的文字自动填进去', js('document.querySelector(".pk-feature textarea")?.value')=='report-final.pdf')
press('Escape'); wait(0.3); check('返回后块还在', chip()=='report-final.pdf')
sel=js('(()=>{const i=document.querySelector(".pk-input");return [i.value,i.selectionStart,i.selectionEnd,document.activeElement===i]})()')
check('返回后块后面输入的功能名是全选的，直接打字就换掉', sel==['wbcl',0,4,True], sel)
typed('md5'); r=rows(); check('块后面输入 md5：直接算出结果，其次是哈希面板', len(r)>=2 and len(r[0])==32 and r[1]=='哈希计算', r[:3])
# 默认开着的只有搜索引擎（GitHub 这些要在设置里打开），用百度试。
typed('bd'); r=rows(); check('块后面输入搜索引擎关键词', any('百度' in x and 'report-final.pdf' in x for x in r), r[:3])
typed(''); wait(0.3); press('Backspace'); wait(0.5)
check('退格把块变回可以编辑的文字', chip()=='' and js('document.querySelector(".pk-input").value')=='report-final.pdf', (chip(), js('document.querySelector(".pk-input").value')))
# 带入的文字照常参与识别：是应用名时能直接找到应用
js('mygo.call("E2E.Summon","Calculator")'); wait(1.0)
r=rows(); check('带入的文字照常匹配应用', r[0] in ('Calculator','计算器') and '翻译' in r, r[:6])
# 多行长文字：不去匹配应用和文件
js('mygo.call("E2E.Summon","第一行文字\\n第二行文字")'); wait(0.9)
r=rows(); check('多行文字只给功能和网页搜索', r[0]=='翻译' and chip().startswith('第一行文字 第二行文字'), (chip(), r[:4]))

# ================= 粘贴 =================
def paste(text=None):
    js('''(()=>{const dt=new DataTransfer();%s;const i=document.querySelector(".pk-input");
      const ev=new ClipboardEvent("paste",{clipboardData:dt,bubbles:true,cancelable:true});i.dispatchEvent(ev);return ev.defaultPrevented})()''' % ('dt.setData("text/plain",%s)' % json.dumps(text) if text else '1'))
    wait(0.7)
show(); typed('')
js('mygo.call("Launcher.CopyText","粘贴进来的文字")'); wait(0.2); paste('粘贴进来的文字')
check('输入框空着时粘贴文字，变成块', chip()=='粘贴进来的文字', chip())
press('Backspace'); wait(0.4); check('退格后可以继续编辑', js('document.querySelector(".pk-input").value')=='粘贴进来的文字')
paste('粘贴进来的文字'); check('已经有输入时，粘贴照常进文字里（不变成块）', chip()=='', chip())
# 图片
show(); typed('')
js('mygo.call("E2E.CopyImage",%s)' % json.dumps(os.path.abspath('shots/feature-hash.png'))); wait(0.4); paste()
check('粘贴图片变成带缩略图的块', js('!!document.querySelector(".pk-chip.is-image img")') and chip()=='图片', chip())
r=rows(); check('图片的操作', r[0]=='识别图片里的文字' and '识别文字并复制' in r and '保存图片到文件…' in r and any(x.startswith('以图搜图') for x in r), r)
check('图片操作带预览', js('!!document.querySelector(".pk-preview-image img")'))
shot('payload-image')
typed('sbfz'); r=rows(); check('块后面输入功能名过滤图片操作', r[:1]==['识别文字并复制'], r[:3])
press('Enter')
tip=''
for _ in range(30):
    tip=text_of('.pk-footer-left')
    if '已复制识别结果' in tip: break
    wait(0.1)
check('识别后给出提示', '已复制识别结果' in tip, tip)
denied=js('mygo.call("Launcher.PluginCall","e2e-sample","","readClipboard",[]).then(()=>"",e=>e?.message||String(e))') or ''
check('未声明 clipboard 权限的扩展禁止读取剪贴板', '权限' in denied, denied)
clip=js('mygo.call("E2E.ReadClipboard")') or ''
check('识别并复制：结果进了剪贴板', '哈希计算' in clip and 'SHA-256' in clip, clip[:80])
typed(''); wait(0.3); press('Enter'); wait(2.5)
got=js('document.querySelector(".fx-ocr-text")?.value||""') or ''
check('图片块 → 识别页，直接出结果', 'SHA-256' in got and 'hello' in got, got[:120])
shot('payload-ocr')
press('Escape'); wait(0.3); press('Backspace'); wait(0.3); check('退格移除图片块', chip()=='')

# ================= 截图识别的后续流程 =================
img=os.path.abspath('shots/feature-hash.png')
js('mygo.call("Launcher.Hide")'); wait(0.4)
js('mygo.call("E2E.ShowOCR",{image:%s})' % json.dumps(img)); wait(2.5)
check('截图命令结束后：主窗口回来并进入识别页', visible() and js('!!document.querySelector(".fx-ocr")'))
check('截到的图自动识别', 'MD5' in (js('document.querySelector(".fx-ocr-text")?.value||""') or ''))
js('mygo.call("E2E.Resume")'); wait(0.8)
check('页面里点截图：窗口收起再回来，识别页还在', visible() and js('!!document.querySelector(".fx-ocr")') and 'MD5' in (js('document.querySelector(".fx-ocr-text")?.value||""') or ''))
js('mygo.call("Launcher.Hide")'); wait(0.4)
js('mygo.call("E2E.ShowOCR",{error:"截图失败：测试用的错误"})'); wait(1.0)
check('截图失败时把原因显示出来', '测试用的错误' in (js('document.querySelector(".pk-feature")?.innerText||""') or ''))
press('Escape'); wait(0.3)

# ================= 功能快捷键带入选中的文字 =================
js('mygo.call("Launcher.Hide")'); wait(0.4)
js('mygo.call("E2E.SetSelection","selected words")'); js('mygo.call("E2E.Hotkey","features:translate")'); wait(1.4)
check('按翻译的快捷键：选中的文字直接填进翻译框', visible() and js('document.querySelector(".fx-translate-src")?.value')=='selected words', js('document.querySelector(".fx-translate-src")?.value'))
press('Escape'); wait(0.3)
js('mygo.call("E2E.SetSelection","")')
ax=js('mygo.call("E2E.Selection")'); print('    辅助功能读取（只读，结果取决于当前前台应用和授权）:', {k:(v if k!='text' else len(v)) for k,v in (ax or {}).items()})

# ================= 第四轮：右键菜单、排序、新页面、预览、发音 =================
# --- 右键菜单：弹系统的菜单（可以伸到窗口外面），主窗口的大小不变
js('mygo.call("E2E.Resume")'); wait(0.3); show(); typed(''); wait(0.4)
tiles=texts('.pk-tile-title')
rclick=lambda sel,i=0: js('(()=>{const t=document.querySelectorAll(%s)[%d];const r=t.getBoundingClientRect();t.dispatchEvent(new MouseEvent("contextmenu",{bubbles:true,cancelable:true,button:2,clientX:r.left+20,clientY:r.top+20}));return 1})()' % (json.dumps(sel), i))
menu=lambda: js('mygo.call("E2E.LastMenu")') or []
if len(tiles)>=3:
    size0=js('[innerWidth,innerHeight]')
    js('mygo.call("E2E.PickMenu","")'); rclick('.pk-tile',1); wait(0.4)
    m=menu()
    check('右键首页的图标：弹出它的系统菜单，第一项是回车', len(m)>=2 and m[0].get('shortcut')=='enter' and m[1].get('shortcut')=='mod+enter', m)
    check('右键的那一项被选中，窗口大小没变，也没有画在页面里的菜单', text_of('.pk-tile.is-selected .pk-tile-title')==tiles[1] and js('[innerWidth,innerHeight]')==size0 and js('!document.querySelector(".pk-actions, .pk-ctx")'), (text_of('.pk-tile.is-selected .pk-tile-title'), size0, js('[innerWidth,innerHeight]')))
    check('什么都没选，主窗口还在', visible())
else:
    check('首页有足够的图标来测右键菜单', False, tiles)
typed('json'); wait(1.5); size0=js('[innerWidth,innerHeight]') # 文件搜索的结果晚一点才到齐
js('mygo.call("E2E.PickMenu","")'); rclick('.pk-row'); wait(0.4); m=menu()
check('右键搜索结果：窗口大小没变', m and js('[innerWidth,innerHeight]')==size0, (m, size0, js('[innerWidth,innerHeight]')))
js('mygo.call("E2E.PickMenu",%s)' % json.dumps(m[0]['label'] if m else '')); rclick('.pk-row'); wait(0.8)
check('在菜单里选第一项：和回车一样打开', js('!!document.querySelector(".pk-feature")'), m[:1])
press('Escape'); wait(0.3); typed('')

# --- 首页固定的图标可以拖动排序（合成的鼠标事件，不动真实的鼠标）
def pin_first(q, w=0.6):
    typed(q); wait(w); press('p', metaKey=True, shiftKey=True); wait(0.4)
pinned_tiles=lambda: js('[...document.querySelectorAll(".pk-tile")].filter(t=>t.querySelector(".pk-tile-pin")).map(t=>t.querySelector(".pk-tile-title").innerText)') or []
all_tiles=lambda: texts('.pk-tile-title')
def drag_begin(i, j):
    """按住第 i 个图标拖到第 j 个上面，先不松手。返回是否进入了拖动状态。"""
    return js('''(async()=>{const ts=[...document.querySelectorAll(".pk-tile")];const a=ts[%d].getBoundingClientRect(),b=ts[%d].getBoundingClientRect();
const ev=(t,type,x,y)=>t.dispatchEvent(new MouseEvent(type,{bubbles:true,cancelable:true,button:0,clientX:x,clientY:y}));
const x0=a.left+a.width/2,y0=a.top+a.height/2,x1=b.left+b.width/2,y1=b.top+b.height/2;window.__drop=[x1,y1];
ev(ts[%d],"mousedown",x0,y0);
for(let k=1;k<=8;k++){const x=x0+(x1-x0)*k/8,y=y0+(y1-y0)*k/8;ev(document.elementFromPoint(x,y)||document.body,"mousemove",x,y);await new Promise(r=>setTimeout(r,20));}
return !!document.querySelector(".pk-home.is-dragging")})()''' % (i, j, i))
def drag_end(click=True):
    js('''(async()=>{const [x,y]=window.__drop;const t=document.elementFromPoint(x,y)||document.body;
const ev=(type)=>t.dispatchEvent(new MouseEvent(type,{bubbles:true,cancelable:true,button:0,clientX:x,clientY:y}));
ev("mouseup");if(%s)ev("click");await new Promise(r=>setTimeout(r,350));return 1})()''' % ('true' if click else 'false'))
typed(''); wait(0.3)
before_pins=pinned_tiles()
pin_first('uuid'); pin_first('json', 1.5); typed(''); wait(0.4)
pins=pinned_tiles(); size0=js('[innerWidth,innerHeight]')
check('固定了三个图标，排在首页最前面', len(pins)==3 and all_tiles()[:3]==pins and js('document.querySelectorAll(".pk-tile.is-movable").length')==3, (pins, all_tiles()[:5]))
if len(pins)==3:
    lifted=drag_begin(2, 0); wait(0.2); shot('home-drag')
    check('拖动中：拿起来的图标浮在上面，别的让开位置', lifted and text_of('.pk-tile.is-dragged .pk-tile-title')==pins[2] and pinned_tiles()==[pins[2],pins[0],pins[1]], (lifted, pinned_tiles()))
    drag_end()
    want=[pins[2],pins[0],pins[1]]
    check('松手后换好位置，选中拖的那个，没有打开它', pinned_tiles()==want and text_of('.pk-tile.is-selected .pk-tile-title')==pins[2] and js('!document.querySelector(".pk-feature")') and visible(), (pinned_tiles(), text_of('.pk-tile.is-selected .pk-tile-title')))
    check('拖动时窗口大小不变', js('[innerWidth,innerHeight]')==size0, (size0, js('[innerWidth,innerHeight]')))
    typed('a'); wait(0.3); typed(''); wait(0.4)
    check('重新打开首页还是新的顺序', pinned_tiles()==want, pinned_tiles())
    wait(1.0); saved=[p['title'] for p in json.load(open(os.path.join(HOME,'data','usage.json'))).get('pins',[])]
    check('顺序存进了使用记录', [t for t in saved if t in want]==want, saved)
    # Esc 取消
    drag_begin(0, 2); js('(()=>{const t=document.activeElement&&document.activeElement!==document.body?document.activeElement:document.querySelector(".pk-panel");t.dispatchEvent(new KeyboardEvent("keydown",{key:"Escape",code:"Escape",bubbles:true,cancelable:true}));return 1})()')
    check('拖动时按 Esc 取消，主窗口不收起', pinned_tiles()==want and visible() and js('!document.querySelector(".pk-home.is-dragging")'), (pinned_tiles(), visible()))
    drag_end(); check('取消后再松手，也不会打开图标', pinned_tiles()==want and js('!document.querySelector(".pk-feature")'), (pinned_tiles(), text_of('.pk-view-title')))
    # 没固定的拖不动
    order=all_tiles()
    if len(order)>4:
        moved=drag_begin(4, 0); drag_end(click=False)
        check('没固定的图标拖不动', not moved and all_tiles()==order, (moved, all_tiles()[:6]))
        # 拖到常用的上面：放到最后一个固定的位置
        drag_begin(0, len(order)-1); drag_end()
        check('拖到常用的图标上面：放在固定的最后', pinned_tiles()==[pins[0],pins[1],pins[2]] and all_tiles()[3:]==order[3:], (pinned_tiles(), all_tiles()[:6]))
pin_first('uuid'); pin_first('json', 1.5); typed(''); wait(0.4)
check('取消固定后恢复原样', pinned_tiles()==before_pins, (before_pins, pinned_tiles()))

# --- 排序和中文应用名
if os.path.exists('/Applications/WeChat.app'):
    typed('weixin'); wait(0.5); r=rows(); check('weixin 第一个是微信', r[:1] in (['微信'],['WeChat']), r[:4])
    typed('微信'); wait(0.5); r=rows(); check('中文名找微信', r[:1] in (['微信'],['WeChat']), r[:4])
typed('时钟'); wait(0.5); r=rows(); check('中文名找系统应用（时钟）', r[:1] in (['时钟'],['Clock']), r[:4])
typed('shizhong'); wait(0.5); r=rows(); check('拼音找时钟', r[:1] in (['时钟'],['Clock']), r[:4])
typed('clock'); wait(0.5); r=rows(); check('英文名找时钟', r[:1] in (['时钟'],['Clock']), r[:4])
typed('备忘录'); wait(0.5); r=rows(); check('中文名找备忘录', r[:1] in (['备忘录'],['Notes']), r[:4])
typed('jsq'); wait(0.5); r=rows(); check('jsq 找到计算器', '计算器' in r[:2], r[:4])

# --- 颜色：透明度
COLOR_IN='.pk-feature input:not([type=color]):not([type=range]):not([type=number])'
open_feature('hsl'); fill(COLOR_IN, '#2f6bff80'); wait(0.3)
vals=texts('.pk-feature .fx-kv-val')
check('颜色：8 位 HEX 带透明度', '#2f6bff80' in vals and 'rgba(47, 107, 255, 0.502)' in vals and '#802F6BFF' in vals, vals)
fill(COLOR_IN, 'rgb(255 0 0 / 50%)'); wait(0.3)
vals=texts('.pk-feature .fx-kv-val')
check('颜色：新写法的透明度，并给出叠在白底上的颜色', '#ff000080' in vals and 'hsla(0, 100%, 50%, 0.5)' in vals and '#ff8080' in vals, vals)
fill(COLOR_IN, '#00ff00'); wait(0.3)
vals=texts('.pk-feature .fx-kv-val'); check('颜色：没写透明度时保留滑块上的值', '#00ff0080' in vals, vals)
shot('feature-color-alpha'); press('Escape'); wait(0.2)

# --- 计算器
typed('2*21'); r=rows(); check('算式结果', r[:1]==['42'], r)
press('Enter'); wait(0.4); show()
h=js('mygo.call("Calc.History")') or []
check('搜索框里回车复制的结果记进历史', any(x['expr']=='2*21' and x['result']=='42' for x in h), h[:2])
typed('3+4'); press('Enter', metaKey=True); wait(0.7)
check('Ctrl/⌘+回车带着算式打开计算器页', js('(document.querySelector(".fx-calc-input")||{}).value')=='3+4', js('(document.querySelector(".fx-calc-input")||{}).value'))
fill('.fx-calc-input', 'a = 5\na * 3  # 注释\n\n10 km to mi\nsum'); wait(0.5)
vals=[v.replace('\n',' ') for v in texts('.fx-calc-result')]
check('多行计算、变量和合计', len(vals)==5 and vals[0].endswith('5') and vals[1]=='15' and vals[2]=='' and vals[3]=='6.2137119224 mi' and vals[4]=='20', vals)
n0=len(texts('.fx-calc-entry'))
check('计算器页显示历史', n0>=1 and any('2*21' in t for t in texts('.fx-calc-expr')), texts('.fx-calc-expr'))
shot('feature-calc')
click('.fx-calc-entry .ui-btn[title="删除这条"]'); wait(0.4)
check('历史可以删除', len(texts('.fx-calc-entry'))==n0-1, (n0, len(texts('.fx-calc-entry'))))
check('历史保存在文件里', os.path.exists(os.path.join(HOME,'data','calc-history.json')))
press('Escape'); wait(0.2)
open_feature('calc'); check('输入 calc 打开计算器页', js('!!document.querySelector(".fx-calc")')); press('Escape'); wait(0.2)

# --- 剪贴板页
typed('剪贴板'); r=rows(); check('剪贴板历史只有一条入口', r.count('剪贴板历史')==1 and r[0]=='剪贴板历史', r[:4])
press('Enter'); wait(0.7)
check('回车打开剪贴板页面', js('!!document.querySelector(".cb")') and len(texts('.cb-card'))>0, texts('.cb-body')[:3])
fill('.cb .fx-search-input', '42'); wait(0.5)
check('剪贴板页里搜索', '42' in texts('.cb-body'), texts('.cb-body')[:4])
shot('feature-clipboard'); press('Escape'); wait(0.2)

# --- Windows 工具（测试构建里在 macOS 上也显示）
open_feature('wintools'); check('Windows 工具页', js('!!document.querySelector(".fx-wintools")'))
n_all=len(texts('.fx-tool'))
fill('.fx-wintools .fx-search-input', 'services'); wait(0.4)
check('按原名搜索', texts('.fx-tool-title code')[:1]==['services.msc'] and n_all>60, texts('.fx-tool-title code')[:3])
fill('.fx-wintools .fx-search-input', '环境变量'); wait(0.4)
check('按说明搜索', texts('.fx-tool-title b')[:1]==['环境变量'], texts('.fx-tool-title b')[:3])
check('环境变量标着「管理员」，两个打开按钮：管理员身份（默认）和普通身份', js('(()=>{const r=document.querySelector(".fx-tool");return r.querySelector(".fx-tool-admin")?.innerText.trim()==="管理员"&&[...r.querySelectorAll(".ui-btn")].map(b=>b.getAttribute("title")||b.getAttribute("data-tip")).join("|")==="复制名称|以普通身份打开（Shift+回车）|以管理员身份打开"})()'))
fill('.fx-wintools .fx-search-input', 'cpgl'); wait(0.4)
check('拼音首字母搜索（磁盘管理）', '磁盘管理' in texts('.fx-tool-title b')[:2], texts('.fx-tool-title b')[:3])
shot('feature-wintools'); press('Escape'); wait(0.2)
typed('compmgmt'); wait(0.4); r=rows(); check('搜索框里直接搜到 Windows 工具', '计算机管理' in r[:3], r[:4])

# --- 文件预览和属性（搜索框）
doc=os.path.join(HOME,'预览测试.md'); open(doc,'w').write('# 预览标题\n\n正文第一段\n')
binf=os.path.join(HOME,'数据.bin'); open(binf,'wb').write(bytes(range(256))*4)
import wave, struct, math
wav=os.path.join(HOME,'提示音.wav')
with wave.open(wav,'wb') as wf:
    wf.setnchannels(1); wf.setsampwidth(2); wf.setframerate(8000)
    wf.writeframes(b''.join(struct.pack('<h', int(8000*math.sin(i/8000*2*math.pi*440))) for i in range(8000)))
typed(HOME+'/预览'); wait(0.9)
check('选中 Markdown 文件：渲染预览', '预览标题' in text_of('.pk-preview .fp-doc'), text_of('.pk-preview')[:80])
attrs=texts('.pk-preview .fp-attrs dt'); check('属性区列出名称、类型、大小、时间', all(k in attrs for k in ['名称','类型','大小','位置','修改时间','编码']), attrs)
check('底栏有预览和属性的开关', texts('.pk-panes button')==['预览','属性'], texts('.pk-panes button'))
js('document.querySelectorAll(".pk-panes button")[1].click();1'); wait(0.6)
check('关掉属性区', js('!document.querySelector(".pk-preview .fp-attrs")') and js('!!document.querySelector(".pk-preview .fp-doc")'))
js('document.querySelectorAll(".pk-panes button")[0].click();1'); wait(0.6)
check('预览和属性都关掉后右侧收起', js('!document.querySelector(".pk-preview")'))
js('document.querySelectorAll(".pk-panes button")[0].click();1'); wait(0.5); js('document.querySelectorAll(".pk-panes button")[1].click();1'); wait(0.6)
check('开关可以再打开', js('!!document.querySelector(".pk-preview .fp-attrs")') and js('!!document.querySelector(".pk-preview .fp-doc")'))
typed(HOME+'/数据'); wait(0.9)
check('没法预览的文件：不留空白，图标加属性铺满', js('!!document.querySelector(".pk-preview .fp.is-bare .fp-card")') and len(texts('.pk-preview .fp-attrs dt'))>=5, text_of('.pk-preview')[:120])
shot('preview-bare')
typed(HOME+'/提示音'); wait(0.6)
ok=wait_for('(()=>{const a=document.querySelector(".pk-preview audio");return !!(a&&a.readyState>=1&&a.duration>0.5)})()', 5)
check('音频文件可以直接播放（读出了时长）', ok, js('(()=>{const a=document.querySelector(".pk-preview audio");return a?[a.readyState,a.error&&a.error.code,a.src.slice(0,40)]:null})()'))
check('时长写进了属性', '时长' in texts('.pk-preview .fp-attrs dt'), texts('.pk-preview .fp-attrs dt'))
mov='/System/Library/CoreServices/NotificationCenter.app/Contents/Resources/mac_widgets-edu_small.mov'
if os.path.exists(mov):
    typed(mov); wait(0.8)
    ok=wait_for('(()=>{const v=document.querySelector(".pk-preview video");return !!(v&&v.readyState>=1&&v.videoWidth>0)})()', 6)
    check('视频文件可以直接播放（读出了分辨率）', ok, js('(()=>{const v=document.querySelector(".pk-preview video");return v?[v.readyState,v.error&&v.error.code]:null})()'))
    shot('preview-video')
d=js('mygo.call("Finder.Detail",%s)' % json.dumps(os.path.join(HOME,'commands'))) or {}
check('文件夹：列出内容', d.get('kind')=='folder' and d.get('total',0)>=1, d.get('kind'))

# --- 高级搜索
typed(''); open_feature('find', 0.9); check('find 打开高级搜索', js('!!document.querySelector(".fx-find")'))
kinds=texts('.fx-find-kind'); check('左侧有类型筛选', kinds[:4]==['全部','文件夹','文档','图片'] and '视频' in kinds, kinds)
info=js('mygo.call("Finder.Info")') or {}
check('报告当前的搜索引擎', info.get('engine') in ('spotlight','everything','index') and bool(info.get('note')), info.get('engine'))
fill('.fx-find .fx-search-input', 'yojigen-pocket'); js('[...document.querySelectorAll(".fx-find-kind")].find(b=>b.innerText.trim()=="文件夹").click();1')
found=wait_for('[...document.querySelectorAll(".fx-find-name")].some(n=>n.innerText=="yojigen-pocket")', 8)
soft('按类型搜到文件夹（依赖系统索引）', found, texts('.fx-find-name')[:5])
if found:
    js('[...document.querySelectorAll(".fx-find-row")].find(r=>r.querySelector(".fx-find-name").innerText=="yojigen-pocket").click();1'); wait(0.9)
    check('右侧显示预览和属性', js('!!document.querySelector(".fx-find-pane .fp-entries")') and '包含' in texts('.fx-find-pane .fp-attrs dt'), text_of('.fx-find-pane')[:100])
    shot('feature-find')
    click('.fx-find .ui-btn[title="隐藏属性区"]'); wait(0.5)
    check('高级搜索里关掉属性区', js('!document.querySelector(".fx-find-pane .fp-attrs")') and js('!!document.querySelector(".fx-find-pane .fp-entries")'))
    click('.fx-find .ui-btn[title="隐藏预览区"]'); wait(0.5)
    check('两个都关掉后右侧收起', js('!document.querySelector(".fx-find-pane")'))
    click('.fx-find .ui-btn[title="显示预览区"]'); click('.fx-find .ui-btn[title="显示属性区"]'); wait(0.5)
r=js('mygo.call("Finder.Search",{query:"*.icns icon",kind:"all",scope:"home",limit:20})') or {}
soft('通配符搜索（依赖系统索引）', any(x['name'].endswith('.icns') for x in (r.get('items') or [])), [x['name'] for x in (r.get('items') or [])][:4])
r=js('mygo.call("Finder.Search",{query:"yojigen-pocket/tools/e2e",kind:"all",scope:"home",limit:20})') or {}
paths=[x['path'] for x in (r.get('items') or [])]
soft('输入一段路径也能搜到（依赖系统索引）', any(x.endswith('yojigen-pocket/tools/e2e') for x in paths) and all('yojigen-pocket/tools/e2e' in x.lower() for x in paths), paths[:4])
press('Escape'); wait(0.2)
sel=js('(()=>{const i=document.querySelector(".pk-input");return [i.value,i.selectionStart,i.selectionEnd,document.activeElement===i]})()')
check('从功能页按 Esc 回到搜索框，之前输入的 find 是全选的', sel==['find',0,4,True], sel)

# --- 内置模块：快捷键和独立窗口
items={x['id']:x for x in (js('mygo.call("Catalog.Items")') or [])}
check('计算器、剪贴板、文件搜索可以开独立窗口和绑快捷键', all(items.get('module:'+m,{}).get('canDetach') and items.get('module:'+m,{}).get('canHotkey') for m in ['calc','clipboard','files']), [k for k in items if k.startswith('module:')])
check('有前缀的模块能绑快捷键，没有入口的不能', items['module:shell'].get('canHotkey') and not items['module:apps'].get('canHotkey'))
js('mygo.call("Launcher.Hide")'); wait(0.3)
js('mygo.call("E2E.Hotkey","module:calc")'); wait(1.2)
check('按模块的快捷键打开计算器页', visible() and js('!!document.querySelector(".fx-calc")'))
press('Escape'); wait(0.2)
js('mygo.call("E2E.Hotkey","module:shell")'); wait(1.0)
check('没有页面的模块：快捷键带着前缀打开搜索框', (js('document.querySelector(".pk-input").value') or '').startswith('>'), js('document.querySelector(".pk-input").value'))
typed('')
js('mygo.call("Catalog.Detach","module:clipboard")'); wait(1.6)
w=window_by('f=clipboard'); check('剪贴板历史可以开成独立窗口', w is not None)
if w:
    check('独立窗口里是剪贴板页', wait_for('!!document.querySelector(".cb")', 4, w['id']))
    close_window(w)
js('mygo.call("Catalog.Detach","module:files")'); wait(1.6)
w=window_by('f=find'); check('文件搜索可以开成独立窗口', w is not None)
if w:
    size=js('[innerWidth,innerHeight]', w['id']); check('高级搜索的独立窗口更宽', size and size[0]>=1000, size)
    shot('find-detached', w['id'])
    close_window(w)
show()

# --- 发音
plan=js('mygo.call("Speech.Plan",%s,"en")' % json.dumps('First sentence here. '*60)) or {}
check('长文本切成多段朗读', len(plan.get('segments') or [])>=3 and all(len(x)<=420 for x in plan['segments']), len(plan.get('segments') or []))
plan=js('mygo.call("Speech.Plan","make it work","en")') or {}
check('短句不切，整句朗读（不会读到空格就停）', plan.get('segments')==['make it work'], plan)
st=js('mygo.call("Speech.Status")') or {}
check('Edge 语音的连接参数可以查看', st.get('gec')=='v2' and st.get('chromium') and not st.get('profileCustom'), st)
def audio_ok(url):
    return js('new Promise(r=>{const a=new Audio(%s);a.onloadedmetadata=()=>r(a.duration>0.2);a.onerror=()=>r(false);setTimeout(()=>r(false),6000)})' % json.dumps(url))
try:
    r=js('mygo.call("Speech.Synthesize","pocket","en")') or {}
    soft('单词用词典发音（联网）', r.get('engine') in ('youdao','google') and r.get('url') and audio_ok(r['url']), r)
    r=js('mygo.call("Speech.Synthesize","It keeps reading after the space.","en")') or {}
    soft('句子用 Edge 语音（联网）', r.get('engine')=='edge' and r.get('url') and audio_ok(r['url']), r)
except Exception as e:
    soft('发音合成（联网）', False, e)

# ================= 第五轮：唤出速度、滚动、图标、命令行优先级 =================
# --- 读选中文字慢的时候，窗口也立刻出现，内容随后补上
js('mygo.call("E2E.SlowSummon","迟到的选中文字",500)'); t0=time.time()
shown=wait_for_py=None
while time.time()-t0<0.45:
    if visible(): shown=time.time()-t0; break
    time.sleep(0.02)
check('唤出不等读选中文字：窗口先出现', shown is not None and shown<0.3, shown)
check('这时还没有带入的内容', js('!document.querySelector(".pk-chip")'))
ok=wait_for('!!document.querySelector(".pk-chip")', 2.0)
check('读到之后补进搜索框', ok and '迟到的选中文字' in text_of('.pk-chip'), text_of('.pk-chip'))
press('Backspace'); wait(0.3); typed(''); wait(0.2)  # 把带入的内容块退掉，后面的检查从空的搜索框开始
check('内容块可以退掉', js('!document.querySelector(".pk-chip")'))
js('mygo.call("Launcher.Hide")'); wait(0.5); show(); typed('')
t=js('mygo.call("E2E.TimeSummon")') or {}
check('直接能读到时不绕路（读取 + 显示在 60 毫秒内）', t.get('capture',999)+t.get('show',999)<60, t)

# --- 搜索条的图标是彩色的应用标志
typed(''); wait(0.3)
check('搜索条左侧是应用标志', js('!!document.querySelector(".pk-logo svg clipPath")') and js('[...document.querySelectorAll(".pk-logo svg [fill]")].some(e=>e.getAttribute("fill")=="#e5342f")'))
shot('home')

# --- 列表能用滚轮滚动
open_feature('wintools'); wait(0.3)
st_=js('(()=>{const l=document.querySelector(".fx-tool-list");const s=getComputedStyle(l);return {o:s.overflowY,more:l.scrollHeight>l.clientHeight+50}})()')
check('Windows 工具的列表可以滚动', st_ and st_['o']=='auto' and st_['more'], st_)
press('Escape'); wait(0.2)
typed('剪贴板'); press('Enter'); wait(0.6)
check('剪贴板的列表可以滚动', js('getComputedStyle(document.querySelector(".cb-scroll")).overflowY')=='auto')
press('Escape'); wait(0.2)

# --- 命令行打开全局搜索后，也不能压在应用前面
cfgp=os.path.join(HOME,'config.json'); cfg=json.load(open(cfgp)); cfg['modules']['shell']['global']=True
json.dump(cfg, open(cfgp,'w'), ensure_ascii=False, indent=2); wait(1.2)
typed('clock'); wait(0.5); r=rows(); check('命令行全局搜索：不是程序的输入没有“执行命令”这一条', r[:1] in (['时钟'],['Clock']) and 'clock' not in r, r[:4])
typed('say hello'); wait(0.5); r=rows(); src=js('[...document.querySelectorAll(".pk-row")].map(r=>(r.querySelector(".pk-row-subtitle")||{}).innerText||"")')
check('命令行全局搜索：是程序时给出一条', 'say hello' in r and '执行并查看输出' in (src or []), r[:4])
typed('python3'); wait(0.6); r=rows()
if 'python3' in r:
    check('命令行那一条排在对得上名字的结果后面', r.index('python3')>0 or len(r)==1, r[:4])
cfg['modules']['shell']['global']=False; json.dump(cfg, open(cfgp,'w'), ensure_ascii=False, indent=2); wait(1.0)
typed('')

# ================= 第六轮：笔记、对比、草稿（“写作与代码”扩展包） =================
# 这三个工具在扩展里，页面在 iframe 中：下面带 e 前缀的函数都是到扩展页面里面去执行。
def ejs(code, win=None): return ext_eval(code, win)
def etexts(sel, win=None): return ejs('[...document.querySelectorAll(%s)].map(e=>e.innerText.trim())' % json.dumps(sel), win) or []
def etext_of(sel, win=None): return (ejs('(document.querySelector(%s)||{}).innerText||""' % json.dumps(sel), win) or '').strip()
def eclick(sel, win=None): return ejs('(()=>{const el=document.querySelector(%s);if(!el)return false;el.click();return true})()' % json.dumps(sel), win)
def eclick_text(sel, text, win=None):
    return ejs('(()=>{const el=[...document.querySelectorAll(%s)].find(b=>b.innerText.trim()==%s);if(!el)return false;el.click();return true})()' % (json.dumps(sel), json.dumps(text)), win)
def efill(sel, value, win=None):
    return ejs('(()=>{const el=document.querySelector(%s);if(!el)return false;const proto=el.tagName==="TEXTAREA"?HTMLTextAreaElement.prototype:HTMLInputElement.prototype;Object.getOwnPropertyDescriptor(proto,"value").set.call(el,%s);el.dispatchEvent(new Event("input",{bubbles:true}));return true})()' % (json.dumps(sel), json.dumps(value)), win)
def ewait_for(expr, timeout=4.0, win=None):
    t=time.time()
    while time.time()-t<timeout:
        try:
            if ejs(expr, win): return True
        except RuntimeError: pass
        time.sleep(0.2)
    return False
def cm_type(index, text, replace=True):
    """往第 index 个代码编辑器里填文字：直接调编辑器实例，不依赖焦点，也不发真实按键。"""
    return ejs('(()=>{const el=document.querySelectorAll(".cm-editor")[%d];const v=el&&el.__cm;if(!v)return false;v.dispatch({changes:{from:%s,to:v.state.doc.length,insert:%s}});return true})()' % (index, '0' if replace else 'v.state.doc.length', json.dumps(text)))
def cm_text(index):
    return ejs('(()=>{const el=document.querySelectorAll(".cm-content")[%d];return el?[...el.querySelectorAll(".cm-line")].map(l=>l.innerText.replace(/\\n$/,"")).join("\\n"):null})()' % index)
def open_tool(keyword, ready, timeout=10):
    """打开扩展里的一个工具，等它的页面加载出来。"""
    typed(''); typed(keyword); press('Enter'); wait(0.8)
    return wait_for('!!window.__pluginEval', 5) and ewait_for(ready, timeout)

edzip=os.path.join(EXT,'editors-1.3.0.zip')
info=js('mygo.call("Extensions.Install",%s)' % json.dumps(edzip)) if os.path.exists(edzip) else {}
check('安装“写作与代码”扩展包（三个工具）', (info or {}).get('tools')==['Markdown 笔记','代码草稿','文本对比'], info or edzip)
show(); typed('diff'); wait(0.4); r=rows(); check('主程序里已经没有这三个工具，装了扩展才有', r[:1]==['文本对比'], r[:3])

# --- 待办清单扩展
tdinfo=js('mygo.call("Extensions.Install",%s)' % json.dumps(os.path.join(EXT,'todo-1.0.0.zip')))
check('安装“待办清单”扩展包', (tdinfo or {}).get('tools')==['待办清单'], tdinfo)
check('todo 打开待办清单', open_tool('todo', '!!document.querySelector("[data-quick]")'))
tdfile=os.path.join(HOME,'data','plugins','todo-files','todo.json')
def td_add(text):
    efill('[data-quick]', text); wait(0.2)
    ejs('document.querySelector("[data-quick]").dispatchEvent(new KeyboardEvent("keydown",{key:"Enter",bubbles:true,cancelable:true}));1'); wait(0.5)
td_add('明天下午3点开会 !高 #工作')
td=json.load(open(tdfile))['tasks'][0]
check('一句话添加：日期、时间、优先级、标签都认出来', (td['title'],td['time'],td['priority'],td['tags'])==('开会','15:00',3,['工作']), td)
check('提醒登记到主程序', len(json.load(open(os.path.join(HOME,'data','plugins','todo-reminders.json'))))==1)
td_add('买牛奶'); shot('feature-todo')
ejs('document.querySelector("[data-row] .td-box").click();1'); wait(0.5)
check('勾选就完成', any(t.get('done') for t in json.load(open(tdfile))['tasks']))
typed(''); open(tdfile,'w').write('{坏的')
check('数据读不懂时停下来说明', open_tool('todo', 'document.body.innerText.includes("数据没有读出来")'))
check('数据读不懂时不会盖掉原文件', open(tdfile).read()=='{坏的')
typed('')

# --- Markdown 笔记
import datetime
today=datetime.date.today().isoformat()
check('md 打开笔记页', open_tool('md', '!!document.querySelector(".fx-notes")'))
check('没有笔记时给出新建入口', ewait_for('!!document.querySelector(".fx-scratch-empty .ui-btn")', 3))
eclick('.fx-scratch-empty .ui-btn'); wait(0.9)
note=os.path.join(HOME,'notes',today+' 笔记.md')
check('新建的笔记文件名带日期', os.path.exists(note) and ejs('document.querySelector(".fx-notes-title").value')==today+' 笔记', os.listdir(os.path.join(HOME,'notes')) if os.path.isdir(os.path.join(HOME,'notes')) else None)
check('阅读模式编辑器加载出来', ewait_for('!!document.querySelector(".fx-notes-rich .ProseMirror")', 10), etext_of('.fx-notes-body')[:120])
eclick_text('.fx-notes-head .ui-seg button, .fx-notes-head .ui-seg *', '源码'); wait(0.6)
check('切到源码模式', ewait_for('!!document.querySelector(".fx-notes-body .cm-content")', 4))
cm_type(0, '# 周会记录\n\n- 讨论 hello world 计划\n- [ ] 写文档\n'); wait(1.3)
body=open(note,encoding='utf-8').read() if os.path.exists(note) else ''
check('源码模式里写的内容自动保存到文件', '# 周会记录' in body and '- [ ] 写文档' in body, body[:80])
st=etext_of('.fx-notes-status'); check('底部有字数统计和保存状态', '字' in st and '行' in st and ('已保存' in st or '自动保存' in st), st)
eclick_text('.fx-notes-head .ui-seg button, .fx-notes-head .ui-seg *', '实时'); wait(0.4)
check('切回阅读模式，内容渲染成标题和待办', ewait_for('(()=>{const p=document.querySelector(".fx-notes-rich .ProseMirror");return !!p&&!!p.querySelector("h1")&&p.innerText.includes("周会记录")})()', 8), etext_of('.fx-notes-rich')[:100])
shot('feature-notes')
efill('.fx-notes-title', '周会记录'); ejs('document.querySelector(".fx-notes-title").dispatchEvent(new FocusEvent("blur"));1'); wait(0.9)
check('点标题改名，文件跟着改', os.path.exists(os.path.join(HOME,'notes','周会记录.md')) and not os.path.exists(note), os.listdir(os.path.join(HOME,'notes')))
eclick('.fx-side-head .ui-btn[title="新建文件夹"]'); wait(0.8)
ejs('(()=>{const i=document.querySelector(".fx-side-rename");if(i){i.value="工作";i.dispatchEvent(new FocusEvent("blur"))}return 1})()'); wait(0.8)
check('新建文件夹并改名', os.path.isdir(os.path.join(HOME,'notes','工作')), os.listdir(os.path.join(HOME,'notes')))
moved=ejs('pocket.fs.move("notes","周会记录.md","工作")'); wait(0.3)
check('笔记可以移进文件夹', moved=='工作/周会记录.md' and os.path.exists(os.path.join(HOME,'notes','工作','周会记录.md')), moved)
bad=ext_error('pocket.fs.write("notes","../逃出去.md","x")')
check('笔记接口拒绝目录外的路径', bad is not None and not os.path.exists(os.path.join(HOME,'逃出去.md')), bad)

# --- 笔记：语法、块菜单、设置、链接、多窗口同步
SAMPLE='---\ntitle: 语法测试\ntags: [demo, markdown]\n---\n\n[TOC]\n\n# 一级标题\n\n正文里有 **加粗**、*斜体*、~~删除线~~、`行内代码`，还有 [链接](https://example.com) 和 [另一篇](另一篇.md)。\n\n## 二级标题\n\n水的分子式 H~2~O，质能方程 E=mc^2^，<sup>上标</sup> 和 <sub>下标</sub>。按 <kbd>Ctrl</kbd> + <kbd>C</kbd> 复制，<u>原生下划线</u>，==高亮==。\n\n行内公式 $a^2 + b^2 = c^2$，价格 $5 和 $10 不是公式。\n\n$$\n\\int_0^1 x^2 \\, dx = \\frac{1}{3}\n$$\n\n### 三级标题\n\n这里有一个脚注[^dev-note]，还有一个[^2]。\n\n#### 四级标题\n\n##### 五级标题\n\n###### 六级标题\n\n```python\ndef fib(n: int) -> int:\n    """斐波那契"""\n    if n < 2:\n        return n\n    return fib(n - 1) + fib(n - 2)  # 递归\n\nprint([fib(i) for i in range(10)])\n```\n\n```js\nconst greet = (name) => `hello ${name}`;\nconsole.log(greet("world"), 42, true);\n```\n\n| 名称 | 说明 |\n| --- | --- |\n| 短的 | 普通文字 |\n| 长代码 | `aVeryLongInlineCodeIdentifier_that_keeps_going_and_going_without_any_spaces_until_it_overflows_the_cell_boundary_0123456789` 后面的文字 |\n\n- 列表一\n- 列表二\n  1. 有序\n  2. 有序二\n- [ ] 待办\n- [x] 完成\n\n> 引用的文字\n\n[^dev-note]: 这是开发备注的脚注内容。\n[^2]: 第二个脚注。\n'
NOTES=os.path.join(HOME,'notes')
RICH='.fx-notes-rich .ProseMirror'
def note_file(name): return open(os.path.join(NOTES,name),encoding='utf-8').read()
def count_of(sel, win=None): return ejs('document.querySelectorAll(%s).length' % json.dumps(sel), win)
def pm_append(text, win=None):
    """在正文末尾加一段字：直接调编辑器实例。"""
    return ejs('(()=>{const v=document.querySelector(".fx-notes-rich").__pm;v.dispatch(v.state.tr.insertText(%s, v.state.doc.content.size-1));return 1})()' % json.dumps(text), win)
ejs('pocket.fs.createFile("notes","","另一篇.md",%s)' % json.dumps('# 另一篇\n\n这是被链接到的笔记。\n')); wait(0.2)
ejs('pocket.fs.createFile("notes","","语法测试.md",%s)' % json.dumps(SAMPLE)); wait(0.6)
check('别处新建的笔记自动出现在列表里', '语法测试' in etexts('.fx-side-name') and '另一篇' in etexts('.fx-side-name'), etexts('.fx-side-name'))
eclick_text('.fx-side-name', '语法测试'); wait(0.5)
check('打开语法测试笔记', ewait_for('!!document.querySelector(%s+" h6")' % json.dumps(RICH), 10), etext_of('.fx-notes-rich')[:80])
wait(1.0)
size=lambda tag: float(ejs('parseFloat(getComputedStyle(document.querySelector(%s)).fontSize)' % json.dumps(RICH+' '+tag)))
sizes=[size('h%d' % i) for i in range(1,7)]
check('标题一级到六级逐级变小', all(sizes[i]>sizes[i+1] for i in range(5)), sizes)
check('一、二级标题带分割线', all(ejs('getComputedStyle(document.querySelector(%s)).borderBottomStyle' % json.dumps(RICH+' '+t))=='solid' for t in ('h1','h2')))
check('编辑区是文字光标', ejs('getComputedStyle(document.querySelector(%s)).cursor' % json.dumps(RICH+' p'))=='text')
check('默认不做拼写检查', ejs('document.querySelector(%s).getAttribute("spellcheck")' % json.dumps(RICH))=='false')
check('上标和下标（^x^、~x~、<sup>、<sub>）', count_of(RICH+' sup.md-sup')==2 and count_of(RICH+' sub.md-sub')==2)
check('<kbd>、<u>、==高亮==', count_of(RICH+' kbd')==2 and count_of(RICH+' u')==1 and count_of(RICH+' mark')==1)
check('行内公式渲染出来，价格里的 $ 不算', count_of(RICH+' span[data-type=math_inline] .katex')==1, count_of(RICH+' span[data-type=math_inline]'))
check('块级公式有预览', (count_of('.fx-notes-rich .milkdown-code-block .preview .katex') or 0)>=1)
check('脚注：角标和定义', count_of(RICH+' sup[data-type=footnote_reference]')==2 and count_of(RICH+' dl[data-type=footnote_definition]')==2)
toc=etexts(RICH+' .md-toc .md-toc-item'); check('[TOC] 生成目录', toc[:3]==['一级标题','二级标题','三级标题'] and len(toc)==6, toc)
check('frontmatter 单独收起来，不混进正文', etext_of('.fx-notes-front-keys')=='title、tags' and 'tags:' not in etext_of(RICH), etext_of('.fx-notes-front'))
fit=ejs('(()=>{const c=[...document.querySelectorAll(%s)].find(e=>e.innerText.includes("aVeryLong"));const td=c.closest("td");const a=c.getBoundingClientRect(),b=td.getBoundingClientRect();return a.right<=b.right+1&&a.height>30})()' % json.dumps(RICH+' td code'))
check('表格里的长行内代码在格子里折行，不溢出', fit is True, fit)
shot('feature-notes')
ejs('document.querySelector(".fx-notes-rich").scrollTop=880;1'); wait(0.5)
# 代码块平时是静态的 <pre>，滚到看得见的地方才按语言着色（tok-* 类名）；点进去才换成完整的编辑器。
IDLE_HL='.fx-notes-rich .milkdown-code-block.pocket-code-idle .pocket-code-pre span[class^="tok-"]'
check('代码块按语言高亮', ewait_for('document.querySelectorAll(%s).length>20' % json.dumps(IDLE_HL), 6), count_of(IDLE_HL))
check('Python 代码块里关键字和字符串各有颜色', ewait_for('(()=>{const b=[...document.querySelectorAll(".fx-notes-rich .milkdown-code-block")].find(e=>e.innerText.includes("def fib"));return !!b&&!!b.querySelector(".tok-keyword")&&!!b.querySelector(".tok-string")})()', 4))
shot('feature-notes-code')
# 点进代码块：换成可编辑的编辑器，仍然高亮；内容不变
ejs('(()=>{const b=[...document.querySelectorAll(".fx-notes-rich .milkdown-code-block")].find(e=>e.innerText.includes("def fib"));const pre=b.querySelector(".pocket-code-pre");const r=pre.getBoundingClientRect();pre.dispatchEvent(new MouseEvent("mousedown",{bubbles:true,cancelable:true,button:0,clientX:r.left+20,clientY:r.top+8}));return 1})()'); wait(0.6)
ACTIVE='.fx-notes-rich .milkdown-code-block.pocket-code-active'
check('点进代码块换成可编辑的编辑器', ewait_for('!!document.querySelector(%s)' % json.dumps(ACTIVE+' .cm-content'), 4), count_of(ACTIVE))
check('编辑器里同样按语言高亮，内容不变', ewait_for('document.querySelectorAll(%s).length>10' % json.dumps(ACTIVE+' .cm-content span[class]'), 4) and 'def fib(n: int) -> int:' in (ejs('document.querySelector(%s)?.innerText||""' % json.dumps(ACTIVE+' .cm-content')) or ''), count_of(ACTIVE+' .cm-content span[class]'))
ejs('document.querySelector(".fx-notes-rich").scrollTop=0;1'); wait(0.2)

# 改一个字，看存回去的文件有没有保持原来的写法
pm_append('完'); wait(1.5)
saved=note_file('语法测试.md')
keep=['---\ntitle: 语法测试','\n[TOC]\n','H~2~O','mc^2^','<sup>上标</sup>','<kbd>Ctrl</kbd>','<u>原生下划线</u>','==高亮==','$a^2 + b^2 = c^2$','$$\n\\int_0^1','[^dev-note]: 这是','\n- 列表一','```python']
missing=[k for k in keep if k not in saved]
check('保存时保持原来的写法（frontmatter、[TOC]、上下标、公式、脚注……）', not missing and saved.rstrip().endswith('完'), missing or saved[-40:])

# 块手柄：鼠标移到一段上出现，点一下打开菜单
ejs('(()=>{const p=[...document.querySelectorAll(%s)].find(e=>e.innerText.startsWith("正文里有"));const r=p.getBoundingClientRect();p.dispatchEvent(new PointerEvent("pointermove",{bubbles:true,clientX:r.left+40,clientY:r.top+r.height/2}));return 1})()' % json.dumps(RICH+' > p')); wait(0.6)
check('鼠标移到一段文字上，左边出现块手柄', ejs('document.querySelector(".milkdown-block-handle")?.dataset.show')=='true', ejs('document.querySelector(".milkdown-block-handle")?.outerHTML.slice(0,120)'))
ejs('document.querySelector(".milkdown-block-handle .operation-item:last-child").dispatchEvent(new MouseEvent("click",{bubbles:true,cancelable:true}));1'); wait(0.4)
items=etexts('.fx-block-menu .fx-menu-item'); check('点块手柄弹出块菜单', '标题 3' in items and '删除' in items and '复制一份' in items, items)
check('菜单里标出当前类型', etexts('.fx-block-menu .fx-menu-item.is-current')==['正文'], etexts('.fx-block-menu .fx-menu-item.is-current'))
shot('feature-notes-blockmenu')
eclick_text('.fx-block-menu .fx-menu-item', '引用'); wait(0.5)
check('块菜单：转换成引用', ejs('!![...document.querySelectorAll(%s)].find(e=>e.innerText.startsWith("正文里有"))' % json.dumps(RICH+' > blockquote')) and count_of('.fx-block-menu')==0)

# 右上角的“更多”与“设置”：打开方式、另存为、拼写检查、代码配色
eclick('.fx-notes-more > .ui-btn'); wait(0.3)
items=etexts('.fx-notes-more .fx-menu-item'); check('更多菜单：用其他应用打开、另存为', '用其他应用打开…' in items and '另存为…' in items and '拼写检查' in items, items)
eclick_text('.fx-notes-more .fx-menu-item', '拼写检查'); wait(0.3)
check('拼写检查可以打开', ejs('document.querySelector(%s).getAttribute("spellcheck")' % json.dumps(RICH))=='true')
eclick_text('.fx-notes-more .fx-menu-item', '拼写检查'); wait(0.2)
ejs('document.dispatchEvent(new MouseEvent("mousedown",{bubbles:true}));1'); wait(0.2)
check('点菜单外面关闭菜单', count_of('.fx-notes-more .fx-menu')==0)
eclick('[title="笔记设置"]'); wait(0.25)
eclick_text('.fx-settings-dialog .fx-theme-card', 'One Dark'); wait(0.4)
bg=ejs('getComputedStyle(document.querySelector(".fx-notes-rich .milkdown-code-block")).backgroundColor')
check('代码块配色可以换', bg=='rgb(40, 44, 52)', bg)
eclick('.fx-settings-head .ui-btn'); wait(0.2)
ejs('document.querySelector(".fx-notes-rich").scrollTop=880;1'); wait(0.5); shot('feature-notes-theme')
eclick('[title="笔记设置"]'); wait(0.2); eclick_text('.fx-settings-dialog .fx-theme-card', '跟随界面'); eclick('.fx-settings-head .ui-btn'); wait(0.2)
solid=ejs('(()=>{const c=getComputedStyle(document.querySelector(".fx-notes-body")).getPropertyValue("--note-float").trim();return c})()')
check('弹出面板的底色不透明', solid in ('#fff','#ffffff','#2d3038'), solid)

# 按钮的提示：鼠标放上去就出来（自己画的，不靠系统的 title）
ejs('document.querySelector(".fx-notes-more > .ui-btn").dispatchEvent(new MouseEvent("mouseover",{bubbles:true}));1'); wait(0.6)
check('扩展页面里：鼠标放到按钮上显示提示', '另存为' in etext_of('.ui-tip'), etext_of('.ui-tip'))
ejs('document.querySelector(".fx-notes-more > .ui-btn").dispatchEvent(new MouseEvent("mouseout",{bubbles:true}));1'); wait(0.2)
check('移开后提示消失', count_of('.ui-tip')==0)
js('document.querySelector(".pk-view-head [title], .pk-header [title]").dispatchEvent(new MouseEvent("mouseover",{bubbles:true}));1'); wait(0.6)
check('主窗口右上角的按钮：鼠标放上去显示提示', js('!!document.querySelector(".ui-tip.is-shown") && document.querySelector(".ui-tip").innerText.length>0'), js('[...document.querySelectorAll("[title],[data-tip]")].slice(0,6).map(e=>e.className)'))
js('document.dispatchEvent(new MouseEvent("mousedown",{bubbles:true}));1'); wait(0.2)

# ⌘ / Ctrl + 点击链接：指向另一篇笔记的就在这里打开
ejs('(()=>{const a=[...document.querySelectorAll(%s)].find(e=>e.innerText==="另一篇");a.dispatchEvent(new MouseEvent("click",{bubbles:true,cancelable:true,metaKey:true}));return 1})()' % json.dumps(RICH+' a')); wait(0.9)
check('⌘ + 点击指向另一篇笔记的链接：打开那一篇', ejs('document.querySelector(".fx-notes-title").value')=='另一篇')
eclick_text('.fx-side-name', '语法测试'); wait(0.8)

# 同一篇笔记同时开在主窗口和独立窗口里
files_before=sorted(os.listdir(NOTES))
press('d', metaKey=True); wait(1.6)
dw=window_by('plugin=editors') or window_by('feature.html')
check('分离成独立窗口', dw is not None, [x.get('url') for x in windows()])
if dw:
    check('独立窗口里打开的是同一篇，没有多出新文件', ewait_for('document.querySelector(".fx-notes-title")?.value==="语法测试"', 8, dw['id']) and sorted(os.listdir(NOTES))==files_before, sorted(os.listdir(NOTES)))
    show(); open_tool('md', '!!document.querySelector(".fx-notes-rich .ProseMirror h6")'); wait(0.6)
    check('主窗口里再打开笔记，也是同一篇', ejs('document.querySelector(".fx-notes-title").value')=='语法测试' and sorted(os.listdir(NOTES))==files_before, sorted(os.listdir(NOTES)))
    pm_append(' 主窗口写的'); wait(1.8)
    check('主窗口里改了，独立窗口跟着变', ewait_for('document.querySelector(%s).innerText.includes("主窗口写的")' % json.dumps(RICH), 5, dw['id']), ejs('document.querySelector(%s).innerText.slice(-40)' % json.dumps(RICH), dw['id']))
    pm_append(' 独立窗口写的', dw['id']); wait(1.8)
    check('独立窗口里改了，主窗口跟着变', ewait_for('document.querySelector(%s).innerText.includes("独立窗口写的")' % json.dumps(RICH), 5))
    tail=note_file('语法测试.md').rstrip()[-30:]
    check('两边的修改都在文件里', '主窗口写的' in tail and '独立窗口写的' in tail and sorted(os.listdir(NOTES))==files_before, tail)
    ejs('pocket.fs.rename("notes","语法测试.md","语法大全.md")', dw['id']); wait(0.8)
    check('一边改名，另一边跟着改', ejs('document.querySelector(".fx-notes-title").value')=='语法大全' and '语法大全' in etexts('.fx-side-name'), etexts('.fx-side-name'))
    js('setTimeout(()=>mygo.call("Windows.Control","close",0),30);1', dw['id']); wait(0.9)
    check('关掉独立窗口后没有多出文件', sorted(os.listdir(NOTES))==sorted([f if f!='语法测试.md' else '语法大全.md' for f in files_before]), sorted(os.listdir(NOTES)))

# 带着一段文字进来存成笔记：同一段内容不会存两遍
show(); press('Escape'); wait(0.3)
n0=len(os.listdir(NOTES))
typed('md 随手记一句'); press('Enter'); wait(0.8)
check('md 加一段文字：存成一篇新笔记', wait_for('!!window.__pluginEval', 5) and ewait_for('(document.querySelector(%s)?.innerText||"").includes("随手记一句")' % json.dumps(RICH), 10) and len(os.listdir(NOTES))==n0+1, sorted(os.listdir(NOTES)))
press('Escape'); wait(0.4)
typed('md 随手记一句'); press('Enter'); wait(0.8)
check('同一段文字再带进来一次：打开刚才那篇，不重复新建', wait_for('!!window.__pluginEval', 5) and ewait_for('(document.querySelector(%s)?.innerText||"").includes("随手记一句")' % json.dumps(RICH), 10) and len(os.listdir(NOTES))==n0+1, sorted(os.listdir(NOTES)))
press('Escape'); wait(0.3)

# --- 文本对比
check('对比页是左右两个编辑器', open_tool('diff', 'document.querySelectorAll(".fx-diff-merge .cm-content").length==2'))
cm_type(0, '{"name":"pocket","tags":["a","b"],"n":1}'); cm_type(1, '{"name":"pocket","tags":["a","c"],"n":2}'); wait(0.6)
st=etext_of('.fx-diff-status'); check('实时标出差异并统计', '处差异' in st and ejs('document.querySelectorAll(".fx-diff-merge .cm-changedText").length')>0, st)
check('粘进内容后自动认出语言', etext_of('.fx-diff2 .lang-pick-btn')=='JSON', etext_of('.fx-diff2 .lang-pick-btn'))
eclick_text('.fx-diff2 .fx-toolbar .ui-btn', '格式化'); wait(1.5)
a=cm_text(0); b=cm_text(1)
check('格式化两边后逐行对比', a and '"name": "pocket"' in a and b and '"n": 2' in b and '2 处差异' in etext_of('.fx-diff-status'), (a, etext_of('.fx-diff-status')))
shot('feature-diff')
ejs('(()=>{const s=document.querySelector(".fx-diff2 select.ui-select");s.value="upper";s.dispatchEvent(new Event("change",{bubbles:true}));return 1})()'); wait(0.5)
check('文本处理：转大写', '"NAME": "POCKET"' in (cm_text(0) or ''), cm_text(0))
cm_type(1, cm_text(0) or ''); wait(0.6)
check('两边一样时提示完全相同', '完全相同' in etext_of('.fx-diff-status'), etext_of('.fx-diff-status'))
press('Escape'); wait(0.3)

# --- 代码草稿
check('scratch 打开代码草稿页', open_tool('scratch', '!!document.querySelector(".fx-scratch")'))
langs={l['id']:l for l in (ejs('pocket.runner.languages()') or [])}
check('列出语言和本机能运行的环境', 'python' in langs and 'go' in langs and langs['sql'].get('tool','')=='' and langs['go'].get('formatter')=='gofmt', {k:v.get('tool') for k,v in langs.items()})
eclick_text('.fx-scratch-quick .ui-btn', 'Python'); wait(1.0)
check('新建草稿带示例代码', os.path.exists(os.path.join(HOME,'scratches','scratch.py')) and '你好，Pocket' in (cm_text(0) or ''), cm_text(0))
# 换语言改的是这个文件的扩展名：刚打完字（还没自动保存）就换，也不能留下旧名字的那份。
def scratch_lang(name):
    eclick('.fx-scratch-main .lang-pick-btn'); wait(0.2); efill('.lang-pick input', name); wait(0.2)
    ejs('document.querySelector(".lang-pick input").dispatchEvent(new KeyboardEvent("keydown",{key:"Enter",bubbles:true,cancelable:true}))'); wait(1.0)
scratches=lambda: sorted(f for f in os.listdir(os.path.join(HOME,'scratches')) if not f.startswith('.'))
cm_type(0, 'a = 1\n'); scratch_lang('javascript')
check('换语言是改扩展名，不是新建', scratches()==['scratch.js'] and cm_text(0)=='a = 1\n', (scratches(), cm_text(0)))
ejs('(()=>{const v=document.querySelector(".cm-editor").__cm;v.dispatch({changes:{from:0,to:v.state.doc.length,insert:"if (a"},selection:{anchor:5}});document.querySelector(".cm-content").dispatchEvent(new KeyboardEvent("keydown",{key:"Enter",code:"Enter",ctrlKey:true,shiftKey:true,bubbles:true,cancelable:true}))})()'); wait(0.2)
check('Ctrl+Shift+Enter 补全当前语句', cm_text(0)=='if (a) {\n  \n}', cm_text(0))
scratch_lang('python'); check('换回来还是同一个文件', scratches()==['scratch.py'], scratches())
cm_type(0, 'print("你好，Pocket")\n'); wait(0.3)
if langs.get('python',{}).get('tool'):
    eclick_text('.fx-scratch-main .fx-toolbar .ui-btn', '运行')
    ok=ewait_for('!!document.querySelector(".fx-scratch-exit")', 15)
    check('直接运行并显示输出', ok and '你好，Pocket' in etext_of('.fx-scratch-log') and '运行完成' in etext_of('.fx-scratch-exit'), (etext_of('.fx-scratch-log'), etext_of('.fx-scratch-exit')))
    cm_type(0, 'import sys\nprint("in:", sys.stdin.readline().strip())\nsys.exit(3)\n'); wait(0.3)
    eclick_text('.fx-scratch-out .ui-btn', '输入'); wait(0.3); efill('.fx-scratch-stdin', 'abc\n')
    eclick_text('.fx-scratch-main .fx-toolbar .ui-btn', '运行')
    ok=ewait_for('(document.querySelector(".fx-scratch-exit")||{}).innerText?.includes("退出码")', 15)
    check('标准输入和退出码', ok and 'in: abc' in etext_of('.fx-scratch-log') and '退出码 3' in etext_of('.fx-scratch-exit'), (etext_of('.fx-scratch-log'), etext_of('.fx-scratch-exit')))
    shot('feature-scratch')
    # 输出里带终端颜色码（PowerShell 7 的表头就是这样）：画成颜色，不原样显示
    cm_type(0, 'print("\\x1b[32;1m总进程数\\x1b[0m : 312")\nprint("\\x1b[2K\\x1b[31m错误\\x1b[0m")\n'); wait(0.3)
    eclick_text('.fx-scratch-main .fx-toolbar .ui-btn', '运行')
    ewait_for('(document.querySelector(".fx-scratch-exit")||{}).innerText?.includes("运行完成")', 15)
    log=etext_of('.fx-scratch-log')
    check('输出里的颜色码不原样显示', '总进程数 : 312' in log and '[32' not in log and '[0m' not in log and '\x1b' not in log, repr(log))
    check('颜色码画成对应的颜色和粗体', etexts('.fx-scratch-log .ansi-green.ansi-bold')==['总进程数'] and etexts('.fx-scratch-log .ansi-red')==['错误'], ejs('document.querySelector(".fx-scratch-log").innerHTML.slice(0,300)'))
else:
    soft('这台电脑上没有 Python，跳过运行检查', False)
# 扩展里的代码编辑器也占着 ⌘D（选中下一个相同的词），以前会被它吃掉，分离不了。
before=len(windows())
taken=ejs('(()=>{const c=document.querySelector(".code-editor .cm-content");c.focus();const e=new KeyboardEvent("keydown",{key:"d",code:"KeyD",metaKey:true,bubbles:true,cancelable:true});c.dispatchEvent(e);return e.defaultPrevented})()'); wait(1.6)
sw=window_by('p=editors')
check('扩展的代码编辑器里按 ⌘D 也能分离', taken is True and sw is not None and len(windows())==before+1, (taken, [x.get('url','')[-60:] for x in windows()]))
if sw:
    js('setTimeout(()=>mygo.call("Windows.Control","close",0),30);1', sw['id']); wait(0.8)
show(); open_tool('scratch', '!!document.querySelector(".fx-scratch .code-editor")'); wait(0.6)
# Ctrl + 滚轮：只在编辑区里调字号，别处什么都不发生（更不会缩放整个界面）
wheel='(()=>{const el=document.querySelector(%s);const e=new WheelEvent("wheel",{ctrlKey:true,deltaY:%d,bubbles:true,cancelable:true});el.dispatchEvent(e);return e.defaultPrevented})()'
fs0=ejs('parseFloat(getComputedStyle(document.querySelector(".code-editor .cm-editor")).fontSize)')
p1=ejs(wheel % (json.dumps('.code-editor .cm-content'), -100)); wait(0.3)
fs1=ejs('parseFloat(getComputedStyle(document.querySelector(".code-editor .cm-editor")).fontSize)')
check('Ctrl + 滚轮在代码编辑区里放大字号', p1 is True and fs1>fs0 and etext_of('.ui-zoom-badge')=='110%', (fs0,fs1,etext_of('.ui-zoom-badge')))
p2=ejs(wheel % (json.dumps('.fx-side'), -100)); wait(0.2)
fs2=ejs('parseFloat(getComputedStyle(document.querySelector(".code-editor .cm-editor")).fontSize)')
check('编辑区外面 Ctrl + 滚轮不改字号，也不缩放页面', p2 is True and fs2==fs1, (p2,fs1,fs2))
ejs(wheel % (json.dumps('.code-editor .cm-content'), 100)); wait(0.3)
check('往回滚恢复原来的字号', ejs('parseFloat(getComputedStyle(document.querySelector(".code-editor .cm-editor")).fontSize)')==fs0)
p3=js('(()=>{const e=new WheelEvent("wheel",{ctrlKey:true,deltaY:-100,bubbles:true,cancelable:true});document.querySelector(".pk-panel").dispatchEvent(e);return e.defaultPrevented})()')
check('主窗口里 Ctrl + 滚轮不缩放界面', p3 is True, p3)
ejs('pocket.fs.createFile("scratches","","scratch.go","package main\\n")')
r=ejs('pocket.runner.format("go",%s)' % json.dumps('package main\nfunc main(){\nprintln( 1 )}\n'))
check('后端格式化 Go', r and '\tprintln(1)' in r, r)
ejs('pocket.fs.rename("scratches","scratch.py","data.json")'); wait(0.2)
press('Escape'); wait(0.3)
check('重新打开草稿页', open_tool('scratch', '!!document.querySelector(".fx-scratch")'))
files=etexts('.fx-scratch .fx-side-name'); check('草稿一直留着，重新打开还在', 'data.json' in files and 'scratch.go' in files, files)
eclick_text('.fx-scratch .fx-side-name', 'data.json'); wait(0.8)
cm_type(0, '{"a":1,"b":[1,2]}'); wait(0.3)
eclick_text('.fx-scratch-main .fx-toolbar .ui-btn', '格式化'); wait(1.5)
check('按语言格式化（JSON）', '"a": 1' in (cm_text(0) or ''), cm_text(0))
press('Escape'); wait(0.3); typed('')
js('mygo.call("Launcher.Hide")'); wait(0.2)
js('mygo.call("E2E.Hotkey","plugins:editors/notes")'); wait(1.5)
check('扩展里的工具也能绑快捷键打开', visible() and wait_for('!!window.__pluginEval', 4) and ewait_for('!!document.querySelector(".fx-notes")', 8))
press('Escape'); wait(0.3); typed('')

# ================= 第七轮：连点器、键盘宏、按键测试 =================
def key_event(kind, code, k='', win=None, **mods):
    return js('(()=>{const e=new KeyboardEvent(%s,%s);window.dispatchEvent(e);return e.defaultPrevented})()' % (json.dumps(kind), json.dumps(dict(key=k or code, code=code, bubbles=True, cancelable=True, **mods))), win)

# 先把输入换成只记录的假实现；没换上就不测，绝不发真实的点击和按键。
fake=js('mygo.call("E2E.FakeInput")')
check('连点器和宏在测试里用假输入', fake is True, fake)
if fake is True:
    # --- 鼠标连点器
    show(); open_feature('连点器', 0.8)
    check('打开连点器页面', wait_for('!!document.querySelector(".fx-auto")', 5))
    st=js('mygo.call("Auto.State")') or {}
    check('默认不占用任何全局快捷键', st.get('clicker',{}).get('hotkey','')=='' and st.get('clicker',{}).get('failsafe') is True, st.get('clicker'))
    js('mygo.call("Auto.SaveClicker",%s)' % json.dumps(dict(st['clicker'], button='right', kind='double', intervalMs=3, intervalMaxMs=9, stopMode='count', count=6, position='fixed', x=200, y=300, jitter=4, startDelaySec=0, failsafe=True)))
    press('Escape'); wait(0.3); open_feature('连点器', 0.8)
    check('设置保存后重新打开还在', '右键' in text_of('.fx-auto .ui-seg .is-active, .fx-auto .ui-seg [aria-checked=true], .fx-auto .ui-seg [aria-pressed=true]') or js('mygo.call("Auto.State").then(s=>s.clicker.button)')=='right')
    js('mygo.call("E2E.InputLog")')
    click_text('.fx-auto-bar .ui-btn', '开始')
    ok=wait_for('document.querySelector(".fx-auto-status").innerText.includes("点完了 6 次")', 6)
    log=js('mygo.call("E2E.InputLog")') or []
    check('点够次数后自动停下', ok, text_of('.fx-auto-status'))
    check('双击 6 次：12 下按下、12 下松开，都先移到固定位置附近', sum(1 for x in log if x.startswith('right true'))==12 and sum(1 for x in log if x.startswith('right false'))==12 and sum(1 for x in log if x.startswith('move '))==6 and all(196<=int(x[5:].split(',')[0])<=204 for x in log if x.startswith('move ')), log[:6])
    js('mygo.call("Auto.SaveClicker",%s)' % json.dumps(dict(st['clicker'], kind='single', intervalMs=20, stopMode='manual', startDelaySec=0, failsafe=False)))
    js('mygo.call("Auto.StartClicker")'); wait(0.5)
    check('运行时显示次数和停止按钮', wait_for('!!document.querySelector(".fx-auto-status.is-running")', 2) and '停止' in text_of('.fx-auto-bar .ui-btn'), text_of('.fx-auto-bar'))
    shot('feature-clicker')
    click_text('.fx-auto-bar .ui-btn', '停止'); wait(0.5)
    st2=js('mygo.call("Auto.State")') or {}
    log=js('mygo.call("E2E.InputLog")') or []
    check('手动停止，按下和松开成对', not st2['status']['running'] and st2['status'].get('note')=='已停止' and len(log)>4 and sum(1 for x in log if 'true' in x)==sum(1 for x in log if 'false' in x), st2.get('status'))
    press('Escape'); wait(0.3)

    # --- 键盘宏
    typed(''); open_feature('键盘宏', 0.8)
    check('打开键盘宏页面', wait_for('!!document.querySelector(".fx-macro")', 5))
    click('.fx-scratch-empty .ui-btn'); wait(0.9)
    check('新建宏', js('(document.querySelector(".fx-notes-title")||{}).value')=='新的宏', text_of('.fx-macro')[:60])
    click_text('.fx-macro .fx-toolbar .ui-btn', '按键 / 组合键'); wait(0.4)
    click('.fx-keycap'); wait(0.4)
    key_event('keydown','ControlLeft','Control',ctrlKey=True); key_event('keydown','KeyK','k',ctrlKey=True); wait(0.5)
    check('选按键：按着 Ctrl 再按 K 就是组合键', text_of('.fx-keycap')=='Ctrl + K', text_of('.fx-keycap'))
    click_text('.fx-macro .fx-toolbar .ui-btn', '录制'); wait(0.4)
    for c in ['KeyH','KeyI']:
        key_event('keydown',c,c[-1].lower()); wait(0.06); key_event('keyup',c,c[-1].lower()); wait(0.08)
    click_text('.fx-macro .fx-toolbar .ui-btn', '结束录制'); wait(0.9)
    kinds=texts('.fx-step-type'); caps=texts('.fx-keycap')
    check('录制：按过的键变成步骤，中间的停顿变成等待', caps[:3]==['Ctrl + K','H','I'] and '等待' in kinds, (kinds, caps))
    click_text('.fx-macro .fx-toolbar .ui-btn', '文字'); wait(0.3)
    fill('.fx-step-text', '你好 pocket'); wait(0.6)
    mid=js('mygo.call("Auto.State").then(s=>s.macros[0])') or {}
    check('宏自动保存', mid.get('id') and [s['type'] for s in mid.get('steps',[])][0]=='key' and mid['steps'][0]['keys']==['ControlLeft','KeyK'] and mid['steps'][-1].get('text')=='你好 pocket', mid.get('steps'))
    js('mygo.call("Auto.SaveMacro",%s)' % json.dumps(dict(mid, loops=2, startDelaySec=0, speed=10))); wait(0.3)
    js('mygo.call("E2E.InputLog")')
    js('mygo.call("Auto.RunMacro",%s)' % json.dumps(mid.get('id')))
    done=wait_for('mygo.call("Auto.State").then(s=>!s.status.running&&(s.status.note||"").includes("执行完了 2 遍"))', 8)
    log=js('mygo.call("E2E.InputLog")') or []
    check('运行宏：组合键按顺序按下、倒序松开，文字原样输入，跑两遍', done and log[:4]==['key ControlLeft true','key KeyK true','key KeyK false','key ControlLeft false'] and log.count('text 你好 pocket')==2 and log.count('key KeyH true')==2, log[:8])
    shot('feature-macro')
    bad=None
    try: js('mygo.call("Auto.SaveMacro",{"name":"坏的","steps":[{"type":"key","keys":[]}]})')
    except RuntimeError as e: bad=str(e)
    check('没选按键的步骤保存不了', bad is not None and '还没有选按键' in bad, bad)
    press('Escape'); wait(0.3)

# --- 按键测试
typed(''); open_feature('按键测试', 0.8)
check('打开按键测试页面', wait_for('document.querySelectorAll(".fx-key").length>=100', 5), js('document.querySelectorAll(".fx-key").length'))
p=key_event('keydown','KeyA','a'); p2=key_event('keydown','ShiftLeft','Shift',shiftKey=True); wait(0.3)
check('按下时图上对应的键亮起来', p and p2 and js('document.querySelectorAll(".fx-key.is-down").length')==2 and js('[...document.querySelectorAll(".fx-key.is-down span")].map(s=>s.innerText).sort().join()')=='A,Shift')
shot('feature-keytest')
key_event('keyup','KeyA','a'); key_event('keyup','ShiftLeft','Shift'); wait(0.2)
key_event('keydown','KeyA','a'); key_event('keyup','KeyA','a'); wait(0.3)
stats=texts('.fx-test-stats b')
check('松开后保留“测过”的标记，并统计次数', js('document.querySelectorAll(".fx-key.is-down").length')==0 and js('document.querySelectorAll(".fx-key.is-tested").length')==2 and stats[0]=='3' and stats[1].startswith('2 /') and stats[3]=='2', stats)
esc=key_event('keydown','Escape','Escape'); key_event('keyup','Escape','Escape'); wait(0.3)
check('测试时 Esc 也算按键，不会把页面关掉', esc and js('!!document.querySelector(".fx-inputtest")') and js('document.querySelectorAll(".fx-key.is-tested").length')==3)
click_text('.fx-inputtest .ui-seg button, .fx-inputtest .ui-seg *', '鼠标'); wait(0.5)
js('(()=>{const p=document.querySelector(".fx-mouse-pad");for(const b of [0,2]){p.dispatchEvent(new MouseEvent("mousedown",{button:b,bubbles:true,cancelable:true}));p.dispatchEvent(new MouseEvent("mouseup",{button:b,bubbles:true,cancelable:true}))}p.dispatchEvent(new MouseEvent("mousedown",{button:0,bubbles:true,cancelable:true}));p.dispatchEvent(new WheelEvent("wheel",{deltaY:-120,bubbles:true,cancelable:true}));return 1})()'); wait(0.4)
stats=texts('.fx-test-stats b')
check('鼠标：按键次数、滚轮和图上的按下状态', stats[0]=='2' and stats[2]=='1' and stats[5].startswith('1 /') and js('document.querySelectorAll(".fx-mouse-part.is-down").length')==1, stats)
check('两次按下间隔太短会提示疑似连击', '疑似连击' in text_of('.fx-test-notes'), text_of('.fx-test-notes'))
shot('feature-mousetest')
press('Escape'); wait(0.4)
check('切到鼠标页后 Esc 恢复正常', js('!document.querySelector(".fx-inputtest")'))
typed('')

# ================= 第八轮：扩展平台 =================
# --- 自己写一个最小的扩展：一个页面、一份清单、一个后端脚本
demo=os.path.join(HOME,'ext-src','demo'); os.makedirs(demo, exist_ok=True)
json.dump({"id":"demo","name":"演示扩展","version":"0.3.0","api":1,
  "tools":[{"id":"demo","title":"演示工具","keywords":["demo"],"height":240,"matches":[{"type":"text","regex":"^ORD-\\d+$","label":"查这个订单"}]},
           {"id":"second","title":"第二个工具","keywords":["demo2"],"entry":"index.html#second"}],
  "permissions":{"dirs":["demo-notes"],"fetch":["example.com"]},
  "backend":{"command":["python3","backend.py"],"mode":"on-demand","idle":1}}, open(os.path.join(demo,'plugin.json'),'w'), ensure_ascii=False)
open(os.path.join(demo,'index.html'),'w').write('<!doctype html><meta charset="utf-8"><script src="/__pocket.js"></script><body><h1 id="t">demo</h1><script>pocket.onEnter(c=>{document.getElementById("t").textContent=c.tool+":"+c.input})</script>')
open(os.path.join(demo,'backend.py'),'w').write('import sys, json, os\nfor line in sys.stdin:\n    req = json.loads(line)\n    if req["method"] == "fail":\n        print(json.dumps({"id": req["id"], "error": "故意失败"}), flush=True)\n    else:\n        print(json.dumps({"id": req["id"], "result": {"echo": req["params"], "pid": os.getpid(), "plugin": os.environ.get("POCKET_PLUGIN_ID")}}), flush=True)\n')
import shutil, zipfile
zpath=os.path.join(HOME,'demo-0.3.0.zip')
with zipfile.ZipFile(zpath,'w') as z:
    for n in os.listdir(demo): z.write(os.path.join(demo,n), 'demo/'+n)   # 包里多套一层文件夹，也要能装

check('一开始没有装任何扩展包', 'demo' not in installed() and 'pet' not in installed())
info=js('mygo.call("Extensions.Install",%s)' % json.dumps(zpath)) or {}
check('从 zip 安装扩展', info.get('id')=='demo' and info.get('version')=='0.3.0' and info.get('tools')==['演示工具','第二个工具'] and info.get('backend') is True and os.path.exists(os.path.join(HOME,'plugins','demo','plugin.json')), info)
bad=os.path.join(HOME,'evil.zip')
with zipfile.ZipFile(bad,'w') as z: z.writestr('../../escaped.txt','x'); z.writestr('plugin.json','{}')
err=None
try: js('mygo.call("Extensions.Install",%s)' % json.dumps(bad))
except RuntimeError as e: err=str(e)
check('路径不安全的包装不上', err is not None and '不安全' in err and not os.path.exists(os.path.join(HOME,'escaped.txt')), err)

show(); typed('demo 带进来的字'); wait(0.4); r=rows(); check('扩展的工具出现在搜索里', r[:1]==['演示工具'], r[:3])
press('Enter'); wait(0.8)
ok=wait_for('!!window.__pluginEval', 5) and wait_for('window.__pluginEval("!!(window.pocket&&pocket.context)")', 8)
check('打开扩展页面，宿主接口就绪', ok)
c=ext_eval('pocket.context') or {}
check('进入时带上了工具名和输入的内容', c.get('tool')=='demo' and c.get('input')=='带进来的字' and c.get('plugin')=='demo' and c.get('platform')=='darwin', c)
check('页面的进入回调被调用', ext_eval('document.getElementById("t").textContent')=='demo:带进来的字')
check('外观属性传给了扩展页面', ext_eval('document.documentElement.getAttribute("data-theme")') in ('light','dark'))
# 文件：私有目录不用声明，声明过的用户目录可以用，其余的拒绝
p=ext_eval('pocket.fs.createFile("", "", "a.txt", "你好")')
check('私有目录读写', p=='a.txt' and ext_eval('pocket.fs.read("", "a.txt")')=='你好' and os.path.exists(os.path.join(HOME,'data','plugins','demo-files','a.txt')), p)
ext_eval('pocket.fs.write("demo-notes", "x.md", "# hi")')
check('声明过的用户目录可以读写', open(os.path.join(HOME,'demo-notes','x.md')).read()=='# hi')
e1=ext_error('pocket.fs.tree("notes")'); e2=ext_error('pocket.fs.read("", "../../config.json")'); e3=ext_error('pocket.fs.write("commands", "x.sh", "rm -rf")')
check('没声明的目录、跳出目录的路径、应用自己的目录都被拒绝', all(x is not None for x in (e1,e2,e3)) and '没有声明' in e1, (e1,e2,e3))
e4=ext_error('pocket.fetch("https://not-declared.example.org/")'); e5=ext_error('pocket.fetch("http://127.0.0.1:1/")'); e6=ext_error('pocket.runner.languages()')
check('没声明的域名、本机地址、没声明的代码运行权限都被拒绝', all(x is not None and '没有声明' in x for x in (e4,e5,e6)), (e4,e5,e6))
ext_eval('pocket.storage.set("k", {"n": 1})'); check('扩展自己的存储', ext_eval('pocket.storage.get("k")')=={'n':1})
# 后端进程：按需拉起、闲置自动关、再调用重新拉起
check('没调用过后端时进程没有启动', js('mygo.call("E2E.BackendRunning","demo")') is False)
b1=ext_eval('pocket.backend.call("echo", "hi", 2)') or {}
check('调用后端程序', b1.get('echo')==['hi',2] and b1.get('plugin')=='demo' and js('mygo.call("E2E.BackendRunning","demo")') is True, b1)
b2=ext_eval('pocket.backend.call("echo")') or {}
check('接着调用用的是同一个进程', b2.get('pid')==b1.get('pid'), (b1.get('pid'), b2.get('pid')))
check('后端报的错原样传回页面', '故意失败' in (ext_error('pocket.backend.call("fail")') or ''))
wait(2.4)
check('闲置后进程自动关掉，不占资源', js('mygo.call("E2E.BackendRunning","demo")') is False)
b3=ext_eval('pocket.backend.call("echo")') or {}
check('再调用时重新拉起', b3.get('pid') and b3.get('pid')!=b1.get('pid') and js('mygo.call("E2E.BackendRunning","demo")') is True, b3)
press('Escape'); wait(0.3)
# 带入内容匹配
js('mygo.call("E2E.Summon","ORD-12345")'); wait(0.9)
r=rows(); subs=js('[...document.querySelectorAll(".pk-row")].map(r=>(r.querySelector(".pk-row-subtitle")||{}).innerText||"")') or []
check('选中的文字符合规则时，扩展出现在候选里', '演示工具' in r and '查这个订单' in subs, (r[:5], subs[:5]))
press('Backspace'); wait(0.3); typed('')
# 停用：搜不到，后端被结束；卸载：文件夹没了
js('mygo.call("Extensions.SetEnabled","demo",false)'); wait(0.6)
typed('demo'); wait(0.4); r=rows()
check('停用后搜不到，后端进程被结束', '演示工具' not in r and js('mygo.call("E2E.BackendRunning","demo")') is False and installed()['demo']['enabled'] is False, r[:3])
js('mygo.call("Extensions.SetEnabled","demo",true)'); wait(0.6); typed('demo2'); wait(0.4); r=rows()
check('启用后回来了，一个扩展可以有多个工具', r[:1]==['第二个工具'], r[:3])
js('mygo.call("Extensions.Uninstall","demo",false)'); wait(0.6); typed('demo'); wait(0.4); r=rows()
check('卸载后文件夹删掉，存的设置按选择保留', '演示工具' not in r and not os.path.exists(os.path.join(HOME,'plugins','demo')) and os.path.exists(os.path.join(HOME,'data','plugins','demo.json')) and os.path.exists(os.path.join(HOME,'demo-notes','x.md')), r[:3])
typed('')

# --- 桌面宠物：现在是一个扩展包
petzip=os.path.join(EXT,'pet-1.0.0.zip')
if not os.path.exists(petzip):
    check('找到宠物扩展包', False, petzip)
else:
    info=js('mygo.call("Extensions.Install",%s)' % json.dumps(petzip)) or {}
    check('安装宠物扩展', info.get('id')=='pet' and info.get('backend') is False and window_by('float.html') is None, info)
    typed('宠物'); wait(0.4); r=rows(); check('搜索框里能找到它', '桌面宠物' in r[:2], r[:3])
    press('Enter'); wait(2.5)
    pw=window_by('float.html'); check('回车后出现悬浮窗', pw is not None and not visible())
    if pw:
        pid=pw['id']
        ok=wait_for('!!window.__pluginEval', 6, pid) and wait_for('window.__pluginEval("!!(window.__pet&&window.__pet.game())")', 12, pid)
        check('3D 场景和存档加载出来', ok)
        g=ext_eval('window.__pet.game()', pid) or {}
        check('新领养：四项状态、等级、金币，当天签到领了见面礼', g.get('level')==1 and g.get('days')==1 and g.get('coins',0)>=45 and all(0<g.get(k,0)<=100 for k in ['hunger','mood','energy','clean']), g)
        wait(1.0); shot('pet', pid)
        h0=g['hunger']; ext_eval('window.__pet.feed("riceball");1', pid); wait(0.6)
        g=ext_eval('window.__pet.game()', pid); act=ext_eval('window.__pet.pose().action', pid)
        check('喂食：饱腹上升、背包减少、做出吃东西的动作', g['hunger']>h0 and g['food'].get('riceball')==0 and act=='eat', (g['hunger'], act))
        ext_eval('window.__pet.play("pet");1', pid); wait(0.4)
        check('抚摸：开心地跳', ext_eval('window.__pet.pose().action', pid)=='happy')
        s0=js('[innerWidth,innerHeight]', pid)
        ext_eval('document.querySelector(".pet-root").dispatchEvent(new MouseEvent("contextmenu",{bubbles:true,cancelable:true}));1', pid); wait(0.9)
        s1=js('[innerWidth,innerHeight]', pid)
        check('右键打开面板，窗口变大', ext_eval('!!document.querySelector(".pet-panel")', pid) and s1[1]>s0[1]+150, (s0,s1))
        shot('pet-panel', pid)
        ext_eval('[...document.querySelectorAll(".pet-tabs button")].find(b=>b.innerText=="商店").click();1', pid); wait(0.4)
        c0=ext_eval('window.__pet.game().coins', pid)
        ext_eval('[...document.querySelectorAll(".pet-shop > div")].find(d=>d.innerText.includes("苹果")).querySelector("button").click();1', pid); wait(0.4)
        g=ext_eval('window.__pet.game()', pid)
        check('商店：买苹果扣金币、进背包', g['coins']==c0-3 and g['food']['apple']==3, (c0, g['coins']))
        ext_eval('document.querySelector(".pet-close").click();1', pid); wait(0.8)
        check('收起面板，窗口变回去', js('[innerWidth,innerHeight]', pid)[1]<s1[1])
        m1=ext_eval('pocket.window.move(40,0)', pid); m2=ext_eval('pocket.window.move(-40,0)', pid)
        check('可以在屏幕范围里走动', m1 and m2 and m1['x']-m2['x']==40, (m1,m2))
        wait(0.4)
        saved=os.path.join(HOME,'data','plugins','pet.json')
        check('存档在扩展自己的存储里', os.path.exists(saved) and json.load(open(saved)).get('state',{}).get('stats',{}).get('fed')==1)
        ext_eval('pocket.window.close();1', pid); wait(1.0)
        check('收起来：窗口关闭', window_by('float.html') is None)
        show(); typed('宠物'); press('Enter'); wait(2.5)
        pw=window_by('float.html')
        ok=pw and wait_for('!!window.__pluginEval', 6, pw['id']) and wait_for('window.__pluginEval("!!(window.__pet&&window.__pet.game())")', 12, pw['id'])
        g=ext_eval('window.__pet.game()', pw['id']) if ok else {}
        check('再叫出来接着养：存档还在，当天不重复签到', ok and g.get('stats',{}).get('fed')==1 and g.get('days')==1 and g['food'].get('apple')==3, g)
        js('mygo.call("Extensions.SetEnabled","pet",false)'); wait(1.0)
        check('停用扩展：悬浮窗跟着关掉', window_by('float.html') is None)
        js('mygo.call("Extensions.SetEnabled","pet",true)'); wait(2.2)
        check('重新启用：上次开着的悬浮窗回来了', window_by('float.html') is not None)
        # 桌宠只有一个工具：道具库里关掉它的卡片 = 停用整个扩展（以前只是从搜索里藏起来，悬浮窗还在桌面上）
        js('mygo.call("Catalog.SetEnabled","plugins:pet",false)'); wait(1.0)
        cfgv=js('mygo.call("Settings.Get").then(v=>v.config)') or {}
        it=next((x for x in (js('mygo.call("Catalog.Items")') or []) if x['id']=='plugins:pet'), {})
        check('道具库关掉单工具扩展的卡片：整个扩展停用，悬浮窗关掉', 'pet' in cfgv.get('disabledPlugins',[]) and 'plugins:pet' not in cfgv.get('disabled',[]) and window_by('float.html') is None, (cfgv.get('disabledPlugins'), cfgv.get('disabled')))
        check('卡片还在道具库里，标着扩展已停用', it.get('enabled') is False and it.get('pluginOff') is True and it.get('pluginSingle') is True, it)
        js('mygo.call("Catalog.SetEnabled","plugins:pet",true)'); wait(2.2)
        check('卡片打开：扩展重新启用，悬浮窗回来', 'pet' not in (js('mygo.call("Settings.Get").then(v=>v.config.disabledPlugins)') or []) and window_by('float.html') is not None)
        js('mygo.call("Extensions.Uninstall","pet",true)'); wait(1.0)
        show(); typed('宠物'); wait(0.4); r=rows()
        check('卸载：窗口、文件夹、存档都没了，搜索里也没有', window_by('float.html') is None and not os.path.exists(os.path.join(HOME,'plugins','pet')) and not os.path.exists(saved) and '桌面宠物' not in r, r[:3])
        typed('')

# ================= macOS 的权限状态 =================
if sys.platform=='darwin':
    perms=js('mygo.call("Settings.Permissions")') or {}
    check('权限状态里有辅助功能、屏幕录制、完全磁盘访问和签名情况', all(k in perms for k in ('accessibility','screen','disk','adhoc')), perms)
    doc={d['title']:d for d in (js('mygo.call("Settings.Doctor")') or [])}
    disk=doc.get('完全磁盘访问权限（可选）')
    check('环境检查列出完全磁盘访问权限', disk is not None and (disk['ok'] or disk.get('action')=='disk'), list(doc))
    auto=doc.get('自动化权限')
    check('环境检查列出自动化权限（查的时候不弹框）', auto is not None and (auto['ok'] or auto.get('action')=='automation'), auto)
    check('没有固定签名时说明更新后要重新授权', ('应用签名' in doc)==bool(perms.get('adhoc')), (perms.get('adhoc'), list(doc)))
    r=js('mygo.call("Finder.Search",{query:"pocket-e2e-nothing-matches-this",kind:"all",scope:"home",limit:5})') or {}
    check('搜索结果在缺少磁盘权限时带提示', r.get('engine')=='spotlight' and (r.get('hint')=='disk')==(not perms.get('disk')), (r.get('engine'), r.get('hint'), perms.get('disk')))

# --- 直达快捷键：功能和模块都能搜到；模块显示名字；同一个组合键不能给两项
found=[t['id'] for t in (js('mygo.call("Settings.SearchCommands","翻译")') or [])]
check('添加快捷键时能搜到内置功能', 'features:translate' in found, found[:8])
found=[t['id'] for t in (js('mygo.call("Settings.SearchCommands","计算器")') or [])]
check('添加快捷键时能搜到内置模块', 'module:calc' in found, found[:8])
check('没有页面也没有前缀的模块搜不到（按了也没东西可开）', 'module:apps' not in [t['id'] for t in (js('mygo.call("Settings.SearchCommands","应用搜索")') or [])])
err=js('mygo.call("Catalog.SetHotkey","module:calc","Ctrl+Alt+Shift+F9",false,"")'); wait(0.4)
t=(js('mygo.call("Settings.ResolveCommands",["module:calc"])') or [{}])[0]
check('模块的快捷键显示模块的名字', not err and t.get('title')=='计算器', (err, t))
err=js('mygo.call("Catalog.SetHotkey","features:regex","ctrl+alt+shift+f9",false,"")'); wait(0.3)
hk=js('mygo.call("Settings.Get").then(v=>v.config.hotkeys)') or {}
check('同一个组合键给第二项：不保存，提示和谁重复（不分大小写）', '计算器' in (err or '') and 'features:regex' not in hk, (err, hk))
err=js('mygo.call("Catalog.SetHotkey","features:regex","Ctrl+Alt+Shift+F12",false,"")')
check('和唤出快捷键重复也会提示', '唤出' in (err or ''), err)
cfgp=os.path.join(HOME,'config.json'); cfg=json.load(open(cfgp)); cfg['hotkeys']['features:regex']='Ctrl+Alt+Shift+F9'
json.dump(cfg, open(cfgp,'w'), ensure_ascii=False, indent=2); wait(1.0)
errs=js('mygo.call("Settings.Get").then(v=>v.hotkeyErrors||{})') or {}
check('手改配置撞了：后注册的那一项带着“重复”的提示', '同一个快捷键' in errs.get('module:calc','') and not errs.get('features:regex'), errs)
js('mygo.call("Catalog.SetHotkey","features:regex","",false,"")'); js('mygo.call("Catalog.SetHotkey","module:calc","",false,"")'); wait(0.3)

# ================= 道具库：设置窗口里的一个分区 =================
js('mygo.call("Settings.OpenCatalog")', panel_id()); wait(1.6)
check('没有单独的道具库窗口了', window_by('catalog.html') is None)
cw=window_by('settings.html'); check('道具库在设置窗口里打开', cw is not None and texts('.st-nav.is-active span', cw['id'])==['道具库'], cw and texts('.st-nav.is-active span', cw['id']))
if cw:
    n=js('document.querySelectorAll(".ct-item").length', cw['id']); check('道具库列出全部功能', n and n>35, n)
    op=js('getComputedStyle(document.querySelector(".ct-item")).opacity', cw['id']); check('道具库的条目是可见的', op=='1', op)
    cats=texts('.ct-chips .ct-chip span', cw['id']); check('分类在顶上排成一行，只列纯粹工具类', '效率工具' in cats and '开发工具' in cats and '扩展' in cats and '系统指令' in cats and '网页搜索' not in cats, cats)
    navs=texts('.st-nav span', cw['id']); check('侧栏里有道具库和扩展，底下不再有单独的入口', '道具库' in navs and '扩展' in navs and not js('!!document.querySelector(".st-catalog-btn")', cw['id']), navs)
    upd=js('mygo.call("Extensions.UpdateCount")', cw['id']) or 0
    badge=texts('.st-nav-badge', cw['id'])
    check('「扩展」上的角标是可以更新的扩展个数', badge==([str(upd)] if upd else []), (upd, badge))
    shot('catalog', cw['id'])
    fill('.ct-search input', 'md5', cw['id']); wait(0.3)
    found=texts('.ct-item b', cw['id']); check('道具库按关键词搜索', '哈希计算' in found, found)
    js('[...document.querySelectorAll(".ct-chips .ct-chip")].find(b=>b.innerText.includes("开发工具")).click();1', cw['id']); wait(0.3)
    fill('.ct-search input', '', cw['id']); wait(0.3)
    check('按分类筛选', all(c=='开发工具' for c in texts('.ct-section h2', cw['id'])))
    js('mygo.call("Catalog.SetHotkey","features:regex","Ctrl+Alt+Shift+F8",false,"")', cw['id'])
    js('mygo.call("Catalog.SetEnabled","features:regex",false)', cw['id']); wait(0.4)
    show(); typed('regex'); check('停用后搜不到', '正则测试' not in rows())
    js('mygo.call("Launcher.Hide")'); wait(0.3)
    js('mygo.call("E2E.Hotkey","features:regex")'); wait(0.8)
    check('停用后快捷键不再打开它', not visible())
    try:
        js('mygo.call("Catalog.Open","features:regex")', cw['id']); opened=True
    except RuntimeError:
        opened=False
    check('停用后从道具库也打不开', not opened)
    js('mygo.call("Catalog.SetEnabled","features:regex",true)', cw['id']); wait(0.4)
    show(); typed('regex'); check('重新启用', '正则测试' in rows())
    js('mygo.call("Launcher.Hide")'); wait(0.3)
    js('mygo.call("E2E.Hotkey","features:regex")'); wait(0.8)
    check('重新启用后快捷键又能用了', visible() and js('!!document.querySelector(".pk-feature")'))
    press('Escape'); wait(0.2)
    # --- 功能下的命令：收在功能那一行，跟着它的开关
    cid=cw['id']
    row=lambda i: '[data-item="features:%s"]' % i
    def subs(): return js('[...document.querySelectorAll("[data-owner]")].map(e=>e.dataset.item.slice(9))', cid)
    def fold(i): js('document.querySelector(%s).click();1' % json.dumps(row(i)+' .ct-fold'), cid); wait(0.3)
    def off(i, v): js('mygo.call("Catalog.SetEnabled","features:%s",%s)' % (i, 'false' if v else 'true'), cid); wait(0.5)
    js('document.querySelector(".ct-chips .ct-chip").click();1', cid); fill('.ct-search input', '', cid); wait(0.3)
    check('命令平时收在功能下面，不单独占一行', js('document.querySelector(%s).innerText' % json.dumps(row('reader')+' .ct-fold'), cid).startswith('3 个命令') and js('!!document.querySelector(%s)' % json.dumps(row('ocr')+' .ct-fold'), cid) and subs()==[], subs())
    fold('reader'); check('点开列出全部命令', subs()==['reader-stealth','reader-boss','reader-autopage'], subs())
    js('document.querySelector(%s).scrollIntoView({block:"center"});1' % json.dumps(row('reader')), cid); wait(0.3); shot('catalog-commands', cid)
    fold('reader'); check('再点收起', subs()==[], subs())
    fill('.ct-search input', '老板键', cid); wait(0.3)
    check('搜到的是命令：露出所属的功能和命中的那一个', subs()==['reader-boss'] and js('!!document.querySelector(%s)' % json.dumps(row('reader')), cid), subs())
    fill('.ct-search input', '', cid); wait(0.2)
    stealth=lambda: next((w for w in windows() if 'm=stealth' in (w.get('url') or '')), None)
    off('reader-autopage', True)
    js('mygo.call("E2E.Hotkey","features:reader-stealth")', cid); wait(1.4)
    check('摸鱼小窗打开了', stealth() is not None, windows())
    off('reader', True); wait(0.5); fold('reader')
    check('停用摸鱼阅读：小窗关掉', stealth() is None)
    check('它的命令的开关跟着灰掉', js('[...document.querySelectorAll("[data-owner] .ui-toggle")].map(e=>e.disabled)', cid)==[True]*3)
    js('mygo.call("E2E.Hotkey","features:reader-stealth")', cid); wait(1.0)
    check('小窗命令的快捷键不再响应', stealth() is None)
    show(); typed('摸鱼小窗'); check('它的命令也搜不到', '摸鱼小窗' not in rows(), rows()); typed('')
    off('reader', False)
    state={x['id'][9:]:x['enabled'] for x in js('mygo.call("Catalog.Items")', cid) if x.get('owner')=='features:reader'}
    check('重新启用：各个命令还是原来的开关状态', state=={'reader-stealth':True,'reader-boss':True,'reader-autopage':False}, state)
    off('reader-autopage', False)
    show(); typed('摸鱼小窗'); check('又能搜到了', '摸鱼小窗' in rows(), rows()); typed('')
    off('ocr', True); show(); typed('截图识别'); check('停用文字识别：截图识别的几个命令一起停', not [r for r in rows() if r.startswith('截图识别')], rows()); typed('')
    off('ocr', False)
    # 老板键只有一份
    conf=lambda: js('mygo.call("Settings.Get").then(v=>v.config)', cid)
    boss0=conf()['reader']['bossKey']
    js('mygo.call("Catalog.SetHotkey","features:reader-boss","Ctrl+Alt+Shift+F6",false,"")', cid); wait(0.4); c=conf()
    check('道具库里改的就是老板键', c['reader']['bossKey']=='Ctrl+Alt+Shift+F6' and 'features:reader-boss' not in c['hotkeys'], (c['reader']['bossKey'], c['hotkeys']))
    found=[t['id'] for t in (js('mygo.call("Settings.SearchCommands","隐藏/显示阅读器")', cid) or [])]
    check('添加快捷键时老板键只列一条', found.count('reader-boss')==1 and 'features:reader-boss' not in found, found)
    cfgp=os.path.join(HOME,'config.json'); cfg=json.load(open(cfgp)); cfg['hotkeys']['features:reader-boss']='Ctrl+Alt+Shift+F5'
    json.dump(cfg, open(cfgp,'w'), ensure_ascii=False, indent=2); wait(1.2)
    n=js('document.querySelectorAll(".ct-old-key button").length', cid)
    check('以前绑过两个不同的：道具库里露出来让用户选', n==2, n)
    js('document.querySelector(".ct-old-key").scrollIntoView({block:"center"});1', cid); wait(0.3); shot('catalog-old-key', cid)
    js('document.querySelectorAll(".ct-old-key button")[1].click();1', cid); wait(0.6); c=conf()
    check('选了一个，另一个就去掉', c['reader']['bossKey']=='Ctrl+Alt+Shift+F5' and 'features:reader-boss' not in c['hotkeys'] and js('document.querySelectorAll(".ct-old-key").length', cid)==0, (c['reader']['bossKey'], c['hotkeys']))
    js('mygo.call("Settings.SetHotkey","reader-boss",%s)' % json.dumps(boss0), cid); wait(0.3)
    js('mygo.call("Launcher.Hide")'); wait(0.3)
    js('mygo.call("Catalog.SetHotkey","features:regex","",false,"")', cw['id'])
    # 多工具扩展里只关一个工具：只停这一个，扩展本身照常
    js('mygo.call("Catalog.SetEnabled","plugins:editors/diff",false)', cw['id']); wait(0.6)
    cfgv=js('mygo.call("Settings.Get").then(v=>v.config)') or {}
    show(); typed('文本对比'); r=rows(); typed('scratch'); r2=rows()
    check('多工具扩展只关一个工具：这个搜不到，同扩展的其他工具还在', 'plugins:editors/diff' in cfgv.get('disabled',[]) and 'editors' not in cfgv.get('disabledPlugins',[]) and '文本对比' not in r and '代码草稿' in r2, (r[:3], r2[:3]))
    js('mygo.call("Catalog.SetEnabled","plugins:editors/diff",true)', cw['id']); wait(0.6)
    typed('文本对比'); check('重新打开这个工具', '文本对比' in rows())
    # 多工具扩展整个停用：卡片照样列出来，标着扩展已停用；打开其中一张就是把扩展打开
    js('mygo.call("Extensions.SetEnabled","editors",false)', cw['id']); wait(0.8)
    eds=[x for x in (js('mygo.call("Catalog.Items")', cw['id']) or []) if x.get('plugin')=='editors']
    check('停用的扩展在道具库里还在，标着扩展已停用', len(eds)==3 and all(x.get('pluginOff') and not x.get('enabled') for x in eds), [(x['id'], x.get('pluginOff'), x.get('enabled')) for x in eds])
    js('mygo.call("Catalog.SetEnabled","plugins:editors/notes",true)', cw['id']); wait(1.0)
    cfgv=js('mygo.call("Settings.Get").then(v=>v.config)') or {}
    eds=[x for x in (js('mygo.call("Catalog.Items")', cw['id']) or []) if x.get('plugin')=='editors']
    check('打开停用扩展的一张卡片：整个扩展重新启用', 'editors' not in cfgv.get('disabledPlugins',[]) and all(x.get('enabled') for x in eds), cfgv.get('disabledPlugins'))
    typed('')
    # 道具库和扩展互相跳：卡片上的扩展名 → 扩展分区定位到它；扩展的「包含」→ 道具库只看它的工具
    js('mygo.call("Launcher.Hide")'); wait(0.2)
    cid=cw['id']
    fill('.ct-search input', '文本对比', cid); wait(0.4)
    js('document.querySelector(".ct-item .ct-source").click();1', cid); wait(1.0)
    check('条目上点扩展名：跳到扩展分区，定位到这个扩展', texts('.st-nav.is-active span', cid)==['扩展'] and js('document.querySelector(".ct-ext.is-focus")?.dataset.ext', cid)=='editors', (texts('.st-nav.is-active span', cid), js('document.querySelector(".ct-ext.is-focus")?.dataset.ext', cid)))
    js('document.querySelector(".ct-ext.is-focus .ct-ext-tools .ct-source").click();1', cid); wait(0.9)
    check('扩展里点「包含」的工具：直接打开该扩展工具', visible() and wait_for('!!document.querySelector("iframe.pk-frame")', 3))
    press('Escape'); js('mygo.call("Launcher.Hide")'); wait(0.3)
    js('document.querySelector(".ct-ext.is-focus .ct-ext-catalog-btn").click();1', cid); wait(0.8)
    shown={x.split('\n')[0] for x in texts('.ct-item b', cid)}
    check('扩展里点「关键词与快捷键」：回到道具库，只看这个扩展的工具', texts('.st-nav.is-active span', cid)==['道具库'] and len(texts('.ct-filters .is-filter', cid))==1 and shown=={'文本对比','代码草稿','Markdown 笔记'}, (texts('.st-nav.is-active span', cid), shown))
    shot('catalog-plugin-filter', cid)
    js('document.querySelector(".ct-filters .is-filter").click();1', cid); wait(0.3)
    fill('.ct-search input', '时间戳', cid); wait(0.3)
    js('(()=>{const s=[...document.querySelectorAll(".ct-section")].find(s=>s.querySelector("h2")?.innerText==="脚本命令");s.querySelector(".ct-home").click();return 1})()', cid); wait(0.6)
    check('分类旁边的「管理」跳到对应的脚本命令设置', texts('.st-nav.is-active span', cid)==['脚本命令'], texts('.st-nav.is-active span', cid))
    js('mygo.call("Launcher.OpenSettings","catalog")', panel_id()); wait(0.8)
    show()

    # --- 关键词和前缀：可以改、可以有多个，重复了有提示
    cid=cw['id']
    def item(i): return next((x for x in (js('mygo.call("Catalog.Items")', cid) or []) if x['id']==i), {})
    def call_err(code):
        try:
            js(code, cid); return None
        except RuntimeError as e:
            return str(e)
    base=js('mygo.call("Catalog.Conflicts")', cid) or {}
    check('默认的关键词互不重复', base=={}, base)
    js('mygo.call("Catalog.SetKeywords","features:json",["jj","格式化"])', cid); wait(0.5)
    it=item('features:json'); check('关键词可以改成自己的，可以有多个', it.get('keywords')==['jj','格式化'] and it.get('customKeywords') is True and 'json' in it.get('defaultKeywords',[]), it)
    typed('jj'); r=rows(); check('新关键词马上生效', r[:1]==['JSON 工具'], r[:3])
    typed('格式化'); r=rows(); check('第二个关键词也生效', r[:1]==['JSON 工具'], r[:3])
    typed('jj [1,2]'); wait(0.3); sub=js('document.querySelector(".pk-row.is-selected .pk-row-subtitle")?.innerText||""') or ''
    check('新关键词后面跟内容：带着内容打开', rows()[:1]==['JSON 工具'] and '带入' in sub, (rows()[:2], sub))
    js('mygo.call("Catalog.SetKeywords","features:regex",["JJ","re"])', cid); wait(0.5)
    cf=js('mygo.call("Catalog.Conflicts")', cid) or {}
    check('两项用了同一个关键词：两边都提示（不分大小写）', [c['with'] for c in cf.get('features:json',[])]==[['正则测试']] and [c['with'] for c in cf.get('features:regex',[])]==[['JSON 工具']], cf)
    js('mygo.call("Catalog.SetKeywords","module:calc",["=","算"])', cid); wait(0.5)
    check('内置模块可以有多个前缀', item('module:calc').get('prefix')=='= 算', item('module:calc'))
    typed('算 1+2'); wait(0.4); alt=rows(); typed('=1+2'); wait(0.4)
    check('第二个前缀和第一个进的是同一个模块', alt[:1]==['3'] and rows()[:1]==['3'], (alt[:3], rows()[:3]))
    js('mygo.call("Catalog.SetKeywords","module:shell",[">","jj"])', cid); wait(0.5)
    cf=js('mygo.call("Catalog.Conflicts")', cid) or {}
    check('模块前缀和功能的关键词重复也会提示', any(c['keyword']=='jj' for c in cf.get('module:shell',[])), cf.get('module:shell'))
    bad=call_err('mygo.call("Catalog.SetKeywords","features:json",["a b"])')
    check('关键词里不能有空格', bad is not None and '空格' in bad, bad)
    bad=call_err('mygo.call("Catalog.SetKeywords","scripts:示例/时间戳",["x"])')
    check('脚本的关键词写在脚本里，不在这里改', bad is not None, bad)
    js('mygo.call("Catalog.ResetKeywords","module:shell")', cid); js('mygo.call("Catalog.ResetKeywords","module:calc")', cid); js('mygo.call("Catalog.ResetKeywords","features:regex")', cid); wait(0.5)
    check('恢复默认', item('module:shell').get('prefix')=='>' and item('features:regex').get('customKeywords') is not True and (js('mygo.call("Catalog.Conflicts")', cid) or {})=={}, js('mygo.call("Catalog.Conflicts")', cid))
    # 界面：卡片上点“关键词”，在输入框里加一个
    fill('.ct-search input', 'JSON 工具', cid); wait(0.4)
    js('(()=>{const c=[...document.querySelectorAll(".ct-item")].find(c=>c.querySelector("b").innerText==="JSON 工具");(c.querySelector(".ct-tags-inline")||[...c.querySelectorAll(".ct-actions .ui-btn")].find(b=>b.innerText.includes("关键词"))).click();return 1})()', cid); wait(0.4)
    check('卡片上可以打开关键词编辑', texts('.ct-words .ct-word', cid)==['jj','格式化'], texts('.ct-words .ct-word', cid))
    js('(()=>{const i=document.querySelector(".ct-word-input");Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,"value").set.call(i,"re");i.dispatchEvent(new Event("input",{bubbles:true}));return 1})()', cid); wait(0.2)
    js('document.querySelector(".ct-word-input").dispatchEvent(new KeyboardEvent("keydown",{key:"Enter",bubbles:true,cancelable:true}));1', cid); wait(0.8)
    check('在编辑框里加一个关键词', texts('.ct-words .ct-word', cid)==['jj','格式化','re'], texts('.ct-words .ct-word', cid))
    check('加的词和别人重复：编辑框里和卡片上都标出来', 're' in ''.join(texts('.ct-words-warn', cid)) and '正则测试' in ''.join(texts('.ct-words-warn', cid)) and len(texts('.ct-tag.is-conflict', cid))>=1 and len(texts('.ct-conflict-bar', cid))==1, (texts('.ct-words-warn', cid), texts('.ct-tag.is-conflict', cid)))
    shot('catalog-keywords', cid)
    js('[...document.querySelectorAll(".ct-words-foot .ui-btn")].find(b=>b.innerText.includes("恢复默认")).click();1', cid); wait(0.8)
    check('编辑框里点恢复默认', 'json' in texts('.ct-words .ct-word', cid) and len(texts('.ct-conflict-bar', cid))==0, texts('.ct-words .ct-word', cid))
    fill('.ct-search input', '', cid); wait(0.2)
    # 搜索框里的入口：「扩展商店」直接到商店页，「道具库」回到卡片
    show(); typed('kzsd'); r=rows(); check('搜 kzsd 找到扩展商店', r[:1]==['扩展商店'], r[:3])
    press('Enter'); wait(1.0)
    on=''.join(texts('.st-segmented button.is-on', cid))
    check('扩展商店：设置窗口切到扩展分区的商店页', texts('.st-nav.is-active span', cid)==['扩展'] and '商店' in on, (texts('.st-nav.is-active span', cid), on))
    shot('settings-extensions-store', cid)
    show(); typed('djk'); r=rows(); check('搜 djk 找到道具库', r[:1]==['道具库'], r[:3])
    press('Enter'); wait(1.0)
    check('道具库命令：设置窗口切回道具库', texts('.st-nav.is-active span', cid)==['道具库'] and (js('document.querySelectorAll(".ct-item").length', cid) or 0)>35, texts('.st-nav.is-active span', cid))
    js('setTimeout(()=>mygo.call("Windows.Control","close",0),30);1', cw['id']); wait(0.4)

# 设置：14 项扁平直达侧栏与左上角设置搜索
js('mygo.call("Launcher.OpenSettings","translate")', panel_id()); wait(1.4)
st=window_by('settings.html')
if st:
    check('设置里有独立的翻译分区', '翻译服务' in (js('document.querySelector(".st-content")?.innerText||""', st['id']) or ''))
    svc=lambda: js('[...document.querySelectorAll(".st-svc")].map(e=>e.dataset.service).join()', st['id'])
    check('离线词库和翻译服务都列出来', js('document.querySelectorAll(".st-dict").length', st['id'])==4 and svc()=='claude,openai,youdao,baidu', svc())
    js('document.querySelector("[data-service=youdao] .st-svc-order button").click();1', st['id']); wait(0.4)
    check('翻译服务可以调整优先级', svc()=='claude,youdao,openai,baidu', svc())
    # 在自己的设置窗口里选中一段文字，用辅助功能接口读回来（只读，不发按键）
    js('(()=>{const b=document.querySelector("[data-service=claude] .st-svc-name");if(b.getAttribute("aria-expanded")!=="true")b.click();return 1})()', st['id']); wait(0.4)
    js('(()=>{const i=[...document.querySelectorAll(".st-input.is-mono")].find(x=>x.value);i.focus();i.select();return i.value})()', st['id']); wait(0.5)
    ax=js('mygo.call("E2E.Selection")', st['id']) or {}
    if ax.get('trusted'):
        check('通过辅助功能读到选中的文字', ax.get('ok') and ax.get('text')=='claude-opus-5-5', ax)
    else:
        print('    没有辅助功能权限，跳过读取选中文字的检查')
    sid=st['id']
    def active(): return texts('.st-nav.is-active > span', sid)
    def content(): return js('document.querySelector(".st-content")?.innerText||""', sid) or ''
    def goto(sec, w=0.9):
        js('mygo.call("Launcher.OpenSettings",%s)' % json.dumps(sec), panel_id()); wait(w)
    def has(sel): return js('!!document.querySelector(%s)' % json.dumps(sel), sid)
    # --- 侧栏分成 4 组 14 项扁平直达，仅「扩展」内部保留 Tab
    check('侧栏分组', texts('.st-nav-group', sid)==['道具与扩展','搜索与自定义','服务与诊断'], texts('.st-nav-group', sid))
    navs=texts('.st-nav > span', sid)
    check('侧栏 14 项扁平直达', navs==['通用','外观','快捷键','道具库','扩展','搜索来源','网页搜索','文本片段','脚本命令','翻译','文字识别','语音朗读','日志','关于'], navs)
    # --- 翻译、文字识别、语音朗读各自独立成页（无二级 Tab）
    goto('ocr')
    check('文字识别独立分区（无二级 Tab）', active()==['文字识别'] and '截图识别文字' in content() and not has('.st-section-tabs'), (active(), content()[:60]))
    goto('speech')
    check('语音朗读独立分区（兼容 speech 深链）', active()==['语音朗读'] and '朗读用什么声音' in content() and not has('.st-section-tabs'), (active(), content()[:60]))
    # --- 左上角设置搜索：按叶级关键词定位并高亮具体设置行
    fill('.st-sidebar-search input', 'kokoro', sid); wait(0.3)
    check('左上角设置搜索能按叶级关键词找到对应设置项', '语音朗读' in ''.join(texts('.st-search-hit-sec', sid)), texts('.st-search-hit-title', sid))
    js('document.querySelector(".st-search-hit-item").click();1', sid); wait(0.5)
    check('点设置搜索结果：跳到对应分区并高亮该行', '朗读用什么声音' in content() and has('.is-search-hit'), content()[:60])
    js('document.querySelector(".st-sidebar-search-clear").click();1', sid); wait(0.2)
    check('清空设置搜索恢复侧栏 14 项目录', active()==['语音朗读'] and len(texts('.st-nav > span', sid))==14)
    # --- 搜索来源：独立分区，只列面向用户的 9 个来源；内部来源被关掉时单独列出来、可以恢复；“结果”的设置挪到这里
    goto('modules')
    srcs=texts('.st-table-row .st-module-name .st-row-label', sid)
    check('旧的「功能模块」跳到搜索来源独立分区', active()==['搜索来源'], active())
    check('搜索来源只列 9 个，没有内部来源和 Windows 工具', srcs==['应用搜索','文件搜索','剪贴板历史','文本片段','计算器','路径浏览','命令行','网页搜索','快捷小工具'], srcs)
    check('最多显示、半衰期在搜索来源里', '最多显示' in content() and '半衰期' in content() and '已关闭的内部来源' not in content())
    shot('settings-sources', sid)
    js('mygo.call("Settings.Get").then(v=>{v.config.modules.system.enabled=false;return mygo.call("Settings.Save",v.config)})', sid); wait(1.0)
    check('老配置里关掉的内部来源：单独列出来', '已关闭的内部来源' in content() and '系统' in texts('.st-row .st-row-label', sid), texts('.st-row .st-row-label', sid))
    js('[...document.querySelectorAll(".st-row .st-button")].find(b=>b.innerText.trim()=="恢复").click();1', sid); wait(1.0)
    m=js('mygo.call("Settings.Get").then(v=>v.config.modules.system.enabled)', sid)
    check('点「恢复」重新打开', m is True and '已关闭的内部来源' not in content(), m)
    # --- 网页搜索：开关叫「启用」，自带程序员常用的网站（默认只开搜索引擎），一条可以有几个关键词
    goto('web')
    wrow='(t=>[...document.querySelectorAll(".st-table-row.st-web-grid")].find(r=>r.querySelectorAll("input")[1].value===t))'
    def web_on(title): return js('%s(%s)?.querySelector(".st-toggle")?.getAttribute("aria-checked")' % (wrow, json.dumps(title)), sid)
    def web_cfg(): return js('mygo.call("Settings.Get").then(v=>({web:v.config.web,disabled:v.config.disabled}))', sid) or {}
    def web_keys(title, value):
        js('(()=>{const i=%s(%s).querySelector("input");Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,"value").set.call(i,%s);i.dispatchEvent(new Event("input",{bubbles:true}));return 1})()' % (wrow, json.dumps(title), json.dumps(value)), sid); wait(1.0)
    heads=texts('.st-table-head.st-web-grid span', sid)
    check('网页搜索：开关叫「启用」，另一个叫「列在最后」，不再叫兜底', heads[:1]==['启用'] and '列在最后' in heads and '兜底' not in content(), heads)
    titles=js('[...document.querySelectorAll(".st-table-row.st-web-grid")].map(r=>r.querySelectorAll("input")[1].value)', sid) or []
    check('自带程序员常用的网站', all(t in titles for t in ('Stack Overflow','MDN','npm','PyPI','Go 包','Docker Hub','掘金')) and len(titles)>=20, titles)
    check('默认只开搜索引擎', [web_on(t) for t in ('Google','百度','必应','DuckDuckGo')]==['true']*4 and [web_on(t) for t in ('GitHub','npm','Stack Overflow')]==['false']*3, [web_on(t) for t in ('Google','GitHub','npm')])
    kw=js('%s("Google").querySelector("input").value' % wrow, sid)
    check('Google 的关键词是 g 和 google', kw=='g google', kw)
    show(); typed('npm react'); r=rows()
    check('停用的 npm：npm 不当关键词', not any(x.startswith('在 npm') for x in r), r[:4])
    js('%s("npm").querySelector(".st-toggle").click();1' % wrow, sid); wait(1.0)
    show(); typed('npm react'); r=rows()
    check('打开 npm 后：npm react 直接在 npm 搜', r[:1]==['在 npm 搜索“react”'], r[:3])
    typed('google hello'); r=rows()
    check('另外的关键词也能用', r[:1]==['在 Google 搜索“hello”'], r[:3])
    web_keys('Google', 'g google 谷歌')
    g=next((e for e in web_cfg().get('web',[]) if e['title']=='Google'), {})
    check('关键词写几个，用空格隔开', g.get('key')=='g' and g.get('keys')==['google','谷歌'], g)
    show(); typed('谷歌 你好'); r=rows()
    check('新加的关键词马上能用', r[:1]==['在 Google 搜索“你好”'], r[:3])
    js('%s("百度").querySelectorAll(".st-toggle")[1].click();1' % wrow, sid); wait(1.0)
    bd=next((e for e in web_cfg().get('web',[]) if e['title']=='百度'), {})
    show(); typed('随便搜一句话'); r=rows()
    check('关掉百度的「列在最后」：存下来，输入别的不再列出百度', not bd.get('fallback') and any('Google' in x for x in r) and not any('百度' in x for x in r), (bd, r))
    web_keys('PyPI', 'pip pypi')
    d=web_cfg().get('disabled',[])
    check('改停用那一条的主关键词：仍是停用', 'web:entry:pip' in d and 'web:entry:pypi' not in d and web_on('PyPI')=='false', [x for x in d if x.startswith('web:')])
    shot('settings-web', sid)
    js('mygo.call("Settings.Get").then(v=>{const c=v.config;c.web.find(e=>e.title=="百度").fallback=true;c.disabled.push("web:entry:npm");return mygo.call("Settings.Save",c)})', sid); wait(1.0)
    # --- 禁用全部快捷键：托盘菜单和设置里的开关是同一个，打开后一个全局快捷键都不注册
    def tray_off(): return next((e.get('checked',False) for e in (js('mygo.call("E2E.TrayMenu")', sid) or []) if e['label']=='禁用全部快捷键'), None)
    def keys_now(): return js('mygo.call("E2E.Hotkeys")', sid) or []
    check('托盘菜单有「禁用全部快捷键」，默认不勾', tray_off() is False and 'Ctrl+Alt+Shift+F12' in keys_now(), (tray_off(), keys_now()))
    js('mygo.call("E2E.ClickTray","禁用全部快捷键")', sid); wait(0.8)
    goto('general')
    row='[...document.querySelectorAll(".st-row")].find(r=>r.innerText.includes("禁用全部快捷键"))'
    on=js('%s?.querySelector(".st-toggle")?.getAttribute("aria-checked")' % row, sid)
    check('在托盘里勾上：快捷键全部注销，设置里的开关也打开', tray_off() is True and keys_now()==[] and on=='true' and js('mygo.call("Settings.Get").then(v=>v.config.hotkeysOff)', sid) is True, (tray_off(), keys_now(), on))
    shot('settings-hotkeys-off', sid)
    js('%s.querySelector(".st-toggle").click();1' % row, sid); wait(1.0)
    check('在设置里关掉：快捷键注册回来，托盘的勾也去掉', tray_off() is False and 'Ctrl+Alt+Shift+F12' in keys_now(), (tray_off(), keys_now()))
    goto('hotkeys')
    check('快捷键页顶上也有这个开关', '禁用全部快捷键' in content(), content()[:80])
    # --- 屏蔽的程序：名单上的程序在前台时注销全部全局快捷键，离开前台再注册回来
    goto('hotkeys')
    def keys_now(): return js('mygo.call("E2E.Hotkeys")', sid) or []
    def block_cfg(): return js('mygo.call("Settings.Get").then(v=>v.config.blockApps||[])', sid)
    check('快捷键页有「屏蔽的程序」', '屏蔽的程序' in content(), content()[:100])
    click_text('.st-content .st-button', '从正在运行的程序里选', sid); wait(1.0)
    picked=js('document.querySelectorAll(".st-block-pick .st-found").length', sid) or 0
    soft('列出正在运行的程序', picked>0, picked)
    fill('.st-block-list .st-input', 'TestGame.exe', sid); wait(0.2)
    js('document.querySelector(".st-block-list .st-input").dispatchEvent(new KeyboardEvent("keydown",{key:"Enter",code:"Enter",bubbles:true,cancelable:true}));1', sid); wait(1.0)
    check('写名字回车加进名单', block_cfg()==['TestGame.exe'] and texts('.st-block-item', sid)==['TestGame.exe'], (block_cfg(), texts('.st-block-item', sid)))
    js('mygo.call("E2E.FakeFront","testgame.exe")', sid)
    gone=wait_for('mygo.call("E2E.Hotkeys").then(k=>(k||[]).length===0)', 3.0, sid)
    check('名单上的程序到了前台：快捷键全部注销（不分大小写）', gone, keys_now())
    js('mygo.call("E2E.FakeFront","Finder")', sid)
    back=wait_for('mygo.call("E2E.Hotkeys").then(k=>(k||[]).includes("Ctrl+Alt+Shift+F12"))', 3.0, sid)
    check('它离开前台：快捷键注册回来', back, keys_now())
    js('document.getAnimations().forEach(a=>a.finish());1', sid); shot('settings-block-apps', sid)
    js('mygo.call("E2E.FakeFront","")', sid)
    click('.st-block-item button', sid); wait(1.0)
    check('点 × 移出名单', block_cfg()==[] and texts('.st-block-item', sid)==[], block_cfg())
    # --- 编辑器路径：能直接写、能从找到的编辑器里选、能浏览（浏览会弹系统的选择框，这里不点）
    goto('general')
    def editor_cfg(): return js('mygo.call("Settings.Get").then(v=>v.config.editor||"")', sid)
    def combo_items(): return js('[...document.querySelectorAll(".st-combo-menu .st-combo-item")].map(b=>b.querySelector(".st-combo-name")?.innerText||b.innerText)', sid) or []
    click('.st-combo-btn[aria-label="展开找到的程序"]', sid)
    wait_for('document.querySelectorAll(".st-combo-menu .st-combo-item").length>0', 4.0, sid)
    names=combo_items()
    if sys.platform=='darwin':
        check('编辑器下拉框列出找到的编辑器（系统自带的文本编辑）', 'TextEdit' in names, names)
        js('document.getAnimations().forEach(a=>a.finish());1', sid); shot('settings-editor-combo', sid)
        click_text('.st-combo-menu .st-combo-name', 'TextEdit', sid); wait(1.0)
        check('点一项：填进它的位置', editor_cfg()=='/System/Applications/TextEdit.app' and not js('!!document.querySelector(".st-combo-menu")', sid), editor_cfg())
    else:
        soft('编辑器下拉框列出找到的编辑器', len(names)>0, names)
    fill('.st-combo .st-input', 'code -n', sid); wait(1.0)
    click('.st-combo-btn[aria-label="展开找到的程序"]', sid)
    wait_for('document.querySelectorAll(".st-combo-menu .st-combo-item").length>0', 4.0, sid)
    first=js('(()=>{const b=document.querySelector(".st-combo-menu .st-combo-item");return b&&[b.querySelector(".st-combo-name").innerText,b.querySelector("em").innerText]})()', sid)
    check('手写的命令：存下来，下拉框里排第一、标「自定义」', editor_cfg()=='code -n' and first==['自定义','code -n'], (editor_cfg(), first))
    click('.st-combo-menu .st-combo-item.is-clear', sid); wait(1.0)
    check('「清空，用系统默认」', editor_cfg()=='' and js('document.querySelector(".st-combo .st-input").value', sid)=='', editor_cfg())
    goto('commands')
    check('脚本命令页的外部编辑器也是同一个路径框', has('.st-combo') and has('.st-combo-btn[aria-label="浏览"]'))
    # --- 脚本命令与日志：均各自独立直达；旧的「指令与插件」跳到脚本命令
    goto('commands')
    check('旧的「指令与插件」跳到脚本命令独立分区，不再有网页插件和快捷键表', active()==['脚本命令'] and '网页插件' not in content() and '直达快捷键' not in content(), active())
    check('脚本的快捷键显示成标签', len(texts('.st-kbd-link', sid))>0)
    goto('logs')
    check('日志独立分区直达', active()==['日志'] and has('.lg-list'), active())
    # --- 快捷键：全局快捷键都在一张表里
    goto('hotkeys')
    check('快捷键页：唤出、直达快捷键、窗口内按键', all(x in content() for x in ('唤出 Yojigen Pocket','直达快捷键','分离成独立窗口')), content()[:120])
    ids=[h['id'] for h in (js('mygo.call("Settings.Hotkeys")', sid) or [])]
    check('默认只列已绑定的摸鱼老板键，未设置的翻页键不占列表', 'reader-boss' in ids and 'reader-prev' not in ids and 'reader-next' not in ids, ids)
    rfound=[t['id'] for t in (js('mygo.call("Settings.SearchCommands","翻页")', sid) or [])]
    check('添加快捷键可搜到摸鱼翻页键', 'reader-prev' in rfound and 'reader-next' in rfound, rfound)
    boss0=js('mygo.call("Settings.Get").then(v=>v.config.reader.bossKey)', sid)
    msg=js('mygo.call("Settings.SetHotkey","reader-boss","Ctrl+Alt+Shift+F7")', sid); wait(0.9)
    boss=js('mygo.call("Settings.Get").then(v=>v.config.reader.bossKey)', sid)
    shown=js('document.querySelector(\'[data-id="reader-boss"] .st-hotkey\')?.innerText||""', sid) or ''
    check('老板键在快捷键页可以改', not msg and boss=='Ctrl+Alt+Shift+F7' and 'F7' in shown, (msg, boss, shown))
    msg=js('mygo.call("Settings.SetHotkey","reader-prev","ctrl+alt+shift+f7")', sid)
    check('和老板键重复：不保存，说清和谁重复', '老板键' in (msg or '') and js('mygo.call("Settings.Get").then(v=>v.config.reader.prevKey)', sid)!='ctrl+alt+shift+f7', msg)
    js('mygo.call("Settings.SetHotkey","reader-boss",%s)' % json.dumps(boss0 or ''), sid); wait(0.4)
    # 以前「网页插件」一节给整个扩展绑的快捷键：多工具扩展按下去打不开任何工具，提示改绑
    js('mygo.call("Settings.Get").then(v=>{v.config.hotkeys["plugins:editors"]="Ctrl+Alt+Shift+F6";return mygo.call("Settings.Save",v.config)})', sid); wait(1.0)
    row=next((h for h in (js('mygo.call("Settings.Hotkeys")', sid) or []) if h['id']=='plugins:editors'), {})
    check('绑在整个多工具扩展上的快捷键：提示选一个工具', len(row.get('tools') or [])==3 and '选一个工具' in row.get('subtitle',''), row)
    check('界面上有改绑的下拉框', has('[data-id="plugins:editors"] .st-hotkey-move'))
    shot('settings-hotkeys', sid)
    js('mygo.call("Settings.MoveHotkey","plugins:editors","plugins:editors/diff")', sid); wait(0.9)
    hk=js('mygo.call("Settings.Get").then(v=>v.config.hotkeys)', sid) or {}
    check('改绑到其中一个工具', hk.get('plugins:editors/diff')=='Ctrl+Alt+Shift+F6' and 'plugins:editors' not in hk, hk)
    js('mygo.call("Settings.SetHotkey","plugins:editors/diff","")', sid); wait(0.4)
    # 主窗口动作面板里的「设置快捷键…」：打开快捷键页，定位到这一项
    show(); typed('正则测试'); wait(0.3)
    press('k', metaKey=True); wait(0.3)
    js('[...document.querySelectorAll(".pk-action")].find(a=>a.querySelector("span").innerText.startsWith("设置快捷键")).click();1'); wait(1.2)
    foc=js('document.querySelector(".st-hotkey-row.is-focus")?.dataset.id', sid)
    check('动作面板「设置快捷键…」：打开快捷键页并定位到这一项', active()==['快捷键'] and foc=='features:regex', (active(), foc))
    goto('hotkeys', 0.6)
    # --- 录快捷键：按 Alt 不会被打断，录的时候全局热键暂停，还可以手动输入
    def key(kind, code, k, win, **mods):
        return js('(()=>{const e=new KeyboardEvent(%s,%s);window.dispatchEvent(e);return e.defaultPrevented})()' % (json.dumps(kind), json.dumps(dict(key=k, code=code, bubbles=True, cancelable=True, **mods))), win)
    sid=st['id']
    js('document.querySelector(".st-hotkey").click();1', sid); wait(0.4)
    check('开始录制时暂停全局热键', js('mygo.call("E2E.HotkeysSuspended")', sid)==True)
    p1=key('keydown','AltLeft','Alt',sid,altKey=True); p2=key('keyup','AltLeft','Alt',sid)
    check('单按 Alt：按下和松开都被拦住，还在录', p1 and p2 and '按下快捷键' in (js('document.querySelector(".st-hotkey").innerText', sid) or ''), (p1,p2))
    key('keydown','AltLeft','Alt',sid,altKey=True); key('keydown','KeyJ','j',sid,altKey=True); wait(0.9)
    hk=js('mygo.call("Settings.Get").then(v=>v.config.hotkey)', sid)
    check('录下 Alt+J', hk=='Alt+J', hk)
    check('录完恢复全局热键', js('mygo.call("E2E.HotkeysSuspended")', sid)==False)
    js('[...document.querySelectorAll(".st-hotkey-wrap .st-link")].find(b=>b.innerText.trim()=="手动输入").click();1', sid); wait(0.3)
    fill('.st-hotkey-text', 'space + alt', sid)
    js('document.querySelector(".st-hotkey-text").dispatchEvent(new KeyboardEvent("keydown",{key:"Enter",bubbles:true}));1', sid); wait(0.9)
    hk=js('mygo.call("Settings.Get").then(v=>v.config.hotkey)', sid)
    check('手动输入 space + alt，整理成 Alt+Space', hk=='Alt+Space', hk)
    js('[...document.querySelectorAll(".st-hotkey-wrap .st-link")].find(b=>b.innerText.trim()=="手动输入").click();1', sid); wait(0.3)
    fill('.st-hotkey-text', 'j', sid)
    js('document.querySelector(".st-hotkey-text").dispatchEvent(new KeyboardEvent("keydown",{key:"Enter",bubbles:true}));1', sid); wait(0.4)
    check('没有修饰键的写法被拒绝', js('!!document.querySelector(".st-hotkey-text.is-invalid")', sid))
    js('[...document.querySelectorAll(".st-hotkey-wrap .st-link")].find(b=>b.innerText.trim()=="取消").click();1', sid); wait(0.3)
    goto('general', 0.6)
    go=js('[...document.querySelectorAll(".st-content .st-row")].some(r=>r.querySelector(".st-row-label")?.innerText==="唤出快捷键"&&r.querySelector(".st-pill-link")?.innerText.includes("管理全部直达快捷键"))', sid)
    check('通用首页直接录唤出快捷键、提供直达快捷键跳转胶囊，且不再混放结果设置', has('.st-content .st-hotkey') and '最多显示' not in content() and go, (has('.st-content .st-hotkey'), go))
    shot('settings-general', st['id'])
    shot('settings-translate', st['id'])
    js('setTimeout(()=>mygo.call("Windows.Control","close",0),30);1', st['id']); wait(0.4)

# --- 退出：主窗口平时拦截关闭（隐藏而不是销毁），但不能挡住退出
typed('退出 Yojigen Pocket'); r=rows(); check('退出命令可搜到', r[:1]==['退出 Yojigen Pocket'], r[:3])
try:
    press('Enter')
except (RuntimeError, OSError, ValueError):
    pass  # 应用已经在退出，连接断开是正常的
gone=False; t=time.time()
while time.time()-t<5:
    try:
        windows()
    except (RuntimeError, OSError, ValueError):
        gone=True; break
    time.sleep(0.2)
check(f'退出命令真的让应用退出（{time.time()-t:.1f}s）', gone)

print('\nFAILED:' if fails else '\nALL OK', fails or '')
sys.exit(1 if fails else 0)
