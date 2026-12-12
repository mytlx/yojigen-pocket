#!/usr/bin/env python3
"""端到端测试：剪贴板历史页（卡片、收藏和备注、分组、按时间搜、预览、右键菜单）。

    POCKET_E2E_FLOW=$PWD/tools/e2e/clipboard.py tools/e2e/run.sh

和 flow.py 一样只派发页面里的合成事件。历史记录用测试钩子直接放进去，不碰系统剪贴板；
「粘贴到前台窗口」在测试构建里只记一笔，不真的发按键。"""
import datetime, os, struct, tempfile, zlib
_flow=os.path.join(os.path.dirname(os.path.abspath(__file__)),'flow.py')
_src=open(_flow).read()
exec(compile(_src[:_src.index('\nshow()\n')],'flow-prelude','exec'))

def png(path, w, h):
    """生成一张渐变的 PNG：比缩略图大，用来看缩略图有没有生成。"""
    raw=b''.join(b'\x00'+bytes(v for x in range(w) for v in (x*255//w, y*255//h, 160)) for y in range(h))
    chunk=lambda t,d: struct.pack('>I',len(d))+t+d+struct.pack('>I',zlib.crc32(t+d)&0xffffffff)
    open(path,'wb').write(b'\x89PNG\r\n\x1a\n'+chunk(b'IHDR',struct.pack('>IIBBBBB',w,h,8,2,0,0,0))+chunk(b'IDAT',zlib.compress(raw,1))+chunk(b'IEND',b''))

def config(code):
    """改设置：code 里的 c 是整份配置。"""
    r=js('mygo.call("Launcher.Config").then(v=>{const c=v.config;%s;return mygo.call("Settings.Save",c)}).then(()=>"ok",e=>e.message)'%code); wait(0.4); return r

box=tempfile.mkdtemp(prefix='pocket-clip-')
img=os.path.join(box,'big.png'); png(img,1600,900)
small=os.path.join(box,'small.png'); png(small,40,30)
docs=[os.path.join(box,n) for n in ('报告.pdf','数据.xlsx','说明.txt','附件.zip')]
for d in docs: open(d,'w').write('x')
DAY=24*60
add=lambda kind, text='', image='', files=None, app='', ago=0: js('mygo.call("E2E.AddClip",%s,%s,%s,%s,%s,%d).then(()=>"ok",e=>e.message)' % (tuple(json.dumps(v) for v in (kind,text,image,files or [],app))+(ago,)))
for args in [
    ('text','很早以前复制的一句话','',None,'备忘录',20*DAY), # 默认只留 30 天
    ('text','前天的会议纪要：\n1. 下周上线\n2. 补测试','',None,'备忘录',2*DAY+5),
    ('files','','',docs[:1],'访达',DAY+30),
    ('files','','',docs,'访达',DAY+20),
    ('image','',small,None,'预览',DAY+10),
    ('text','#2F6BFF','',None,'Figma',30),
    ('text','function add(a, b) {\n  return a + b;\n}\n','',None,'Code',20),
    ('image','',img,None,'截图',10),
    ('text','https://github.com/anthropics/claude-code/issues?q=is%3Aopen','',None,'Safari',5),
    ('text','今天复制的一段普通文字，用来看卡片里的文字怎么折行，长一点也没关系，超出的部分会省略掉。','',None,'微信',1),
]:
    r=add(*args); check('放进一条历史：%s' % (args[1][:12] or args[0]), r=='ok', r)

def open_clip(win=None):
    if win: return wait_for('!!document.querySelector(".cb-card")', 4, win)
    show(); typed('剪贴板'); press('Enter'); return wait_for('!!document.querySelector(".cb-card")', 4)
# 卡片用了 content-visibility，屏幕外的还没渲染，innerText 是空的：按 DOM 读文字（第一个有字的子元素，像 innerText 的第一行）。
BODY='(b=>b?([...b.children].map(e=>e.textContent.trim()).find(Boolean)??b.textContent):"")'
cards=lambda win=None: js('[...document.querySelectorAll(".cb-card")].map(c=>c.querySelector(".cb-type").textContent+"|"+%s(c.querySelector(".cb-body")).trim().split("\\n")[0].slice(0,14))' % BODY, win) or []
groups=lambda win=None: js('[...document.querySelectorAll(".cb-group-title")].map(e=>e.childNodes[e.childNodes.length-2]?.textContent||e.innerText)', win) or []
selected=lambda win=None: js('(()=>{const c=document.querySelector(".cb-card.is-selected");return c?c.querySelector(".cb-type").textContent+"|"+%s(c.querySelector(".cb-body")).trim().slice(0,10):""})()' % BODY, win)
badges=lambda win=None: js('[...document.querySelectorAll(".cb-badge")].map(e=>e.textContent)', win) or []
release=lambda win=None: js('window.dispatchEvent(new KeyboardEvent("keyup",{key:"Meta",bubbles:true}));1', win)
keycode=lambda k: 'Digit'+k if k.isdigit() else ('Key'+k.upper() if len(k)==1 and k.isalpha() else ('Space' if k==' ' else k))
key=lambda k, win=None, **m: js('(()=>{const t=document.querySelector(".cb .fx-search-input");t.dispatchEvent(new KeyboardEvent("keydown",%s));return 1})()' % json.dumps(dict(key=k,code=keycode(k),bubbles=True,cancelable=True,**m)), win)
CMD='metaKey' if js('navigator.platform').startswith('Mac') else 'ctrlKey'
def rclick(sel, i=0, win=None):
    js('(()=>{const t=document.querySelectorAll(%s)[%d];const r=t.getBoundingClientRect();t.dispatchEvent(new MouseEvent("contextmenu",{bubbles:true,cancelable:true,button:2,clientX:r.left+30,clientY:r.top+30}));return 1})()' % (json.dumps(sel), i), win); wait(0.3)
    return js('[...document.querySelectorAll(".pk-ctx .pk-ctx-label")].map(e=>e.innerText)', win) or []
def menu_pick(label, win=None):
    js('[...document.querySelectorAll(".pk-ctx .pk-ctx-item")].find(e=>e.innerText.startsWith(%s))?.click();1' % json.dumps(label), win); wait(0.5)
idx=lambda look: next((i for i,c in enumerate(cards()) if c.startswith(look)), -1)
def day_title(minutes_ago):
    """和页面一样给分组起名：今天、昨天、一周内写日子和星期，再早的写月份。"""
    now=datetime.datetime.now(); d=now-datetime.timedelta(minutes=minutes_ago)
    days=(now.date()-d.date()).days
    if days==0: return '今天'
    if days==1: return '昨天'
    if days<7: return '%d月%d日 %s' % (d.month, d.day, '一二三四五六日'[d.weekday()].join(['周','']))
    return '%d月' % d.month if d.year==now.year else '%d年%d月' % (d.year, d.month)

# ================= 卡片和分组 =================
check('打开剪贴板历史', open_clip())
wait(0.6)
c=cards()
check('每种内容各有各的样子', [x.split('|')[0] for x in c]==['文字','链接','图片','代码','颜色','图片','文件','文件','文字','文字'], c)
hs=js('Object.fromEntries([...document.querySelectorAll(".cb-card")].map(c=>[c.querySelector(".cb-type").textContent,Math.round(c.getBoundingClientRect().height)]))') or {}
check('图片卡片比文字卡片高，图片看得清', hs.get('图片',0)>=hs.get('文字',0)+60, hs)
want_groups=[]
for m in (1, DAY+10, 2*DAY+5, 20*DAY):
    if day_title(m) not in want_groups: want_groups.append(day_title(m))
check('按日子分组：今天、昨天、一周内每天一组，再早的按月', groups()==want_groups, (groups(), want_groups))
foot=text_of('.cb-foot')
check('底栏写着 ⌘S 收藏、⌘1–9，没有「右键更多」', '⌘S 收藏' in foot and '⌘1–9' in foot and '右键更多' not in foot, foot)
check('刚打开选中最新的一条', selected().startswith('文字|今天复制'), selected())
check('链接显示网站和地址', text_of('.cb-card.is-link .cb-link-host')=='github.com', text_of('.cb-card.is-link .cb-link-host'))
check('颜色显示色块', js('getComputedStyle(document.querySelector(".cb-card.is-color .cb-swatch")).backgroundColor')=='rgb(47, 107, 255)')
check('代码用等宽字体', 'mono' in (js('getComputedStyle(document.querySelector(".cb-card.is-code .cb-text")).fontFamily') or '').lower() or 'Menlo' in (js('getComputedStyle(document.querySelector(".cb-card.is-code .cb-text")).fontFamily') or ''))
check('来源应用', texts('.cb-card .cb-app')[:3]==['微信','Safari','截图'], texts('.cb-card .cb-app')[:3])
im=js('(()=>{const i=document.querySelectorAll(".cb-card.is-image img")[0];return i&&[i.complete,i.naturalWidth,i.naturalHeight,i.src.includes("/thumb")]})()')
wait_for('document.querySelectorAll(".cb-card.is-image img")[0].naturalWidth>0', 5)
im=js('(()=>{const i=document.querySelectorAll(".cb-card.is-image img")[0];return [i.naturalWidth,i.naturalHeight,i.src.includes("/thumb")]})()')
check('图片直接显示，大图用缩略图', im and im[0]==640 and im[1]==360 and im[2], im)
check('图片写着尺寸和大小', texts('.cb-card.is-image .cb-meta')[0].startswith('1600 × 900'), texts('.cb-card.is-image .cb-meta'))
check('小图不另做缩略图', wait_for('document.querySelectorAll(".cb-card.is-image img")[1]?.naturalWidth===40', 4))
f=texts('.cb-card.is-files')
check('多个文件：列出前两个，再说还有几个', '还有 2 个' in f[0] and '报告.pdf' in f[0], f)
check('一个文件：写着在哪个文件夹', '报告.pdf' in f[1] and 'pocket-clip-' in f[1], f)
shot('clip-cards')

# ================= 键盘 =================
key('ArrowDown'); wait(0.2); check('↓ 到下一行同一列', selected().startswith('代码'), selected())
key('ArrowRight'); wait(0.2); check('→ 下一张', selected().startswith('颜色'), selected())
key('ArrowDown'); wait(0.2); check('跨过分组往下走', selected().startswith('文件'), selected())
key('ArrowUp'); wait(0.2); key('ArrowUp'); wait(0.2); check('↑ 回到上面同一列', selected().startswith('链接'), selected())
key('ArrowRight'); wait(0.2)

# ================= 预览 =================
key(' '); wait(0.4)
check('空格打开预览，看原图', js('!!document.querySelector(".cb-peek")') and 'big' not in (js('document.querySelector(".cb-peek-body img")?.src') or '') and '/image' in (js('document.querySelector(".cb-peek-body img")?.src') or ''), js('document.querySelector(".cb-peek-body img")?.src'))
check('预览里写着第几条', text_of('.cb-peek-pos')=='3 / 10', text_of('.cb-peek-pos'))
click('.cb-peek-body img'); wait(0.3); a_=js('(()=>{const b=document.querySelector(".cb-peek-body.is-actual"),i=b&&b.querySelector("img");if(!i)return null;b.scrollLeft=0;return [Math.round(i.getBoundingClientRect().width*devicePixelRatio),Math.round(i.getBoundingClientRect().left-b.getBoundingClientRect().left),b.scrollWidth>b.clientWidth]})()')
check('点一下看原始大小，从左上角开始能滚动', a_ and a_[0]==1600 and a_[1]>=0 and a_[2], a_)
shot('clip-peek-image')
key('ArrowRight'); wait(0.3); check('→ 看下一条', text_of('.cb-peek-pos')=='4 / 10' and 'return a + b' in text_of('.cb-peek-text'), text_of('.cb-peek-pos'))
shot('clip-peek-code')
key('Escape'); wait(0.3); check('Esc 只关预览', js('!document.querySelector(".cb-peek")') and js('!!document.querySelector(".cb")'))
key(' '); wait(0.3); key('a'); wait(0.2); check('预览开着时直接打字：关掉预览', js('!document.querySelector(".cb-peek")'))
fill('.cb .fx-search-input', 'x'); wait(0.3); key(' '); wait(0.2); check('搜索框里有字时空格就是空格', js('!document.querySelector(".cb-peek")'))
key('y', **{CMD:True}); release(); wait(0.3); check('%sY 随时预览' % ('⌘' if CMD=='metaKey' else 'Ctrl+'), js('!!document.querySelector(".cb-peek")')); key(' ', **{CMD:False}); wait(0.2)
fill('.cb .fx-search-input', ''); wait(0.4)

# ================= 收藏和备注 =================
i=idx('链接')
js('document.querySelectorAll(".cb-card")[%d].querySelector(".cb-fav").click();1' % i); wait(0.5)
check('点卡片上的星星：收藏，排到最前面', groups()[0]=='收藏' and cards()[0].startswith('链接'), (groups(), cards()[:2]))
check('收藏以后还选着它', selected().startswith('链接'), selected())
menu=rclick('.cb-card', idx('图片'))
check('图片的右键菜单', menu==['粘贴','复制','预览','收藏','写备注…','识别文字','另存为…','删除'], menu)
check('菜单里的快捷键', '⌘S' in (js('[...document.querySelectorAll(".pk-ctx-item")].map(e=>e.innerText).join("|")') or ''))
shot('clip-menu')
menu_pick('收藏')
check('右键菜单里收藏', sorted(x.split('|')[0] for x in cards()[:2])==['图片','链接'], cards()[:3])
menu=rclick('.cb-card', idx('链接'))
check('链接的右键菜单：打开链接、翻译，收藏的写着取消收藏', menu==['粘贴','复制','预览','取消收藏','写备注…','打开链接','翻译','删除'], menu)
js('document.dispatchEvent(new KeyboardEvent("keydown",{key:"Escape",bubbles:true,cancelable:true}));1'); wait(0.2)
check('文件的右键菜单', rclick('.cb-card', idx('文件'))==['粘贴','复制','预览','收藏','写备注…','在文件夹中显示','删除'])
js('document.dispatchEvent(new KeyboardEvent("keydown",{key:"Escape",bubbles:true,cancelable:true}));1'); wait(0.2)
# 写备注：同时收藏，备注能搜到
rclick('.cb-card', next(i for i,c in enumerate(cards()) if '前天的会议' in c)); menu_pick('写备注'); wait(0.3)
check('写备注的小框，焦点在里面', js('document.activeElement===document.querySelector(".cb-note-card input")'))
fill('.cb-note-card input', '周会 纪要'); js('document.querySelector(".cb-note-card input").dispatchEvent(new KeyboardEvent("keydown",{key:"Enter",bubbles:true,cancelable:true}));1'); wait(0.6)
check('回车保存：写了备注的同时收藏，卡片上显示备注', js('!document.querySelector(".cb-note-card")') and '周会 纪要' in texts('.cb-card.is-favorite .cb-note') and groups()[0]=='收藏', (texts('.cb-card .cb-note'), groups()[:2]))
shot('clip-note')
fill('.cb .fx-search-input', 'zhjy'); wait(0.5)
check('按备注搜（拼音也行）', len(cards())==1 and '会议纪要' in cards()[0], cards())
fill('.cb .fx-search-input', ''); wait(0.4)
click_text('.cb .ui-seg button, .cb [role=radio]', '收藏') or js('[...document.querySelectorAll(".cb button")].find(b=>b.innerText.trim()=="收藏").click();1'); wait(0.5)
check('只看收藏的', sorted(x.split('|')[0] for x in cards())==['图片','文字','链接'], cards())
shot('clip-favorites')
js('[...document.querySelectorAll(".cb button")].find(b=>b.innerText.trim()=="全部").click();1'); wait(0.4)
li=idx('链接'); js('document.querySelectorAll(".cb-card")[%d].dispatchEvent(new MouseEvent("mousedown",{bubbles:true,cancelable:true}));1' % li); wait(0.2)
key('s', **{CMD:True}); release(); wait(0.5)
check('%sS 取消收藏：回到今天，排在最前' % ('⌘' if CMD=='metaKey' else 'Ctrl+'), groups().count('收藏')==1 and len(cards())==10 and [c for c in cards() if c.startswith('链接')] and groups()[1]=='今天', (groups(), cards()[:4]))

# ================= 按时间搜、分组收起、浮动时间 =================
fill('.cb .fx-search-input', '昨天'); wait(0.5)
check('搜「昨天」：认成时间，只列昨天复制的', text_of('.cb-time-chip')=='昨天' and sorted(x.split('|')[0] for x in cards())==['图片','文件','文件'], (text_of('.cb-time-chip'), cards()))
fill('.cb .fx-search-input', '昨天 数据'); wait(0.5)
check('时间加关键词', len(cards())==1 and cards()[0].startswith('文件'), cards())
fill('.cb .fx-search-input', '昨天'); wait(0.4); click('.cb-time-chip button'); wait(0.5)
check('点掉时间标签就按字面搜', js('!document.querySelector(".cb-time-chip")') and len(cards())==0, cards())
fill('.cb .fx-search-input', '最近2天'); wait(0.5)
check('最近 2 天', text_of('.cb-time-chip')=='最近 2 天' and len(cards())==8, (text_of('.cb-time-chip'), len(cards())))
fill('.cb .fx-search-input', ''); wait(0.4)
yi=groups().index('昨天')
js('document.querySelectorAll(".cb-group-title")[%d].click();1' % yi); wait(0.3)
check('点分组标题收起', js('document.querySelectorAll(".cb-group")[%d].classList.contains("is-collapsed")' % yi) and len(cards())==7, len(cards()))
key('Escape'); wait(0.3); open_clip(); wait(0.5)
check('下次打开还收着', len(cards())==7 and '昨天' in groups(), (len(cards()), groups()))
js('document.querySelectorAll(".cb-group-title")[%d].click();1' % groups().index('昨天')); wait(0.3)
check('再点展开', len(cards())==10, len(cards()))
st=js('(()=>{const b=document.querySelector(".cb-scroll");if(b.scrollHeight<=b.clientHeight+40)return "short";b.scrollTop=b.scrollHeight;b.dispatchEvent(new Event("scroll"));return 1})()'); wait(0.15)
if st=='short':
    print('    列表不够长，不检查滚动时的时间')
else:
    stamp=text_of('.cb-stamp')
    import re
    m=re.match(r'^(.+) (\d\d:\d\d)$', stamp)
    check('滚动时右边浮出看到的是哪天、几点', bool(m) and any(m.group(1).startswith(t.split(' ')[0].rstrip('月')) or t==m.group(1) for t in groups()), (stamp, groups()))
    shot('clip-stamp'); wait(1.1)
    check('停下来一会儿就收起', js('!document.querySelector(".cb-stamp")'))
    js('document.querySelector(".cb-scroll").scrollTop=0;1')

# ================= 删除、粘贴 =================
n=len(cards()); js('document.querySelectorAll(".cb-card")[%d].dispatchEvent(new MouseEvent("mousedown",{bubbles:true,cancelable:true}));1' % idx('颜色')); wait(0.2)
check('点一下选中，焦点还在搜索框里', selected().startswith('颜色') and js('document.activeElement===document.querySelector(".cb .fx-search-input")'), selected())
key('Backspace', **{CMD:True}); wait(0.5)
check('删除选中的那条，选中挪到下一条', len(cards())==n-1 and not any(x.startswith('颜色') for x in cards()) and selected()!='', (len(cards()), selected()))
p0=js('mygo.call("E2E.Pastes")')
press(CMD=='metaKey' and 'Meta' or 'Control', 'MetaLeft' if CMD=='metaKey' else 'ControlLeft', **{CMD:True}); wait(0.2)
check('按住 %s 时前九张标上数字' % ('⌘' if CMD=='metaKey' else 'Alt'), badges()[:2]==[('⌘' if CMD=='metaKey' else 'Alt+')+'1',('⌘' if CMD=='metaKey' else 'Alt+')+'2'], badges()[:3])
key('2', **{CMD:True}); release(); wait(0.8)
check('%s2 直接粘贴第二张，主窗口收起' % ('⌘' if CMD=='metaKey' else 'Ctrl+'), js('mygo.call("E2E.Pastes")')==p0+1 and not visible(), (p0, js('mygo.call("E2E.Pastes")'), visible()))

# ================= 独立窗口：回车是复制 =================
js('mygo.call("Catalog.Detach","module:clipboard")'); wait(1.6)
w=window_by('f=clipboard')
if w:
    check('独立窗口里也是卡片', open_clip(w['id']))
    wait(0.5)
    sz=js('[innerWidth,innerHeight]', w['id'])
    cols=js('(()=>{const n={};for(const e of document.querySelectorAll(".cb-card")){const t=Math.round(e.getBoundingClientRect().top);n[t]=(n[t]||0)+1}return Math.max(...Object.values(n))})()', w['id'])
    check('宽一点的窗口一行放得下更多', cols>=3, (sz, cols))
    p0=js('mygo.call("E2E.Pastes")', w['id'])
    key('Enter', w['id']); wait(0.5)
    check('独立窗口里回车只复制，不去粘贴', js('mygo.call("E2E.Pastes")', w['id'])==p0, p0)
    check('独立窗口的右键菜单没有粘贴', rclick('.cb-card', 0, w['id'])[:2]==['复制','预览'], rclick('.cb-card', 0, w['id']))
    shot('clip-detached', w['id'])
    close_window(w)
else:
    check('剪贴板可以开成独立窗口', False)

# ================= 深色 =================
config('c.appearance.theme="dark"'); wait(0.6)
open_clip(); wait(0.6); key('ArrowDown'); wait(0.2); shot('clip-dark')
key(' '); wait(0.3); shot('clip-dark-peek'); key('Escape'); wait(0.2)
config('c.appearance.theme="light"'); wait(0.4)
press('Escape'); wait(0.2)

import shutil; shutil.rmtree(box, ignore_errors=True)
print('ALL OK' if not fails else 'FAILS '+str(fails)); sys.exit(bool(fails))
