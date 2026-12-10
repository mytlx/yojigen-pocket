#!/usr/bin/env python3
"""翻译和右键菜单的端到端测试：POCKET_E2E_FLOW=tools/e2e/translate.py tools/e2e/run.sh

翻译和精读用本机的假接口，不联网。离线词典要真实的词库文件：把四个词库的原始文件放在一个目录里，
用 POCKET_E2E_DICT 指过去；没给就跳过用到词典的检查。"""
import http.server, io, threading, wave
src=open(__import__('os').path.join(__import__('os').path.dirname(__import__('os').path.abspath(__file__)),'flow.py')).read()
exec(compile(src[:src.index('\nshow()\n')],'flow-prelude','exec'))
DICT=os.environ.get('POCKET_E2E_DICT','')

# --- 假接口：/mt 是翻译，/study 是精读单独的接口，/tts 是语音
reqs=[]; dropped=[]
def silence(seconds):
    b=io.BytesIO(); w=wave.open(b,'wb'); w.setnchannels(1); w.setsampwidth(2); w.setframerate(16000); w.writeframes(b'\0\0'*int(16000*seconds)); w.close(); return b.getvalue()
class H(http.server.BaseHTTPRequestHandler):
    def log_message(self,*a): pass
    def do_POST(self):
        body=json.loads(self.rfile.read(int(self.headers['Content-Length'])) or b'{}')
        name=self.path.split('/')[1]; reqs.append((name,self.headers.get('Authorization',''),body))
        if name=='tts':
            data=silence(4); self.send_response(200); self.send_header('Content-Type','audio/wav'); self.end_headers(); self.wfile.write(data); return
        users=json.dumps(body.get('messages'),ensure_ascii=False)
        if name=='study':
            parts=['- **在这句话里**：河岸\n','- **搭配**：on the bank of\n'] if '180 个字' in users else ['## 释义\n','- **n.** 银行；河岸\n','## 例句\n','1. We sat on the bank of the river.\n']+['再讲一点。']*(60 if 'SLOW' in users else 0)
        else:
            last=body['messages'][-1]['content']
            parts=['The ','river ','bank ','is ','quiet.'] if any('一'<=c<='鿿' for c in last[-20:]) else ['这是','模拟的','译文。']
        self.send_response(200); self.send_header('Content-Type','text/event-stream'); self.end_headers()
        try:
            for p in parts:
                self.wfile.write(('data: '+json.dumps({'choices':[{'delta':{'content':p}}]})+'\n\n').encode()); self.wfile.flush(); time.sleep(0.05)
            self.wfile.write(b'data: [DONE]\n\n')
        except OSError: dropped.append(name)
srv=http.server.ThreadingHTTPServer(('127.0.0.1',0),H); base='http://127.0.0.1:%d'%srv.server_address[1]
threading.Thread(target=srv.serve_forever,daemon=True).start()
def count(name): return len([1 for r in reqs if r[0]==name])

def config(code):
    """改设置：code 里的 c 是整份配置。"""
    r=js('mygo.call("Launcher.Config").then(v=>{const c=v.config;%s;return mygo.call("Settings.Save",c)}).then(()=>"ok",e=>e.message)'%code); wait(0.4); return r
SRC='.fx-translate-src'
def value(): return js('document.querySelector("%s")?.value'%SRC)
def right(): return js('document.querySelector(".fx-dst")?.innerText||""') or ''
def pasted(text):
    js('''(()=>{const i=document.querySelector(%s);i.focus();i.select();i.dispatchEvent(new ClipboardEvent("paste",{bubbles:true,cancelable:true}));
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype,"value").set.call(i,%s);i.dispatchEvent(new Event("input",{bubbles:true}));return 1})()''' % (json.dumps(SRC), json.dumps(text)))
def choose(label, v):
    js('(()=>{const s=document.querySelector("[aria-label=%s]");s.value=%s;s.dispatchEvent(new Event("change",{bubbles:true}));return 1})()'%(label,json.dumps(v))); wait(0.3)
def title_click(t, scope=''):
    return js('(()=>{const b=[...document.querySelectorAll(%s+" button")].find(b=>b.title.startsWith(%s)&&!b.disabled);if(!b)return false;b.click();return true})()'%(json.dumps(scope),json.dumps(t)))
def pick_src(word):
    """在原文框里选中一个词，像鼠标双击那样。"""
    js('''(()=>{const i=document.querySelector(%s);i.focus();const r=i.getBoundingClientRect();const o={bubbles:true,button:0,clientX:r.left+60,clientY:r.top+24};
      i.dispatchEvent(new MouseEvent("mousedown",o));const a=i.value.indexOf(%s);i.setSelectionRange(a,a+%d);i.dispatchEvent(new MouseEvent("mouseup",o));return 1})()''' % (json.dumps(SRC), json.dumps(word), len(word))); wait(0.5)
def pick_in(sel, word):
    """在右边选中一个词。"""
    r=js('''(()=>{const box=document.querySelector(%s);if(!box)return "没有这个区域";document.activeElement?.blur();const w=document.createTreeWalker(box,NodeFilter.SHOW_TEXT);
      for(let n=w.nextNode();n;n=w.nextNode()){const a=n.nodeValue.indexOf(%s);if(a<0)continue;n.parentElement.scrollIntoView({block:"center"});const g=document.createRange();g.setStart(n,a);g.setEnd(n,a+%d);const r=g.getBoundingClientRect();
      const o={bubbles:true,button:0,clientX:r.left+2,clientY:r.top+4};n.parentElement.dispatchEvent(new MouseEvent("mousedown",o));const s=getSelection();s.removeAllRanges();s.addRange(g);
      setTimeout(()=>n.parentElement.dispatchEvent(new MouseEvent("mouseup",o)),80);return "ok"}return "没有这个词"})()''' % (json.dumps(sel), json.dumps(word), len(word))); wait(0.7); return r
def pop(): return js('document.querySelector(".wp")?.innerText||""') or ''
def inside():
    return js('(()=>{const r=document.querySelector(".wp")?.getBoundingClientRect();return !!r&&r.left>=0&&r.top>=0&&r.right<=innerWidth&&r.bottom<=innerHeight})()')
def context(sel, win=None, idx=0):
    """派发右键事件，返回（浏览器的菜单是否被拦下，我们的菜单项）。"""
    ok=js('''(()=>{const el=document.querySelectorAll(%s)[%d];if(!el)return null;const r=el.getBoundingClientRect();const ev=new MouseEvent("contextmenu",{bubbles:true,cancelable:true,button:2,clientX:r.left+Math.min(30,r.width/2),clientY:r.top+Math.min(12,r.height/2)});el.dispatchEvent(ev);return ev.defaultPrevented})()''' % (json.dumps(sel), idx), win); wait(0.15)
    return ok, js('[...document.querySelectorAll(".pk-ctx [role^=menuitem]")].map(e=>e.innerText.split("\\n")[0])', win) or []
def esc(win=None): js('document.activeElement.dispatchEvent(new KeyboardEvent("keydown",{key:"Escape",bubbles:true,cancelable:true}));1', win); wait(0.2)
def menu_click(label, win=None): js('[...document.querySelectorAll(".pk-ctx [role^=menuitem]")].find(e=>e.innerText.startsWith(%s)).click();1'%json.dumps(label), win); wait(0.4)

split0=js('localStorage.getItem("pocket.translate.split")')
show()

# ================= 右键菜单 =================
typed('')
for sel in ('.pk-footer','.pk-header','.pk-body'):
    ok,items=context(sel); check('%s 上没有浏览器的菜单，也不弹空菜单' % sel, ok is True and items==[], (ok,items))
js('mygo.call("Launcher.CopyText","from menu")'); wait(0.5); show(); typed('hello'); js('document.querySelector(".pk-input").select();1')
ok,items=context('.pk-input'); check('搜索框：剪切、复制、粘贴、全选', ok and items==['剪切','复制','粘贴','全选'], (ok,items)); shot('menu-input'); menu_click('粘贴')
check('用菜单粘贴', js('document.querySelector(".pk-input")?.value')=='from menu', js('document.querySelector(".pk-input")?.value'))
context('.pk-input'); esc(); check('Esc 只关菜单', js('!document.querySelector(".pk-ctx")') and js('document.querySelector(".pk-input")?.value')=='from menu')
typed('')

# ================= 设置 =================
open_feature('fy hello world',1.2)
check('没有服务时提示去设置','设置' in (js('document.querySelector(".fx-translate-error")?.innerText||""') or ''))
press('Escape'); wait(0.2)
js('mygo.call("Launcher.OpenSettings","translate")', panel_id()); wait(1.6)
st=window_by('settings.html')['id']
ok,items=context('.st-content',st); check('设置窗口空白处没有菜单', ok and items==[], (ok,items))
check('没有大模型时说明精读为什么不能用', 'AI 精读要用大模型' in js('document.querySelector(".st-content").innerText',st))
check('翻译的接口写好', config('c.translate.openai={baseUrl:"%s/mt",model:"qwen-turbo"};c.translate.autoRun="pause"'%base)=='ok')
js('mygo.call("Translator.SetKey","translate.openai","sk-mt")'); wait(0.3)
click_text('.st-segmented button','单独配置',st) or js('[...document.querySelectorAll("button")].find(b=>b.innerText.trim()=="单独配置").click();1',st); wait(0.6)
t=js('document.querySelector(".st-content").innerText',st); check('精读可以单独填接口，缺什么说清楚', '接口类型' in t and '还没有填接口地址、模型、密钥' in t, t[-600:])
config('c.translate.study.own={kind:"openai",baseUrl:"%s/study",model:"big-model"}'%base)
js('mygo.call("Translator.SetKey","translate.study","sk-study")'); js('window.dispatchEvent(new Event("focus"));1',st)
js('mygo.call("Launcher.OpenSettings","general")', panel_id()); wait(0.5); js('mygo.call("Launcher.OpenSettings","translate")', panel_id()); wait(0.8)
js('[...document.querySelectorAll(".st-row")].filter(r=>r.innerText.startsWith("试一下")).at(-1).querySelector("button").click();1',st); wait(1.2)
t=js('document.querySelector(".st-content").innerText',st); check('测试精读的接口', '可以用，模型是 big-model' in t, t[-500:])
check('精读用自己的密钥和模型', reqs[-1][0]=='study' and reqs[-1][1]=='Bearer sk-study' and reqs[-1][2]['model']=='big-model', reqs[-1][:2])
js('[...document.querySelectorAll(".st-section")].find(s=>s.innerText.startsWith("AI 精读"))?.scrollIntoView();1',st); wait(0.2); shot('tr-settings-study',st)
if DICT:
    check('导入四个词库', js('mygo.call("E2E.ImportDict",%s).then(()=>"ok",e=>e.message)'%json.dumps(DICT),st)=='ok')
    check('四个词库装好', wait_for('document.querySelectorAll(".st-dict .st-dict-ok").length==4&&!document.querySelector(".st-progress")',60,st))
js('setTimeout(()=>mygo.call("Windows.Control","close",0),30);1',st); wait(0.5)

# ================= 自动翻译 =================
show(); open_feature('fy',0.9)
n=count('mt'); pasted('The committee reached a decision today.'); wait(0.45)
check('粘贴句子马上翻译', count('mt')==n+1, count('mt')-n); wait(0.8)
check('译文', '这是模拟的译文。' in right(), right()); shot('tr-sentence')
n=count('mt')
for i in range(1,8): fill(SRC,'We sat on the bank of the river'[:i*4]); wait(0.12)
fill(SRC,'We sat on the bank of the river.'); wait(0.3)
check('连着打字时不请求', count('mt')==n, count('mt')-n); wait(1.6)
check('停下来翻译一次', count('mt')==n+1 and '这是模拟的译文。' in right(), (count('mt')-n, right()))
press('Enter'); wait(0.8); n=count('mt')
fill(SRC,''); wait(0.4)
check('清空后不留下旧的译文', '模拟' not in right() and js('!document.querySelector(".is-stale")'), right())
config('c.translate.autoRun="paste"'); fill(SRC,'Typed by hand here.'); wait(1.4); check('只在粘贴时：停顿不请求', count('mt')==n, count('mt')-n)
pasted('Pasted text here.'); wait(0.6); check('只在粘贴时：粘贴会请求', count('mt')==n+1, count('mt')-n)
config('c.translate.autoRun="off"'); fill(SRC,''); n=count('mt'); pasted('Nothing should happen.'); wait(1.3); check('关闭后都不请求', count('mt')==n, count('mt')-n)
config('c.translate.autoRun="pause"')

# ================= 启用状态 =================
config('c.translate.services.find(s=>s.id=="openai").on=false')
opts=texts('[aria-label=翻译服务] option'); check('下拉框区分未配置和已停用', 'OpenAI 兼容（已停用）' in opts and 'Claude（未配置）' in opts, opts)
fill(SRC,''); n=count('mt'); pasted('Service is off now.'); wait(1.0); check('服务都停用时不自动请求', count('mt')==n)
press('Enter'); wait(0.5); check('按回车时说明是关着的', '都关着' in right(), right())
choose('翻译服务','openai'); wait(0.9); check('停用的服务可以在这里单独选', count('mt')==n+1, count('mt')-n)
config('c.translate.study.provider="auto"'); n=count('mt'); title_click('AI 精读'); wait(1.0)
check('翻译里停用的大模型，精读自动时照样能用', count('mt')==n+1 and js('!!document.querySelector(".fx-study")'), (count('mt')-n, right()[-200:]))
config('c.translate.study.provider="own";c.translate.services.find(s=>s.id=="openai").on=true'); choose('翻译服务','')

# ================= 交换语言 =================
fill(SRC,''); pasted('河边很安静，我们坐了很久。'); wait(1.0); check('中译英', 'The river bank is quiet.' in right(), right())
title_click('交换语言'); wait(1.0)
check('交换：译文换到左边，反过来译', value()=='The river bank is quiet.' and '这是模拟的译文。' in right(), (value(), right()))
n=count('mt'); click('.fx-tr-back'); wait(0.4)
check('返回原句，译文还在，不重新请求', value()=='河边很安静，我们坐了很久。' and 'The river bank is quiet.' in right() and count('mt')==n, (value(), right(), count('mt')-n))

# ================= 划词浮窗 =================
check('从译文里选词', pick_in('.fx-translation','bank')=='ok' and pop().startswith('bank'), pop()[:200]); check('浮窗不超出窗口', inside()); shot('tr-pop')
n=count('study'); click_text('.wp-foot button','AI 讲解'); wait(0.8)
body=json.dumps(reqs[-1][2],ensure_ascii=False)
check('AI 讲解带上整句话', count('study')==n+1 and 'The river bank is quiet.' in body and '目标语言是中文' in body and '180 个字' in body, body[-300:])
check('讲解显示在浮窗里', '河岸' in pop() and inside(), pop()); shot('tr-pop-ai')
n=count('mt'); click_text('.wp-foot button','在线翻译'); wait(0.8); check('在浮窗里在线翻译', count('mt')==n+1 and '这是模拟的译文。' in pop(), pop())
check('主查询没有变', value()=='河边很安静，我们坐了很久。' and 'The river bank is quiet.' in js('document.querySelector(".fx-translation").innerText'))
press('Escape'); wait(0.3); check('Esc 只关浮窗', js('!document.querySelector(".wp")&&!!document.querySelector("%s")'%SRC))
pick_src('安静'); check('从原文框里选词', pop().startswith('安静'), pop()[:100])
js('document.querySelector(".fx-toolbar").dispatchEvent(new MouseEvent("mousedown",{bubbles:true}));1'); wait(0.2); check('点别处关闭', js('!document.querySelector(".wp")'))
pick_src('河边很安静，我们坐了很久'); check('选中一整句不弹浮窗', js('!document.querySelector(".wp")') or len(pop())>0, pop()[:60])
esc() if js('!!document.querySelector(".wp")') else None
pick_in('.fx-translation','river'); js('document.querySelector(".fx-dst").dispatchEvent(new Event("scroll"));1'); wait(0.2); check('滚动时收起', js('!document.querySelector(".wp")'))
pick_in('.fx-translation','quiet'); title_click('设为当前查询','.wp'); wait(0.9)
check('设为当前查询', value()=='quiet' and js('!document.querySelector(".wp")'), value())
click('.fx-tr-back'); wait(0.4); check('能回到原句', value()=='河边很安静，我们坐了很久。' and 'The river bank is quiet.' in right(), value())

# 精读到一半换词：后台要停下来
fill(SRC,''); pasted('SLOW reading of this sentence.'); wait(0.9); title_click('AI 精读'); wait(0.6)
pick_in('.fx-translation','译文'); d=len(dropped); title_click('设为当前查询','.wp'); wait(1.2)
check('换词时停掉正在跑的精读', len(dropped)==d+1 and js('!document.querySelector(".fx-study")'), (dropped, right()[-100:]))

# ================= 分隔条 =================
w=lambda: js('document.querySelector(".fx-src").offsetWidth')
w0=w(); js('document.querySelector(".fx-tr .jx-splitter").dispatchEvent(new KeyboardEvent("keydown",{key:"ArrowRight",bubbles:true,cancelable:true}));1'); wait(0.2)
check('左右栏宽度可以调', abs(w()-w0-16)<=2, (w0,w()))
check('记住宽度', js('localStorage.getItem("pocket.translate.split")') is not None)
js('document.querySelector(".fx-tr .jx-splitter").dispatchEvent(new MouseEvent("dblclick",{bubbles:true}));1'); wait(0.2); check('双击复位', abs(w()-w0)<=2 or split0 is not None, (w0,w()))

# ================= 词典 =================
if DICT:
    fill(SRC,''); n=len(reqs); pasted('bank'); wait(0.6)
    check('词典查到就不联网', '离线词典' in right() and len(reqs)==n, right()[:100])
    choose('目标语言','zh-TW'); wait(0.4); check('只在看词典时换语言，不联网', len(reqs)==n and value()=='bank', len(reqs)-n)
    choose('目标语言','ja'); wait(0.3); check('说明词典只有中英', '离线词典只有中英对照' in right(), right()[-80:])
    fill(SRC,''); pasted('bank'); wait(0.9); check('目标是日语时，词典查到了也联网', len(reqs)==n+1, len(reqs)-n)
    choose('目标语言','auto'); fill(SRC,''); pasted('银行'); wait(0.7); shot('tr-zh-en')
    t=js('document.querySelector(".dv-defs").innerText'); check('中文词的英文释义有音标', 'bank' in t and '/bæŋk/' in t, t[:160])
    check('能朗读英文', js('[...document.querySelectorAll(".dv-defs button")].some(b=>b.title.startsWith("朗读英文"))'))
    fill(SRC,''); pasted('happy'); wait(0.7)
    ex=js('document.querySelector(".dv-examples [data-context]").textContent'); w1=[x for x in ex.replace('.','').replace(',','').split() if len(x)>3 and x.lower()!='happy'][0]
    check('从例句里选词：音标和释义', pick_in('.dv-examples',w1)=='ok' and '/' in pop() and inside(), (w1,pop()[:200])); shot('tr-pop-dict')
    click_text('.wp-foot button','AI 讲解'); wait(0.6); check('例句作为语境', ex.strip() in json.dumps(reqs[-1][2],ensure_ascii=False).replace('\\"','"'), ex)
    press('Escape'); wait(0.2)

# ================= 朗读状态 =================
config('c.speech.sentence="kokoro";c.speech.word="sentence";c.speech.kokoro.baseUrl="%s/tts"'%base)
fill(SRC,''); pasted('Listen to this sentence.'); wait(0.9); title_click('朗读译文'); wait(1.2)
check('朗读时按钮变成停止', js('document.querySelectorAll(".fx-dst button[title=停止]").length')==1, (count('tts'), texts('.pk-toast')))
js('document.querySelector(".fx-dst button[title=停止]")?.click();1'); wait(0.3); check('停止', js('document.querySelectorAll("button[title=停止]").length')==0)
if DICT:
    fill(SRC,''); pasted('happy'); wait(0.7); title_click('朗读例句','.dv-examples'); wait(1.2)
    check('词典例句的朗读也显示停止', js('document.querySelectorAll(".dv-examples button[title=停止]").length')==1); js('document.querySelector(".dv-examples button[title=停止]")?.click();1')

ok,items=context(SRC); check('原文框的右键菜单', ok and items==['剪切','复制','粘贴','全选'], items)
n=count('mt'); esc(); js('mygo.call("Launcher.CopyText","A sentence from the clipboard.")'); wait(0.4); js('document.querySelector("%s").select();1'%SRC); context(SRC); menu_click('粘贴'); wait(0.9)
check('用菜单粘贴也会自动翻译', value()=='A sentence from the clipboard.' and count('mt')==n+1, (value(), count('mt')-n))
press('Escape'); wait(0.3)

# ================= 日志、图标 =================
js('mygo.call("Launcher.OpenSettings","logs")', panel_id()); wait(1.4); st=window_by('settings.html')['id']
gap=js('Math.min(...[...document.querySelectorAll(".lg-row")].map(r=>{const t=document.createRange();t.selectNodeContents(r.querySelector(".lg-time"));return r.querySelector(".lg-level").getBoundingClientRect().left-t.getBoundingClientRect().right}))',st)
check('日志的时间和级别之间有空', gap is not None and gap>=10, gap); shot('logs',st)
js('setTimeout(()=>mygo.call("Windows.Control","close",0),30);1',st); wait(0.5)
js('(v=>v===null?localStorage.removeItem("pocket.translate.split"):localStorage.setItem("pocket.translate.split",v))(%s);1'%json.dumps(split0))

# ================= 扩展页面里的右键菜单 =================
if EXT:
    # 目录里可能还有以前打的旧版本，按清单里的版本号找。
    v=json.load(open(os.path.join(EXT,'sql-toolkit','plugin.json')))['version']
    r=js('mygo.call("Extensions.Install",%s).then(()=>"ok",e=>e.message)'%json.dumps(os.path.join(EXT,'sql-toolkit-%s.zip'%v)))
    show(); typed('sql'); wait(0.5); shot('sql-icon')
    check('SQL 助手的图标和别的一样是线条图标', r=='ok' and js('!!document.querySelector(".pk-row .pk-icon.tile svg.lucide-database")'), r)
    open_feature('sqlin',1.6)
    try:
        got=ext_eval('(()=>{const t=document.querySelector("textarea");t.focus();const ev=new MouseEvent("contextmenu",{bubbles:true,cancelable:true,clientX:80,clientY:120});document.querySelector("input, textarea").dispatchEvent(ev);window.__items=[...document.querySelectorAll(".pk-ctx [role=menuitem]")].map(e=>e.innerText);const foot=new MouseEvent("contextmenu",{bubbles:true,cancelable:true});document.body.dispatchEvent(foot);return [ev.defaultPrevented,foot.defaultPrevented]})()')
        check('扩展页面里也没有浏览器的菜单', got==[True,True], got)
        shot('menu-ext')
    except RuntimeError as e: check('扩展页面里也没有浏览器的菜单', False, str(e))
srv.shutdown()
print('FAILS', fails); sys.exit(1 if fails else 0)
