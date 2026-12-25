<div align="center">

<img src="docs/images/icon.png" width="112" alt="Yojigen Pocket">

# Yojigen Pocket

**四次元口袋：一个键唤出，要用的东西都在里面。**

开源的桌面启动器和工具箱，macOS 和 Windows 都能用。

[![Release](https://img.shields.io/github/v/release/mytlx/yojigen-pocket?color=2a8bef)](https://github.com/mytlx/yojigen-pocket/releases)
[![Build](https://github.com/mytlx/yojigen-pocket/actions/workflows/build.yml/badge.svg)](https://github.com/mytlx/yojigen-pocket/actions/workflows/build.yml)
[![License](https://img.shields.io/github/license/mytlx/yojigen-pocket)](LICENSE)
![Platform](https://img.shields.io/badge/platform-macOS%20%7C%20Windows-lightgrey)
<a href="https://awesomemygo.dev/apps/yojigen-pocket"><img src="https://awesomemygo.dev/badge.svg" height="20" alt="Listed on Awesome MyGo"></a>

[下载](#下载) · [能做什么](#能做什么) · [使用手册](docs/guide.md) · [写扩展](docs/extensions.md)

<img src="docs/images/home.png" width="720" alt="主窗口">

</div>

按 `Alt + Space` 唤出一个搜索框：打开应用、找文件、翻剪贴板、算个数、查个词，或者打开一个小工具把手头的事做完。
和 uTools、Raycast、Alfred 是一类东西。配置、剪贴板历史、笔记都是本地的普通文件，API 密钥放在系统钥匙串里。

## 能做什么

**找东西**

- 应用：拼音全拼、首字母都行，`wx`、`weixin`、`微信` 都能找到微信；常用的排在前面，也可以固定到首页
- 文件：macOS 用聚焦，Windows 用 Everything；「高级搜索」能按类型筛、预览、看属性
- 剪贴板历史：文字、图片、文件都记；按天分组，可以收藏、写备注，按内容、备注或「昨天」这样的时间搜
- 网页搜索：`bd 关键词` 用百度搜，`g` 是 Google；GitHub、npm、MDN 这些程序员常用的网站也带了，在设置里打开就行
- 系统操作：锁屏、睡眠、清空废纸篓；Windows 上还有控制面板项和管理工具，需要时以管理员身份打开

**随手处理**

- 计算器：单位和进制换算、多行计算、变量
- 翻译：离线词典（音标、词根、例句），句子交给 Claude、兼容 OpenAI 的接口、有道或百度；划词弹小窗
- 截图识别文字：系统自带的离线识别，或者交给大模型
- 开发小工具：JSON、编码转换、哈希、时间戳、正则、JWT、UUID、颜色、URL 解析、文本处理
- Hosts 切换：分环境、可多选，只改自己的那一段，写之前自动备份
- 窗口置顶（Windows）：`Ctrl+Win+T` 把当前窗口固定在最上面，四周画一圈边框，颜色、粗细、不透明度都能改
- 还有文件格式分析、摸鱼阅读、鼠标连点器、键盘宏、按键测试

**扩展包**（在「设置 → 扩展」里装，不装不占地方）

- 写作与代码：Markdown 笔记、代码草稿（写完直接运行）、文本对比
- 待办清单：一句话添加（「明天下午3点开会 !高 #工作」），到点提醒，有日历和看板
- SQL 助手：IN 拼接、MyBatis 日志还原、DDL 转实体、SQL 收藏夹
- 口袋直传：两台电脑之间点对点传文件（[说明](docs/peer.md)）
- 桌面宠物：一只可以养的小狸猫

每个功能页都能拆成独立窗口、绑一个全局快捷键。玩游戏的时候可以把快捷键整个停掉，
或者把游戏加进「屏蔽的程序」，它在前台时 Pocket 自动让开。

<table>
  <tr>
    <td rowspan="2" align="center"><img src="docs/images/feature-notes.png" alt="Markdown 笔记"><br>Markdown 笔记</td>
    <td align="center"><img src="docs/images/feature-scratch.png" alt="代码草稿"><br>代码草稿</td>
  </tr>
  <tr>
    <td align="center"><img src="docs/images/feature-diff.png" alt="文本对比"><br>文本对比</td>
  </tr>
  <tr>
    <td align="center"><img src="docs/images/feature-keytest.png" alt="按键测试"><br>按键测试</td>
    <td align="center"><img src="docs/images/feature-json.png" alt="JSON 工具"><br>JSON 工具</td>
  </tr>
</table>

## 下载

**一键安装**（自动识别架构，并校验签名或 SHA-256）：

- **macOS**：
  ```bash
  curl -fsSL https://github.com/mytlx/yojigen-pocket/releases/latest/download/install.sh | sh
  ```
- **Windows（PowerShell）**：
  ```powershell
  irm https://github.com/mytlx/yojigen-pocket/releases/latest/download/install.ps1 | iex
  ```

也可以在 [Releases](https://github.com/mytlx/yojigen-pocket/releases) 里手动下载：

| 系统 | 文件 |
| --- | --- |
| macOS 13 及以上（Apple 芯片） | `yojigen-pocket-x.y.z-arm64.dmg` |
| macOS 13 及以上（Intel） | `yojigen-pocket-x.y.z-amd64.dmg` |
| Windows 10 / 11（x64） | `yojigen-pocket-setup-x.y.z-amd64.exe`，免安装版是 `…-windows-amd64-portable.zip` |
| Windows 11（ARM） | `yojigen-pocket-setup-x.y.z-arm64.exe` |

扩展包可以在「设置 → 扩展」的商店里直接装，也可以下载 zip 手动装。

安装后支持在应用内在线更新：在「设置 → 关于」或托盘菜单「检查更新…」可检查并安装新版本（默认每天自动检查一次，支持增量补丁、Ed25519 签名校验、稳定版/测试版通道以及与扩展共用的 GitHub 加速镜像）。

**macOS 提示“已损坏”或“无法打开”：** 安装包没有苹果的开发者签名。拖进“应用程序”之后，在终端里运行一次：

```bash
xattr -dr com.apple.quarantine "/Applications/Yojigen Pocket.app"
```

第一次用到辅助功能、屏幕录制这些权限时系统会问，状态都在「设置 → 关于 → 环境检查」里。
Windows 上界面用系统自带的 WebView2，Windows 11 和更新过的 Windows 10 都有。

## 用起来

唤出快捷键是 `Alt + Space`（macOS 上是 `⌥ Space`），被占了会临时换成 `Alt + Shift + Space`，设置里可以改。

| 输入 | 结果 |
| --- | --- |
| `wx` | 打开微信 |
| `1+2*3`、`10 km to mi` | 算出来，回车复制 |
| `f 报告` | 搜文件 |
| `cb` 加空格 | 翻剪贴板历史 |
| `fy hello` | 翻译 |
| `md5 hello` | 回车复制结果，`Ctrl + 回车` 打开哈希工具 |
| `> ls -la` | 运行一条命令 |

先选中一段文字再唤出，它会变成搜索框里的一个块，接着输入 `翻译`、`md5` 就是在处理这段文字。
`⌘K` / `Ctrl + K` 看当前这一项还能做什么，`⌘D` / `Ctrl + D` 把功能页拆成独立窗口。

更多用法在[使用手册](docs/guide.md)里。

## 自己加功能

- **脚本**：往 `commands` 文件夹放一个脚本（Shell、Python、PowerShell、JS 都行），开头几行注释写上标题和关键词，就多了一条命令。
- **扩展**：一个文件夹加一个 `plugin.json`，页面通过 `window.pocket` 调用文件、网络、运行代码这些能力，打成 zip 就能分享。见[扩展文档](docs/extensions.md)。
- **外观**：`ui/theme.css` 改颜色和圆角，`ui/user.css`、`ui/user.js` 随便改。

改完立刻生效，不用重启。

## 开发

需要 [Go](https://go.dev/dl/) 1.27 以上和 [Bun](https://bun.sh)。后端是 Go，界面是 Preact + TypeScript，桌面框架用的 [mygo](https://github.com/egoist/mygo)。

```bash
git clone https://github.com/mytlx/yojigen-pocket.git
cd yojigen-pocket
bun install
bun run dev
```

开发版用单独的用户目录（`~/.yojigen-pocket-dev`），可以和正式版同时开。

```bash
go test ./...        # 单元测试
tools/e2e/run.sh     # 启动真实的应用跑一遍端到端测试（目前只在 macOS 上跑）
bun run build        # 打包（Mac 上 Apple 芯片和 Intel 各一个）
```

代码结构、打包和 CI 见[使用手册的“开发”一节](docs/guide.md#开发)。

## 致谢

- [uTools](https://u.tools)、[Raycast](https://www.raycast.com)、[Alfred](https://www.alfredapp.com)：这类工具该是什么样，是它们教的
- [mygo](https://github.com/egoist/mygo)：用 Go 写桌面应用
- [edge-tts](https://github.com/rany2/edge-tts)：Edge 语音的接口参数和签名算法参照了它的实现
- [ECDICT](https://github.com/skywind3000/ECDICT)、[WordNet](https://wordnet.princeton.edu/)、[CC-CEDICT](https://cc-cedict.org/)、[Tatoeba](https://tatoeba.org/)：离线词典的数据

## 许可证

[MIT](LICENSE)
