#!/usr/bin/env python3
"""端到端测试：拖边缘变独立窗口、JSON 编辑区折叠、截图、文件格式分析。

    POCKET_E2E_FLOW=$PWD/tools/e2e/toolkit.py tools/e2e/run.sh

和 flow.py 一样只派发页面里的合成事件，不发送真实按键。"""
import os, re
_flow=os.path.join(os.path.dirname(os.path.abspath(__file__)),'flow.py')
_src=open(_flow).read()
exec(compile(_src[:_src.index('\nshow()\n')],'flow-prelude','exec'))

def bounds(w): return js('mygo.call("E2E.Bounds",%d)' % w)
def drag(sel, dx, dy, steps=4, drop=True, win=None):
    """按住一个元素拖动（合成的指针事件，不动真实的鼠标）。"""
    js('''(async()=>{const el=document.querySelector(%s);el.setPointerCapture=()=>{};const r=el.getBoundingClientRect();
      const x=r.left+r.width/2,y=r.top+r.height/2;
      const ev=(t,i)=>el.dispatchEvent(new PointerEvent(t,{bubbles:true,cancelable:true,button:0,buttons:1,pointerId:1,clientX:x+%d*i,clientY:y+%d*i,screenX:500+%d*i,screenY:400+%d*i}));
      ev("pointerdown",0);for(let i=1;i<=%d;i++){ev("pointermove",i/%d);await new Promise(r=>setTimeout(r,40))}%s return 1})()''' % (json.dumps(sel),dx,dy,dx,dy,steps,steps,'ev("pointerup",1);' if drop else ''), win)
VIEW='document.querySelector(".jx-work:not([hidden]) .jx-editor .cm-content").cmTile.root.view'
def open_json():
    for _ in range(3): # 应用刚启动时搜索结果可能还没准备好
        open_feature('json')
        if wait_for('!!document.querySelector(".jx-work:not([hidden]) .cm-content")'): return True
        show()
    return False
def fill_json(value, win=None):
    js('(()=>{const v=%s;v.dispatch({changes:{from:0,to:v.state.doc.length,insert:%s}});return 1})()' % (VIEW, json.dumps(value)), win)
def close_detached():
    for _ in range(6):
        w=window_by('feature.html')
        if not w: return
        close_window(w)

# ================= JSON：节点详情、编辑区折叠 =================
show(); open_json()
doc=json.dumps({"order":{"id":1,"items":[{"sku":"A-1","count":2},{"sku":"B-7","count":1}]},"tags":["a","b","c"],"ok":True},indent=2)
fill_json(doc); wait(0.6)
rect=lambda sel: js('(()=>{const r=document.querySelector(%s)?.getBoundingClientRect();return r&&[r.top,r.bottom,r.height].map(Math.round)})()' % json.dumps(sel))
shot('json-open')
side=rect('.jx-explorer'); click('.jx-inspector button[title="收起节点详情"]') ; wait(0.5)
tree,ins=rect('.jx-explorer > :first-child'),rect('.jx-inspector')
check('收起节点详情后还留着标题栏', js('!!document.querySelector(".jx-inspector.is-folded")') and ins and ins[2]>=36, ins)
check('收起后右侧是占满的', ins and abs(ins[1]-side[1])<=1 and ins[0]-tree[1]<=12, (side,tree,ins))
shot('json-folded-inspector')
js('document.querySelector(".jx-inspector .jx-card-head").click();1'); wait(0.4)
check('点标题栏就能展开回来', js('!document.querySelector(".jx-inspector.is-folded")') and rect('.jx-inspector')[2]>80, rect('.jx-inspector'))

lines=lambda: js('document.querySelectorAll(".jx-work:not([hidden]) .jx-editor .cm-line").length')
chips=lambda: texts('.jx-work:not([hidden]) .jx-editor .jx-fold-chip')
total=lines()
check('行号旁边有收起的箭头', js('document.querySelectorAll(".jx-fold-mark.is-open").length')==6, js('document.querySelectorAll(".jx-fold-mark.is-open").length'))
click('button[title^="收起全部括号"]'); wait(0.3)
check('一键收起：看得到第一层的键', lines()==5 and chips()==['2 项','3 项'], (lines(),chips()))
shot('json-folded')
click('.jx-fold-chip'); wait(0.3)
check('点开一个，里面一层还是收着的', chips()==['2 项','3 项'] and lines()==8, (lines(),chips()))
click('button[title^="展开全部括号"]'); wait(0.3)
check('一键展开', lines()==total and not chips(), (lines(),chips()))
js('[...document.querySelectorAll(".jx-editor .cm-foldGutter .cm-gutterElement")].find(e=>e.querySelector(".jx-fold-mark.is-open")&&e.offsetHeight)?.dispatchEvent(new MouseEvent("click",{bubbles:true,cancelable:true,clientX:0,clientY:document.querySelector(".jx-editor .cm-line").getBoundingClientRect().top+4}));1'); wait(0.3)
check('点箭头收起这一对括号', lines()==1 and chips()==['3 项'], (lines(),chips()))
click('button[title^="展开全部括号"]'); wait(0.2); click('button[title^="收起全部括号"]'); wait(0.2)
check('收起以后内容不变', js(VIEW+'.state.doc.toString()')==doc)
fill_json('{"a":{"b":[1,2]},"c":[]}'); wait(0.3); click('button[title^="收起全部括号"]'); wait(0.3)
check('压成一行的也能收', chips()==['1 项'], chips())

# ================= JSON：示例 =================
fill_json(''); wait(0.5)
check('源码空白时节点树里有「填入示例」', click_text('.jx-work:not([hidden]) .jx-tree-panel .jx-empty-card button', '填入示例')); wait(0.6)
check('填进去的是示例订单，能解析', (js(VIEW+'.state.doc.toString()') or '').startswith('{\n  "code": 0') and js('document.querySelectorAll(".jx-work:not([hidden]) .jx-row").length')>3)
ntabs=len(texts('.jx-tabs .jx-tab-label'))
click('.jx-work:not([hidden]) button[title="在新标签里打开示例 JSON"]'); wait(0.6)
check('源码不空时，示例在新标签里打开', texts('.jx-tabs .jx-tab-label')[-1:]==['示例'] and len(texts('.jx-tabs .jx-tab-label'))==ntabs+1, texts('.jx-tabs .jx-tab-label'))

# ================= 拖边缘：自动变成独立窗口 =================
check('搜索结果页没有拖动条', (press('Escape'), wait(0.3), js('document.querySelectorAll(".pk-edge").length'))[2]==0)
open_json(); fill_json('{"keep":"me"}'); wait(0.6)
p=panel_id(); b0=bounds(p); n0=len(windows())
js('document.querySelector(".pk-edge.is-e").setPointerCapture=()=>{};1')
drag('.pk-edge.is-se', 2, 1); wait(0.4)
check('轻轻碰一下边缘不算调整大小', bounds(p)==b0 and len(windows())==n0 and visible(), (b0,bounds(p)))
drag('.pk-edge.is-se', 120, 60, drop=False); wait(0.4)
mid=bounds(p)
check('拖的时候窗口跟着变大', mid==[b0[0],b0[1],b0[2]+120,b0[3]+60], (b0,mid))
fit=js('(()=>{const r=document.querySelector(".pk-panel").getBoundingClientRect(),f=document.querySelector(".pk-footer").getBoundingClientRect(),e=document.querySelector(".pk-feature").getBoundingClientRect();return [Math.round(r.width-innerWidth),Math.round(r.height-innerHeight),Math.round(f.bottom-innerHeight),Math.round(f.top-e.bottom)]})()')
check('页面撑满拖大的窗口', fit and all(abs(v)<=1 for v in fit), fit)
shot('resizing')
js('document.querySelector(".pk-edge.is-se").dispatchEvent(new PointerEvent("pointerup",{bubbles:true,pointerId:1}));1'); wait(2.0)
w=window_by('feature.html')
check('松手后变成独立窗口', w is not None and not visible(), [x['url'] for x in windows()])
if w:
    check('独立窗口接在原来的位置和大小上', bounds(w['id'])==mid, (mid,bounds(w['id'])))
    check('已经输入的内容带过去', js(VIEW+'.state.doc.toString()', w['id'])=='{"keep":"me"}')
    shot('resized-detached', w['id'])
show(); typed(''); wait(0.5)
# 多了一个独立窗口，程序坞会宽一点，居中的位置跟着差几个像素。
b1=bounds(p); check('主窗口回到原来的位置', abs(b1[0]-b0[0])<=12 and b1[1:3]==b0[1:3], (b0,b1))
close_detached()
show(); open_feature('b64'); wait(0.4); b0=bounds(p)
drag('.pk-edge.is-w', -80, 0); wait(1.8); w=window_by('feature.html')
check('拖左边：右边不动', w is not None and bounds(w['id'])[0]==b0[0]-80 and bounds(w['id'])[2]==b0[2]+80, (b0, w and bounds(w['id'])))
close_detached()

# ================= 截图 =================
# 画面是假的（每个像素的颜色由位置决定），不读真实的屏幕，也不需要「屏幕录制」权限。
def png_pixels(path):
    """读 PNG 的大小和左上角的颜色（Go 写的：8 位，不隔行）。"""
    import struct, zlib
    data=open(path,'rb').read(); w,h=struct.unpack('>II',data[16:24]); pos=8; z=b''
    while pos<len(data):
        n,t=struct.unpack('>I4s',data[pos:pos+8])
        if t==b'IDAT': z+=data[pos+8:pos+8+n]
        pos+=12+n
    raw=zlib.decompress(z); return w,h,tuple(raw[1:4])
def config(code):
    r=js('mygo.call("Launcher.Config").then(v=>{const c=v.config;%s;return mygo.call("Settings.Save",c)}).then(()=>"ok",e=>e.message)'%code); wait(0.4); return r
def overlays(): return [w for w in windows() if 'capture.html' in w['url']]
def shoot(action):
    """开始截图，返回鼠标所在显示器上的框选窗口。"""
    js('mygo.call("E2E.Shoot",%s);1' % json.dumps(action), p)
    for _ in range(60):
        for w in overlays():
            if w['visible'] and js('!!document.querySelector(".cp-image")', w['id']): return w['id']
        wait(0.05)
    return None
def pointer(win, *events):
    """在框选界面上派发指针事件：(类型, x, y[, 按键])，单位是页面的像素。"""
    js('''(async()=>{Element.prototype.setPointerCapture=()=>{};for(const [t,x,y,b] of %s){const el=document.elementFromPoint(x,y);
      el.dispatchEvent(new PointerEvent(t,{bubbles:true,cancelable:true,pointerId:1,button:b||0,clientX:x,clientY:y}));await new Promise(r=>setTimeout(r,30))}return 1})()''' % json.dumps(events), win); wait(0.1)
def key(win, k, **mods): js('window.dispatchEvent(new KeyboardEvent("keydown",%s));1' % json.dumps(dict(key=k,bubbles=True,cancelable=True,**mods)), win); wait(0.12)
def gone():
    for _ in range(30):
        if not [w for w in overlays() if w['visible']]: return True
        wait(0.05)
    return False
def result():
    for _ in range(40):
        r=js('mygo.call("E2E.LastShot")', p)
        if r: return r
        wait(0.05)
size=lambda o: js('document.querySelector(".cp-size")?.innerText', o)
pixel=lambda x,y: (x//8%256, y//4%256, (x//8+y//8)%256)

show(); typed('jt'); r=rows(); check('jt 的第一条命令还是截图识别文字，后面有截图到剪贴板', [x for x in r if '截图' in x][:1]==['截图识别文字'] and '截图到剪贴板' in r, r[:5]); typed('jp'); r=rows(); check('jp 搜得到截图到剪贴板', '截图到剪贴板' in r[:2], r[:3]); typed('')
js('mygo.call("E2E.FakeScreen")', p); config('c.ocr.capture="builtin"'); js('mygo.call("Launcher.Hide")', p); wait(0.3)
t=time.time(); o=shoot('copy'); check('打开框选界面', o is not None); print('     第一次打开用了 %.2f 秒' % (time.time()-t))
if o:
    k=js('document.querySelector(".cp-image").naturalWidth/innerWidth', o)
    full=js('mygo.call("E2E.Displays")', p); check('盖住整个显示器，包括菜单栏', bounds(o) in full, (bounds(o),full))
    check('键盘焦点在框选界面上', wait_for('document.hasFocus()', win=o), js('[document.hasFocus(),document.visibilityState]', o))
    pointer(o,('pointermove',300,300)); check('还没选时认出鼠标下面的窗口，有放大镜', size(o) is not None and js('!!document.querySelector(".cp-lens canvas")', o)); shot('capture-hover', o)
    lens=js('document.querySelector(".cp-lens p").innerText', o) or ''; at_=re.search(r'(\d+), (\d+)', lens) # 按它显示的坐标核对：真实的鼠标可能正好动了一下
    check('放大镜里的颜色是对的', at_ and '#%02X%02X%02X' % pixel(int(at_[1]),int(at_[2])) in lens, lens)
    pointer(o,('pointerdown',200,150),('pointermove',350,250),('pointermove',499,349)); check('拖动时显示大小', size(o)=='%d × %d' % (int(499*k)-int(200*k)+1,int(349*k)-int(150*k)+1), size(o)); shot('capture-drag', o)
    pointer(o,('pointerup',499,349)); bar=texts('.cp-bar button', o); check('松开后出现工具条', bar and '复制' in bar[-1], bar); shot('capture-picked', o)
    w0=size(o).split(' × '); key(o,'ArrowRight'); key(o,'ArrowRight',shiftKey=True); w1=size(o).split(' × ')
    check('方向键微调', int(w1[0])==int(w0[0])-1 and w1[1]==w0[1], (w0,w1))
    pointer(o,('pointerdown',350,250),('pointermove',380,260),('pointermove',450,300),('pointerup',450,300)); check('按住中间能挪动', size(o).split(' × ')==w1, (size(o),w1))
    box=lambda: js('(()=>{const r=document.querySelector(".cp-select").getBoundingClientRect();return [r.left,r.top,r.right,r.bottom]})()', o)
    sel=box(); x,y=sel[2]-1,sel[3]-1
    js('''(async()=>{const el=document.querySelector(".cp-handle.is-se");for(const [t,x,y] of %s){el.isConnected;(t==="pointerdown"?el:document.querySelector(".cp-root")).dispatchEvent(new PointerEvent(t,{bubbles:true,pointerId:1,button:0,clientX:x,clientY:y}));await new Promise(r=>setTimeout(r,30))}return 1})()''' % json.dumps([('pointerdown',x,y),('pointermove',x+20,y+20),('pointermove',x+50,y+40),('pointerup',x+50,y+40)]), o); wait(0.1); w2=size(o).split(' × ')
    check('拖角能调整大小', abs(int(w2[0])-int(w1[0])-50*k)<=1 and abs(int(w2[1])-int(w1[1])-40*k)<=1, (w1,w2,k))
    sel=[round(v*k) for v in box()]
    key(o,'Enter'); r=result(); check('回车完成，框选界面收起', gone() and r and r[0]=='copy', r)
    if r:
        pw,ph,c=png_pixels(r[1]); check('截下来的就是选的那一块', [str(pw),str(ph)]==w2 and c==pixel(sel[0],sel[1]), (pw,ph,c,w2,sel))
        wait(0.4); check('图片进了剪贴板', js('mygo.call("OCR.ClipboardImage").then(p=>!!p)', p))
    t=time.time(); o=shoot('ocr'); print('     再次打开用了 %.2f 秒' % (time.time()-t)); check('再截一次不重新开窗口', o is not None and len(overlays())==len(full), len(overlays()))
    check('上次选的没有留下来', not js('!!document.querySelector(".cp-bar")', o))
    pointer(o,('pointermove',200,200),('pointerdown',200,200),('pointermove',400,300),('pointermove',420,320),('pointerup',420,320)); check('主要的按钮跟着命令变', '识别文字' in texts('.cp-bar button', o)[-1])
    pointer(o,('pointerdown',800,100,2)); check('右键：先取消选好的', not js('!!document.querySelector(".cp-bar")', o) and bool([w for w in overlays() if w['visible']]))
    pointer(o,('pointerdown',800,100,2)); r=result(); check('再按右键退出', gone() and r==['',''], r)
    o=shoot('ocr'); key(o,'Escape'); check('Esc 退出', gone() and result()==['',''])
    config('c.ocr.captureInstant=true'); o=shoot('copy'); pointer(o,('pointermove',200,200),('pointerdown',200,200),('pointermove',300,300),('pointermove',320,320),('pointerup',320,320)); r=result()
    check('设成松开就完成时不用确认', gone() and r and r[0]=='copy', r)
    config('c.ocr.captureInstant=false')
    js('mygo.call("Launcher.OpenSettings","ocr")', p); wait(1.4); s=window_by('settings.html')
    if s: shot('settings-ocr', s['id']); close_window(s)

# ================= 文件格式分析 =================
import random, shutil, tempfile, zipfile
close_detached(); box=tempfile.mkdtemp(prefix='pocket-filetype-'); at=lambda n: os.path.join(box,n)
shutil.copy('shots/json-open.png', at('照片.jpg')) # 前面截的图，是 PNG
with zipfile.ZipFile(at('合同 v1.2'),'w') as z:
    z.writestr('[Content_Types].xml','<Types><Override ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>'); z.writestr('word/document.xml','<w/>')
open(at('笔记.md'),'w').write('# 标题\n\n一些文字\n')
open(at('坏掉的.mp4'),'wb').write(random.Random(7).randbytes(30000))
open(at('没下完.zip'),'wb').close()
names=['照片.jpg','合同 v1.2','笔记.md','坏掉的.mp4','没下完.zip']
verdict=lambda w=None: js('document.querySelector(".ft-verdict")?.innerText.replace(/\\n/g," ")', w) or ''

show(); typed('wjgs'); check('搜得到文件格式分析', rows()[:1]==['文件格式分析'], rows()[:3])
open_feature('wjgs'); check('没有文件时说明怎么用', '把文件拖进来' in text_of('.ft-empty h3'), text_of('.ft-empty')); shot('filetype-empty'); press('Escape'); wait(0.3)
js('mygo.call("E2E.SummonFiles",%s)' % json.dumps([at('照片.jpg')])); wait(0.9)
r=rows(); check('带着文件唤出时有「文件格式分析」', '文件格式分析' in r, r); typed('geshi'); press('Enter')
check('看出扩展名不对', wait_for('!!document.querySelector(".ft-verdict")') and 'PNG 图片' in verdict() and '改成 .png' in verdict(), verdict())
check('标出对上特征的字节', js('[...document.querySelectorAll(".ft-hex span .is-hit")].slice(0,4).map(e=>e.innerText).join("")')=='89504E47'); check('读出图片尺寸', '像素' in text_of('.ft-info'), text_of('.ft-info')); wait(0.4); shot('filetype-wrong')
js('[...document.querySelectorAll(".ft-verdict button")].pop().click();1'); wait(0.7)
check('一键改成正确的扩展名', os.path.exists(at('照片.png')) and not os.path.exists(at('照片.jpg')) and '对得上' in verdict(), (os.listdir(box),verdict()))
js('document.querySelector(".ft-verdict button").click();1'); wait(0.7); check('可以改回去', os.path.exists(at('照片.jpg')) and '改成 .png' in verdict(), (os.listdir(box),verdict()))
press('Escape'); wait(0.3)
js('mygo.call("E2E.SummonFiles",%s)' % json.dumps([at(n) for n in names])); wait(0.9); typed('geshi'); press('Enter'); wait_for('!!document.querySelector(".ft-list")')
items=texts('.ft-item'); check('几个文件一起分析', len(items)==5 and 'PNG' in items[0] and 'Word' in items[1] and '认不出' in items[3] and '空的' in items[4], items)
check('一致的不提建议', js('document.querySelectorAll(".ft-item.is-ok").length')==1, items); js('document.querySelectorAll(".ft-item")[1].click();1'); wait(0.5); shot('filetype-list')
js('document.querySelectorAll(".ft-item")[3].click();1'); wait(0.3); check('认不出时说明可能的原因', '损坏' in verdict() and '字节很随机' in text_of('.ft-info'), (verdict(),text_of('.ft-info'))); shot('filetype-unknown')
js('[...document.querySelectorAll(".ft-page .fx-toolbar button")].pop().click();1'); wait(0.9)
check('一次改正全部，名字里的点不会弄丢', sorted(os.listdir(box))==sorted(['照片.png','合同 v1.2.docx','笔记.md','坏掉的.mp4','没下完.zip']), os.listdir(box))
click('.pk-detach'); wait(1.6); d=window_by('feature.html')
check('分离成独立窗口时带着这些文件', d and wait_for('document.querySelectorAll(".ft-item").length===5', win=d['id']), d)
if d: wait(0.5); shot('filetype-detached', d['id'])
close_detached(); shutil.rmtree(box)

print('ALL OK' if not fails else 'FAILS '+str(fails)); sys.exit(bool(fails))
