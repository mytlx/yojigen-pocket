#!/usr/bin/env python3
"""端到端测试：窗口置顶的设置页（快捷键、边框颜色和粗细、预览、排除的程序、快捷键冲突）。

    POCKET_E2E_FLOW=$PWD/tools/e2e/pin.py tools/e2e/run.sh

置顶别的窗口只有 Windows 能做，这里在 macOS 上测设置页本身；置顶和边框要在 Windows 上手动试。
和 flow.py 一样只派发页面里的合成事件，不发送真实按键。"""
import os
_flow=os.path.join(os.path.dirname(os.path.abspath(__file__)),'flow.py')
_src=open(_flow).read()
exec(compile(_src[:_src.index('\nshow()\n')],'flow-prelude','exec'))

def state(): return js('mygo.call("Pin.State")') or {}
def cfg(): return state().get('config') or {}
# 预览读元素上设的样式：窗口不在前台时 CSS 过渡不一定会走完，算出来的样式可能还停在开头。
FRAME='document.querySelector(".pin-preview-frame").style'
def shadow(): return js(FRAME+'.boxShadow') or ''
def frame_style(prop): return js(FRAME+'[%s]' % json.dumps(prop))
def row(label):
    return '[...document.querySelectorAll(".fx-pin .fx-row")].find(r=>r.querySelector("label")?.innerText.trim()===%s)' % json.dumps(label)
def toggle(label):
    return js('(()=>{const t=(%s)?.querySelector(".ui-toggle");if(!t)return false;t.click();return true})()' % row(label))
def set_in_row(label, sel, value):
    """给某一行里的输入框或滑块设值，触发 input 事件。"""
    return js('''(()=>{const el=(%s)?.querySelector(%s);if(!el)return false;Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,"value").set.call(el,%s);el.dispatchEvent(new Event("input",{bubbles:true}));return true})()''' % (row(label), json.dumps(sel), json.dumps(value)))
def saved(expr, timeout=3):
    """等设置存下去（页面停 250 毫秒才保存）。"""
    t=time.time()
    while time.time()-t<timeout:
        c=cfg()
        if eval(expr, {'c': c}): return True
        time.sleep(0.15)
    return False

show()
for _ in range(3):
    open_feature('pin')
    if wait_for('!!document.querySelector(".fx-pin .pin-form")'): break
    show()
check('打开窗口置顶页', js('!!document.querySelector(".fx-pin .pin-form")'))
check('不是 Windows 时说明只能看设置', 'Windows' in text_of('.fx-pin .fx-banner'))
c=cfg()
check('默认设置', c.get('hotkey')=='Ctrl+Win+T' and c.get('border') and c.get('thickness')==6 and c.get('opacity')==100 and c.get('color')=='', c)
check('快捷键显示出来了', bool(js('(%s)?.querySelector(".st-hotkey")?.innerText.trim()' % row('快捷键'))))
check('没有置顶的窗口时有说明', '还没有置顶的窗口' in text_of('.pin-side .pin-empty'))
check('跟随系统强调色时预览用默认的蓝色', 'rgb(0, 120, 212)' in shadow(), shadow())
check('预览默认是圆角', frame_style('borderRadius')=='14px', frame_style('borderRadius'))

# 颜色：换成自定义，点一个色块
check('切到自定义颜色', click_text('.fx-pin .ui-seg button', '自定义'))
check('出现色块', wait_for('document.querySelectorAll(".pin-colors .pin-swatch").length>=6'))
check('点红色色块', click('.pin-colors .pin-swatch[title="#e81123"]'))
check('颜色存下去了', saved('c.get("color")=="#e81123"'), cfg())
check('预览换成红色', wait_for('document.querySelector(".pin-preview-frame").style.boxShadow.includes("rgb(232, 17, 35)")'), shadow())
check('选中的色块有标记', js('document.querySelector(".pin-swatch.is-on")?.title')=='#e81123')

# 粗细和不透明度
check('填粗细 12', set_in_row('粗细', '.fx-num input', '12'))
check('粗细存下去了', saved('c.get("thickness")==12'), cfg())
check('预览边框变粗', wait_for('document.querySelector(".pin-preview-frame").style.paddingTop==="12px"'), frame_style('paddingTop'))
check('拖不透明度滑块到 50', set_in_row('不透明度', 'input[type=range]', '50'))
check('不透明度存下去了', saved('c.get("opacity")==50'), cfg())
check('预览变半透明', wait_for('document.querySelector(".pin-preview-frame").style.boxShadow.includes("rgba(232, 17, 35, 0.5)")'), shadow())
set_in_row('粗细', '.fx-num input', '999'); wait(0.6)
check('越界的粗细不保存', cfg().get('thickness')==12, cfg())

# 圆角、边框开关
check('关掉圆角', toggle('圆角'))
check('圆角存下去了', saved('c.get("rounded")==False'), cfg())
check('预览变直角', wait_for('document.querySelector(".pin-preview-frame").style.borderRadius==="0px" || document.querySelector(".pin-preview-frame").style.borderRadius==="0"'), frame_style('borderRadius'))
js('document.getAnimations().forEach(a=>{try{a.finish()}catch(e){}});1'); wait(0.3) # 后台窗口里进场动画不一定走完
shot('pin-page')
check('关掉边框', toggle('边框'))
check('边框开关存下去了', saved('c.get("border")==False'), cfg())
check('关掉边框后颜色那几行收起来', wait_for('!(%s)' % row('颜色')))
check('预览没有边框', wait_for('document.querySelector(".pin-preview-frame").style.boxShadow==="none"'), shadow())
check('打开边框', toggle('边框') and saved('c.get("border")==True'))
check('提示音开关', toggle('提示音') and saved('c.get("sound")==False'), cfg())

# 排除的程序
inp='.pin-exclude .st-block-list input'
check('写一个进程名', fill(inp, 'Game.exe'))
js('document.querySelector(%s).dispatchEvent(new KeyboardEvent("keydown",{key:"Enter",bubbles:true,cancelable:true}));1' % json.dumps(inp))
check('排除列表存下去了', saved('c.get("exclude")==["Game.exe"]'), cfg())
check('列出来了', texts('.pin-exclude .st-block-item')==['Game.exe'], texts('.pin-exclude .st-block-item'))
fill(inp, 'game.EXE')
check('大小写不同也算重复，添加按钮不能点', js('[...document.querySelectorAll(".pin-exclude button")].find(b=>b.innerText.trim()==="添加")?.disabled')==True)
fill(inp, '')
check('从正在运行的程序里选', click_text('.pin-exclude button', '从正在运行的程序里选'))
check('列出了正在运行的程序', wait_for('document.querySelectorAll(".pin-exclude .st-found").length>0 || !!document.querySelector(".pin-exclude .st-empty")'))
click_text('.pin-exclude button', '收起')
check('移除', click('.pin-exclude .st-block-item button'))
check('移除后存下去了', saved('c.get("exclude")==[]'), cfg())

# 快捷键：和别的功能撞了不保存（测试时唤出快捷键被临时换掉了，拿老板键来撞）
boss=((js('mygo.call("Settings.Get")') or {}).get('config') or {}).get('reader', {}).get('bossKey') or 'Alt+Shift+M'
c=cfg()
msg=js('mygo.call("Pin.Save",%s)' % json.dumps(dict(c, hotkey=boss)))
check('和老板键撞了会说', '老板键' in (msg or ''), msg)
check('撞了的快捷键没存，别的设置照存', cfg().get('hotkey')=='Ctrl+Win+T' and cfg().get('color')=='#e81123', cfg())
msg=js('mygo.call("Pin.Save",%s)' % json.dumps(dict(cfg(), hotkey='Ctrl+Alt+P')))
check('换一个不撞的快捷键', msg=='' and cfg().get('hotkey')=='Ctrl+Alt+P', (msg, cfg()))
rows_=js('mygo.call("Settings.Hotkeys")') or []
pin_row=[r for r in rows_ if r.get('id')=='pin-window']
check('「设置 → 快捷键」里有窗口置顶这一行，去功能页改', bool(pin_row) and pin_row[0].get('kind')=='auto' and pin_row[0].get('feature')=='pin' and pin_row[0].get('accel')=='Ctrl+Alt+P', pin_row)
msg=js('mygo.call("Pin.Save",%s)' % json.dumps(dict(cfg(), hotkey='Ctrl+Win+T')))
check('改回默认快捷键', msg=='' and cfg().get('hotkey')=='Ctrl+Win+T')

# 改完马上离开页面：防抖里还没存的那次修改也要存下去
gone=js('''(async()=>{const el=(%s)?.querySelector(".fx-num input");if(!el)return "no-input";Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,"value").set.call(el,"9");el.dispatchEvent(new Event("input",{bubbles:true}));document.querySelector(".pk-panel").dispatchEvent(new KeyboardEvent("keydown",{key:"Escape",code:"Escape",bubbles:true,cancelable:true}));await new Promise(r=>setTimeout(r,80));return !document.querySelector(".fx-pin")})()''' % row('粗细'))
check('改粗细后不到 250 毫秒就离开了置顶页', gone==True, gone)
check('离开页面时把没存的修改补存了', saved('c.get("thickness")==9'), cfg())

check('没有置顶的窗口时取消全部也不出错', js('mygo.call("Pin.UnpinAll").then(()=>1)')==1)
check('置顶列表是空的', state().get('windows')==[], state().get('windows'))
print('ALL OK' if not fails else 'FAILS: %s' % fails)
sys.exit(1 if fails else 0)
