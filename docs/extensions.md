# 扩展

核心只保留启动器本身和一批小工具。体积大的、不是人人都要的功能做成**扩展包**：
一个 zip，装上才有，停用或卸载之后不占任何资源。官方扩展包也是这么来的：

| 扩展包 | 里面的工具 | 关键词 |
| --- | --- | --- |
| 写作与代码（`editors`） | Markdown 笔记、代码草稿、文本对比 | `md` `note` `笔记`、`scratch` `code` `草稿`、`diff` `对比` |
| 桌面宠物（`pet`） | 一只可以养的 3D 小狸猫 | `pet` `宠物` |
| 口袋直传（`peer`，API 2） | IPv6 点对点文件传输 | `peer` `直传` `传输` |
| 超级马力欧兄弟 3（`mario3`） | NES 游戏运行窗口（商店包不含 ROM；[从游戏源码构建本地版](mario3.md)） | `mario3` `smb3` `马力欧` |
| 待办清单（`todo`，API 3） | 清单与分组、今天 / 最近 7 天 / 日历 / 看板 / 四象限、子任务、标签、优先级、重复；一句话添加，到点提醒。见[待办清单](#待办清单) | `todo` `db` `待办` `任务` |
| SQL 助手（`sql-toolkit`） | 四库方言 IN 拼接（保序/反查缺失）、集合比对与表格转 SQL、MyBatis 日志还原、DDL 转实体、变量收藏夹与运维速查；`.sql` / `.log` / `.csv` 等文本文件拖进窗口按内容自动分到对应页签，`⌘/Ctrl+1…5` 切页签，`⌘/Ctrl+Enter` 复制结果 | `sql` `sqlin` `mybatis` `ddl` `数据库` |
| 开发者雷达（`dev-radar`，API 4） | 监听端口查询与一键优雅/强制结束进程、`~/.ssh/config` 主机直连、本地 Git 仓库快速打开 | `port` `dk` `ssh` `repo` `radar` |

### 待办清单

输入 `todo` 打开；`todo 明天下午3点开会` 会把后面的话直接带进添加框，回车就加好。选中一段文字唤出主窗口，也能「添加到待办清单」。

**一句话添加。** 下面这些会边输入边认出来，列在输入框下方，认错了点叉就不认：

| 写法 | 例子 |
| --- | --- |
| 日期和时间 | `明天下午3点`、`周五`、`下周三`、`12月25日`、`月底`、`三天后`、`半小时后`、`今晚` |
| 重复 | `每天早上8点`、`每个工作日`、`每周一、三、五`、`每月15号`、`每年3月8日`、`每隔一天` |
| 提前提醒 | `提前10分钟提醒`、`提前一天` |
| 优先级 | `!高` `!中` `!低`，或 `!!!` `!!` `!` |
| 标签、清单 | `#工作`、`~清单名`（输入 `#` `~` `!` 会列出可选的） |

粘贴几行文字，就是一次加几个任务。

**查看：** 今天（含已过期）、最近 7 天、收集箱、全部、已完成；日历里拖动就是改期，点某一天就在那天添加；四象限按优先级分四格；每个清单可以分组，并切换成看板。清单能放进分组、换颜色、归档。

**任务：** 子任务、备注、标签、四档优先级、置顶、放弃。完成重复任务时，这一次留一条记录，任务挪到下一次；拖了几天才完成，会跳过已经过去的几次。删除的任务在垃圾桶里留 30 天。

**键盘：** `⌘N` / `Ctrl+N` 添加，`⌘F` / `Ctrl+F` 搜索，`↑` `↓` 选择（按住 `Shift` 多选），空格完成，回车编辑，`Alt+0…3` 改优先级，`Delete` 删除，`⌘K` / `Ctrl+K` 打开菜单，`⌘Z` / `Ctrl+Z` 撤销。

**提醒**由主程序负责，待办清单没开着也会通知；点通知直接打开那个任务，可以选择 10 分钟、1 小时或明天再提醒。主程序退出期间不会通知，下次启动时补上。

数据只在本机（`data/plugins/todo-files/todo.json`），不联网同步。每天第一次打开时自动备份，保留最近七份；左下角可以导出和恢复。

## 安装、停用、卸载

1. **在线安装 / 更新（推荐）**：打开**设置 → 扩展**（搜索框里输入「扩展商店」或 `kzsd` 也能直达），在「商店」里可直接一键安装、查看更新日志或全部更新（可在右上角「下载源」设置 GitHub 加速镜像，下载时会自动校验 SHA-256）。校验值来自扩展索引，而索引本身也经过镜像下载，所以这只能查出下载出错，查不出镜像有意的改动；请只用信得过的镜像。主程序更新另有发布者签名，不受镜像影响。
2. **本地 / 离线安装**：从 [Releases](https://github.com/mytlx/yojigen-pocket/releases) 下载需要的 `<id>-<版本>.zip`，在**设置 → 扩展**点“安装扩展…”多选，或者一次**把一个或多个 `.zip` 直接拖进设置窗口**批量安装。装同一个扩展的新版本就是升级，数据不动。
3. 在同一页可以停用（保留文件和数据，但不参与搜索、不启动任何东西）和卸载（可选是否一并删除数据）。
   道具库里扩展工具的卡片也有开关：只有一个工具的扩展，这个开关就是停用整个扩展；多工具的扩展只停那一个工具（搜不到、快捷键不响应、悬浮窗关掉），后台程序照常。
   整个停用的扩展，它的卡片在道具库里灰着显示、标着“扩展已停用”，打开其中任何一张就是重新启用这个扩展。

也可以直接把解压后的文件夹放进用户目录的 `plugins/` 里，效果一样。

扩展的数据都在用户目录下：

| 位置 | 内容 |
| --- | --- |
| `plugins/<id>/` | 扩展本身 |
| `data/plugins/<id>.json` | `storage` 存的键值 |
| `data/plugins/<id>-files/` | 扩展的私有文件目录 |
| `data/plugins/<id>-reminders.json` | 登记了、还没到点的定时提醒 |
| `notes/`、`scratches/` 等 | 扩展在清单里声明的用户目录（卸载时不会删） |

## 写一个扩展

最小的扩展是一个文件夹加两个文件：

```
plugins/hello/
  plugin.json
  index.html
```

```json
{ "name": "打个招呼", "icon": "👋", "keywords": ["hello"], "main": "index.html", "height": 200 }
```

```html
<script src="/__pocket.js"></script>
<button onclick="pocket.ui.copy('你好')">复制一句你好</button>
```

文件夹名就是扩展的 id，只能用小写字母、数字和连字符。改完文件不用重启，重新打开工具即可。
不想从零写的话，在「设置 → 扩展」里点「新建扩展…」，填一个 ID 就会在 `plugins/<ID>/` 下生成一个能直接运行的例子：
一个能复制、能记住内容的小页面，用到了 `copyText`、`notify` 和存储。（早期版本附带过一个 `plugins/color-tool`，
它和内置的「颜色转换」重复，已经不再预装；目录里还有的话可以直接卸载。）

要用构建工具（TypeScript、Preact、打包依赖），参考仓库里的 `extensions/`：每个子目录是一个扩展，
`bun run build:ext` 会逐个构建并打成 `build/extensions/<id>-<版本>.zip`（加参数可单独打某个，如 `bun tools/build-extensions.ts editors`）。
`extensions/sdk/pocket.ts` 是宿主接口的类型定义。

如需单独发布某个官方扩展，在更新对应 `plugin.json` 的 `version` 后，可在 GitHub Actions 手动运行 **Release Extension**，或推送 `ext-<id>-v<版本>` 标签（例如 `ext-editors-v1.0.1`）；CI 会生成独立 Release 并同步更新固定预发布标签 `extensions` 下的在线索引 `extensions.json`（含 `changelog` 与 `sha256`）。

### 清单 plugin.json

```jsonc
{
  "id": "editors",            // 可省略，默认是文件夹名
  "name": "写作与代码",
  "version": "1.0.0",
  "author": "…",
  "api": 1,                   // 需要的宿主接口版本；比应用支持的新时不加载，并提示升级应用
  "description": "…",
  "icon": "📝",               // emoji、svg:<内置图标名>，或扩展目录里的图片路径

  // 一个扩展可以带多个工具，它们共用同一份代码和依赖。
  // 只有一个工具时可以不写 tools，把下面这些字段直接写在最外层。
  "tools": [
    {
      "id": "notes",
      "title": "Markdown 笔记",
      "description": "…",
      "icon": "svg:notebook",
      "category": "效率工具",          // 道具库里的分类，默认“扩展”
      "keywords": ["md", "note", "笔记"],
      "entry": "index.html",           // 默认取最外层的 main
      "window": "panel",               // panel 主窗口里的页面（可分离）| window 直接开独立窗口 | float 无边框悬浮窗
      "width": 1040, "height": 580,
      // 带入内容时的匹配规则：选中文字、复制了图片或文件后唤出，符合规则的工具会出现在结果里
      "matches": [
        { "type": "text", "label": "存成笔记", "min": 1, "max": 200000, "regex": "" },
        { "type": "files", "exts": ["md", "txt"] },
        { "type": "image" }
      ]
    }
  ],

  "permissions": {
    "dirs": ["notes"],                 // 用户目录下可以读写的文件夹（不能是 commands、plugins、data 等保留名）
    "fetch": ["api.example.com"],      // 可以代为请求的主机；"*" 表示任意公网主机（内网地址始终拒绝）
    "runner": true,                    // 运行和格式化代码
    "files": true,                     // 弹出系统对话框让用户选文件、另存为
    "reminders": true,                 // 登记定时提醒，工具没开着时也会到点通知（API 3）
    "search": true                     // 在主搜索框提供静态索引或动态后端搜索结果（API 4）
  },

  // 可选：向主搜索框注册搜索入口（API 4，需要 permissions.search）
  "search": [
    {
      "id": "notes",
      "title": "搜索笔记",
      "placeholder": "搜索笔记标题或正文…",
      "mode": "index",                 // index（宿主代管静态索引，默认）| backend（实时调后端程序）
      "tool": "notes",                 // 绑定的工具：按 Tab 从该工具直接进入搜索作用域
      "prefixes": ["sn"],              // 可选直达前缀
      "global": true,                  // index 默认 true，backend 默认 false
      "weight": 0.88,                  // 全局搜索权重
      "delay": 120                     // backend 防抖毫秒数
    }
  ],

  // 可选：带一个外部进程，见“外部进程”一节
  "backend": { "command": "bin/helper", "mode": "on-demand", "idle": 300 }
}
```

没声明的权限一律拒绝，错误信息会说明缺哪一项。

### 宿主接口 window.pocket

页面运行在隔离的 iframe 里，引入 `<script src="/__pocket.js"></script>` 之后有 `window.pocket`。
所有接口都是异步的。主题（深浅色、强调色、字号）会自动同步到页面的 CSS 变量上。

| 接口 | 作用 |
| --- | --- |
| `pocket.ready` | Promise，拿到上下文：`{ plugin, tool, input, args, detached, float, platform, version }` |
| `pocket.onEnter(fn)` | 每次带着内容进来时调用（第一次打开、窗口开着时再次被叫到） |
| `pocket.ui.toast / copy / close / detach / remember` | 提示、复制、关闭、分离成独立窗口、记下要带到独立窗口的内容 |
| `pocket.storage.get / set` | 按扩展隔离的键值存储 |
| `pocket.fs.*` | `tree read write createFile createFolder rename move delete reveal open openWith pick saveAs`。第一个参数是根目录：空字符串是扩展的私有目录，其余必须在 `permissions.dirs` 里。`delete` 是移到废纸篓 |
| `pocket.on("fs", fn)` | 这个扩展的任何一个页面改了文件时收到 `{ root, op, path, to }`（`op` 是 `write` `create` `rename` `delete`）。同一个工具同时开在主窗口和独立窗口里时，靠它保持两边一致 |
| `pocket.fetch(url, options)` | 由宿主代发请求，不受跨域限制，只能访问 `permissions.fetch` 里的主机 |
| `pocket.runner.languages / format / run / stop` | 代码草稿用的那一套运行环境 |
| `pocket.window.*` | 悬浮窗专用：`info move ground resize dragStart dragMove setAlwaysOnTop close` |
| `pocket.reminders.set(list)`、`pocket.reminders.list()` | 定时提醒（API 3）。`set` 每次给出全部提醒 `[{ id, at, title, body }]`（`at` 是毫秒时间戳），换掉之前登记的；已经过去的不收。宿主负责保管和到点通知，页面关着、应用重启、电脑睡眠之后都会补上（错过超过三天的不再补）。点通知会打开登记它的工具，`args.reminder` 是那条的 id |
| `pocket.search.replace / upsert / remove / clear` | 静态搜索索引（API 4）。扩展把条目 `[{ id, title, subtitle?, keywords?, body?, tool?, args?, preview?, actions?, updatedAt? }]` 交给宿主代管（落盘到 `data/plugins/<id>-index.json`）；工具关着、应用重启后也能在主搜索框与「个人内容」（前缀 `?` / `？`）里毫秒级检索。`mode: "backend"` 的搜索入口由宿主通过 `backend` 的 `search` / `action` JSON-RPC 实时调用 |
| `pocket.backend.call(method, ...params)`、`pocket.backend.on(fn)` | 调用扩展自带的外部进程、接收它推过来的事件 |
| `copyText readClipboard pasteText openExternal notify hide getStorage setStorage` | 第一版的扁平接口，仍然可用 |

分离快捷键（默认 `⌘D` / `Ctrl+D`，用户可在设置里改）由宿主在捕获阶段最先拦下，页面里收不到这个按键，
`preventDefault` 也拦不住——这样页面里的编辑器（比如 CodeMirror 自带的 `⌘D`“选中下一个相同的词”）不会把它吃掉。
扩展不要把这个组合键用作自己的快捷键。按键按物理键位认，输入法开着或换了键盘布局也一样。

`Esc` 仍然是页面没处理时才转给宿主：页面自己处理了（调用过 `preventDefault`）就不会转，方便先关掉页面里的弹层。
只在主窗口里生效，独立窗口和悬浮窗里按 `Esc` 不会关闭。

右键菜单：浏览器自带的菜单在所有页面里都不会出现。页面没处理 `contextmenu` 时，引入的 `/__pocket.js` 会在输入框里给出剪切、复制、粘贴、全选，
在选中的文字和链接上给出复制、打开，其余地方不弹。要用自己的菜单，照常监听 `contextmenu` 并调用 `preventDefault` 就行，两者不会同时出现。

### 外部进程

有些事网页做不了：调用本机的命令行工具、跑一个 Python 脚本、常驻一个本地模型。
扩展可以带一个可执行文件或脚本，宿主负责启动、通信和回收。

```jsonc
"backend": {
  "command": "bin/helper",                         // 相对扩展目录；也可以是 PATH 里的命令
  "commands": { "windows": "bin/helper.exe", "darwin": "bin/helper" },   // 按平台覆盖
  "mode": "on-demand",                             // oneshot：每次调用起一个进程，返回后退出
                                                   // on-demand：第一次调用时启动，空闲一段时间后关掉
  "idle": 300                                      // on-demand 的空闲秒数，默认 300
}
```

协议是标准输入输出上的 JSON，一行一条：

```
→ {"id":1,"method":"sum","params":[1,2]}
← {"id":1,"result":3}
← {"id":2,"error":"出错的原因"}
← {"event":"progress","data":{"done":40}}          随时可以推事件，页面用 pocket.backend.on 接收
```

进程能拿到环境变量 `POCKET_PLUGIN_ID`、`POCKET_PLUGIN_DIR`、`POCKET_DATA_DIR`（私有数据目录）。
扩展被停用、卸载，或者应用退出时，进程会被结束。没有工具打开、也没人调用时，它根本不会启动。

## 安全边界

- 页面在独立的源里运行，拿不到应用的后端接口，只能通过 `window.pocket` 调用清单里声明过的能力。
- 文件接口限制在声明的目录里，路径里出现 `..` 或符号链接逃逸会被拒绝。
- zip 安装时会检查每个条目的路径，拒绝符号链接，并限制解压后的大小。
- 外部进程是以当前用户的权限运行的普通程序，**宿主不沙箱它**。只安装信得过的扩展。

### 点对点传输能力（API 2）

清单声明 `"api": 2` 和 `"permissions": { "peer": true, "files": true }`，并使用独立窗口。
`peer` 权限允许启动 IPv6 监听、建立直连和接收文件；`files` 允许通过原生文件选择框或拖拽发送本机文件、选择接收目录。
仅在调用 `peer.start` 后监听，关闭扩展窗口、停用或卸载时释放资源；正在传输时这些操作会被拦截。
旧 API 1 扩展仍兼容；旧宿主会提示新扩展需要升级。

通过 `pocket.call("peer.<方法>", ...参数)` 调用：

| 方法 | 用途 |
| --- | --- |
| `start` / `state` | 初始化或重新检测 IPv6 / 获取身份、连接状态、传输快照 |
| `connect(address)` | 输入对方公网 IPv6 发起直连 |
| `punchPrepare(pin, stunServer, refresh)` | 准备或刷新 UDP 打洞口令与 STUN 探测 |
| `punchInspect(token)` | 检查对方打洞口令是否需要提取码解密 |
| `punchConnect(token, pin)` | 使用对方口令发起并发 UDP/QUIC 打洞连接 |
| `accept` / `reject` / `confirm(number)` | 同意请求、拒绝请求、本机确认已核对四位数字（双方均确认才可传输） |
| `clearHistory` / `removeRecord(recordID)` | 清除全部已结束的传输记录（返回条数）/ 删除一条记录；都不删除文件 |
| `pick` / `folder` | 原生文件选择器 / 接收文件夹选择器 |
| `disconnect` / `cancel` | 空闲时断开 / 取消任务并断开 |
| `reveal(recordID)` | 在文件管理器中显示已完成的文件 |

不存在由扩展传入任意本地路径发送的接口。原生拖拽由宿主处理，页面不能 `preventDefault()` 截断拖拽。
主程序持有连接和文件任务，WebView 销毁不能绕过退出保护。详细操作见[口袋直传](peer.md)。
