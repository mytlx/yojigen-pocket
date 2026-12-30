export interface SettingSearchEntry {
  id: string;
  section: string;
  sectionTitle: string;
  title: string;
  arg?: string;
  /** 用于在目标页面定位并高亮对应行或分组标题的匹配文字。 */
  focusText?: string;
  /** 可选精确选择器（例如 #source-panel-files）。 */
  selector?: string;
  keywords: string[];
  platforms?: ("darwin" | "windows" | "linux")[];
}

export const SETTING_SEARCH_ENTRIES: SettingSearchEntry[] = [
  // --- 通用 ---
  {
    id: "general:hotkey",
    section: "general",
    sectionTitle: "通用",
    title: "唤出快捷键",
    focusText: "唤出快捷键",
    keywords: ["hotkey", "alt+space", "option+space", "热键", "主窗口", "唤醒", "hckjj"],
  },
  {
    id: "general:hotkeys-off",
    section: "general",
    sectionTitle: "通用",
    title: "禁用全部快捷键",
    focusText: "禁用全部快捷键",
    keywords: ["disable hotkeys", "pause", "game", "游戏", "屏蔽快捷键", "关闭快捷键", "暂停快捷键", "冲突", "jyqbkjj"],
  },
  {
    id: "hotkeys:block-apps",
    section: "hotkeys",
    sectionTitle: "快捷键",
    title: "屏蔽的程序",
    focusText: "屏蔽的程序",
    keywords: ["block apps", "process", "exclude", "game", "进程屏蔽", "屏蔽进程", "单快捷键屏蔽", "按应用屏蔽", "游戏屏蔽", "保留鼠标宏", "游戏", "远程桌面", "虚拟机", "不响应", "pbdcx", "jcpb"],
  },
  {
    id: "proxy:settings",
    section: "proxy",
    sectionTitle: "网络代理",
    title: "网络代理",
    focusText: "代理模式",
    keywords: ["proxy", "http", "socks5", "clash", "v2ray", "代理", "网络代理", "自定义代理", "直连", "系统代理", "测试连接", "wldl", "dl"],
  },
  {
    id: "general:login",
    section: "general",
    sectionTitle: "通用",
    title: "开机时启动",
    focusText: "开机时启动",
    keywords: ["autostart", "startup", "login", "自启", "开机自启", "后台运行", "kjsqd"],
  },
  {
    id: "general:blur",
    section: "general",
    sectionTitle: "通用",
    title: "失去焦点时隐藏",
    focusText: "失去焦点时隐藏",
    keywords: ["blur", "hide", "自动隐藏", "自动收起", "失焦", "sqjd"],
  },
  {
    id: "general:position",
    section: "general",
    sectionTitle: "通用",
    title: "主窗口位置与复位",
    focusText: "窗口位置",
    keywords: ["position", "center", "居中", "拖动", "记住位置", "回到屏幕中间", "复位"],
  },
  {
    id: "general:home-sort",
    section: "general",
    sectionTitle: "通用",
    title: "首页排序方式（常用 / 最近使用）",
    focusText: "排序方式",
    keywords: ["home", "sort", "recent", "frecency", "首页", "排序", "常用", "最近使用", "新功能", "sypx", "zjsy"],
  },
  {
    id: "general:selection",
    section: "general",
    sectionTitle: "通用",
    title: "带入选中的文字",
    focusText: "带入选中的文字",
    keywords: ["selection", "划词", "选中文字", "模拟复制", "ctrl+c", "辅助功能", "ui 自动化", "终端"],
  },
  {
    id: "general:autofill",
    section: "general",
    sectionTitle: "通用",
    title: "带入刚复制的内容",
    focusText: "带入刚复制的内容",
    keywords: ["autofill", "clipboard", "自动带入", "刚复制", "粘贴块"],
  },
  {
    id: "general:remember",
    section: "general",
    sectionTitle: "通用",
    title: "保留上次输入",
    focusText: "保留上次输入",
    keywords: ["remember", "保留输入", "清空时间", "输入框"],
  },
  {
    id: "general:editor",
    section: "general",
    sectionTitle: "通用",
    title: "默认外部编辑器",
    focusText: "默认外部编辑器",
    keywords: ["editor", "vscode", "code", "subl", "cursor", "编辑器"],
  },

  // --- 外观 ---
  {
    id: "appearance:theme",
    section: "appearance",
    sectionTitle: "外观",
    title: "主题（浅色 / 深色 / 跟随系统）",
    focusText: "主题",
    keywords: ["theme", "dark", "light", "暗色", "暗黑", "夜间模式", "白天", "配色"],
  },
  {
    id: "appearance:accent",
    section: "appearance",
    sectionTitle: "外观",
    title: "强调色",
    focusText: "强调色",
    keywords: ["accent", "color", "主题色", "高亮颜色", "按钮颜色", "rainbow", "彩虹", "流光", "幻彩", "渐变", "彩色背景"],
  },
  {
    id: "appearance:glass",
    section: "appearance",
    sectionTitle: "外观",
    title: "玻璃材质与底色浓度",
    focusText: "材质",
    keywords: ["glass", "acrylic", "mica", "vibrancy", "毛玻璃", "液态玻璃", "亚克力", "透明度", "不透明", "通透"],
  },
  {
    id: "appearance:layout",
    section: "appearance",
    sectionTitle: "外观",
    title: "窗口宽度、可见行数与行高",
    focusText: "窗口宽度",
    keywords: ["width", "rows", "density", "尺寸", "大小", "紧凑", "宽松", "列表行数"],
  },
  {
    id: "appearance:fontsize",
    section: "appearance",
    sectionTitle: "外观",
    title: "字号",
    focusText: "字号",
    keywords: ["font", "size", "字体大小", "文字大小"],
  },
  {
    id: "appearance:preview",
    section: "appearance",
    sectionTitle: "外观",
    title: "显示来源标记、文件预览与属性",
    focusText: "显示预览",
    keywords: ["preview", "meta", "source", "右侧预览", "文件属性", "来源标签"],
  },
  {
    id: "appearance:custom-css",
    section: "appearance",
    sectionTitle: "外观",
    title: "自定义样式与界面钩子（theme.css / user.css / user.js）",
    focusText: "深度定制",
    keywords: ["theme.css", "user.css", "user.js", "css", "js", "hooks", "样式表", "定制"],
  },

  // --- 快捷键 ---
  {
    id: "hotkeys:direct",
    section: "hotkeys",
    sectionTitle: "快捷键",
    title: "全局直达快捷键总表",
    focusText: "直达快捷键",
    keywords: ["shortcuts", "global", "热键冲突", "全局热键", "绑定快捷键", "zdkjj"],
  },
  {
    id: "hotkeys:winkeyhook",
    section: "hotkeys",
    sectionTitle: "快捷键",
    title: "低级键盘钩子（Win+V / Win 键录制与回显）",
    focusText: "低级键盘钩子",
    platforms: ["windows"],
    keywords: ["win+v", "win", "hook", "wh_keyboard_ll", "低级键盘钩子", "键盘钩子", "反作弊", "prtsc", "printscreen", "jjpz"],
  },
  {
    id: "hotkeys:reader-boss",
    section: "hotkeys",
    sectionTitle: "快捷键",
    title: "摸鱼阅读老板键与全局翻页键",
    arg: "reader-boss",
    selector: '[data-id="reader-boss"]',
    focusText: "直达快捷键",
    keywords: ["boss", "reader", "alt+shift+m", "老板键", "摸鱼", "小说翻页", "隐藏阅读"],
  },
  {
    id: "hotkeys:detach",
    section: "hotkeys",
    sectionTitle: "快捷键",
    title: "分离成独立窗口按键",
    focusText: "分离成独立窗口",
    keywords: ["detach", "ctrl+d", "cmd+d", "独立窗口", "窗口内按键", "分离窗口"],
  },

  // --- 道具库 ---
  {
    id: "catalog:tools",
    section: "catalog",
    sectionTitle: "道具库",
    title: "全部工具开关、触发关键词与快捷键",
    keywords: ["catalog", "gadgets", "keywords", "触发词", "别名", "停用功能", "启用功能", "djk"],
  },

  // --- 扩展 ---
  {
    id: "extensions:installed",
    section: "extensions",
    sectionTitle: "扩展",
    title: "已安装的扩展（启停 / 更新 / 卸载 / 安装 .zip）",
    keywords: ["extensions", "plugins", "zip", "插件管理", "卸载插件", "本地扩展", "新建扩展"],
  },
  {
    id: "extensions:store",
    section: "extensions",
    sectionTitle: "扩展",
    title: "官方扩展商店",
    arg: "store",
    keywords: ["store", "market", "插件商店", "应用市场", "在线安装", "下载扩展", "kzsd"],
  },
  {
    id: "extensions:mirror",
    section: "extensions",
    sectionTitle: "扩展",
    title: "GitHub 下载加速镜像与扩展下载源",
    arg: "source",
    selector: ".ct-ext-source",
    keywords: ["mirror", "proxy", "gh-proxy", "github", "registry", "镜像源", "下载慢", "扩展源", "下载源", "软件更新镜像", "应用更新"],
  },

  // --- 搜索来源 ---
  {
    id: "sources:table",
    section: "sources",
    sectionTitle: "搜索来源",
    title: "搜索来源开关、专属前缀与排序权重",
    keywords: ["modules", "sources", "prefix", "weight", "功能模块", "数据源", "前缀", "全局搜索", "权重"],
  },
  {
    id: "sources:ranking",
    section: "sources",
    sectionTitle: "搜索来源",
    title: "最多显示条数与使用习惯半衰期",
    focusText: "结果排序与数量",
    keywords: ["maxresults", "halflife", "结果数量", "半衰期", "频率排序", "最多显示"],
  },
  // --- 剪贴板历史 ---
  {
    id: "clipboard:overlay",
    section: "clipboard",
    sectionTitle: "剪贴板历史",
    title: "剪贴板打开方式与操作（贴边抽屉 / 光标附近 / 单击双击）",
    focusText: "打开方式",
    keywords: ["drawer", "caret", "pastenow", "overlay", "贴边", "抽屉", "光标", "浮窗", "单击", "双击", "自动隐藏"],
  },
  {
    id: "clipboard:storage",
    section: "clipboard",
    sectionTitle: "剪贴板历史",
    title: "剪贴板历史（保留条数 / 天数 / 记录图片 / 暂停）",
    focusText: "最多保留",
    keywords: ["clipboard", "history", "maxitems", "maxdays", "paused", "剪贴板容量", "保留时间", "记录图片", "暂停记录", "清空历史"],
  },
  {
    id: "clipboard:mask",
    section: "clipboard",
    sectionTitle: "剪贴板历史",
    title: "敏感内容自动打码与脱敏类型",
    focusText: "敏感内容自动打码",
    keywords: ["mask", "sensitive", "打码", "脱敏", "敏感", "密钥", "验证码", "手机号", "银行卡", "身份证", "隐私"],
  },
  {
    id: "clipboard:ignore",
    section: "clipboard",
    sectionTitle: "剪贴板历史",
    title: "剪贴板不记录这些应用（密码软件过滤）",
    focusText: "不记录这些应用",
    keywords: ["ignoreapps", "1password", "bitwarden", "keepass", "忽略应用", "隐私", "密码管理器"],
  },
  {
    id: "sources:everything",
    section: "sources",
    sectionTitle: "搜索来源",
    title: "Everything (es.exe) 路径",
    arg: "files",
    focusText: "es.exe 路径",
    platforms: ["windows"],
    keywords: ["everything", "es.exe", "voidtools", "文件搜索", "全盘搜索"],
  },
  {
    id: "sources:files-roots",
    section: "sources",
    sectionTitle: "搜索来源",
    title: "文件搜索目录配置",
    arg: "files",
    selector: "#source-panel-files",
    focusText: "文件搜索",
    keywords: ["files", "spotlight", "roots", "备用搜索目录", "索引目录", "文件夹搜索"],
  },

  // --- 网页搜索 / 文本片段 / 脚本命令 ---
  {
    id: "web:entries",
    section: "web",
    sectionTitle: "网页搜索",
    title: "自定义搜索引擎与兜底搜索",
    keywords: ["web", "google", "github", "baidu", "bing", "url", "搜索引擎", "网址模板", "兜底"],
  },
  {
    id: "snippets:overlay",
    section: "snippets",
    sectionTitle: "文本片段",
    title: "文本片段打开方式与操作（贴边抽屉 / 光标附近 / 单击双击）",
    focusText: "打开方式",
    keywords: ["snippets", "drawer", "caret", "overlay", "文本片段", "贴边", "抽屉", "光标", "浮窗", "单击", "双击", "自动隐藏"],
  },
  {
    id: "snippets:manage",
    section: "snippets",
    sectionTitle: "文本片段",
    title: "常用文本片段模板管理",
    keywords: ["snippets", "template", "快捷短语", "文本模板", "常用语", "自动粘贴", "分组", "变量", "cursor", "input", "动态参数", "新建片段"],
  },
  {
    id: "scripts:manage",
    section: "scripts",
    sectionTitle: "脚本命令",
    title: "自定义脚本命令与新建向导",
    keywords: ["scripts", "commands", "bash", "python", "powershell", "node", "shell", "自定义命令"],
  },

  // --- AI 模型 ---
  {
    id: "ai:models",
    section: "ai",
    sectionTitle: "AI 模型",
    title: "AI 模型与 API 密钥管理（OpenAI 兼容 / Claude / Gemini）",
    focusText: "AI 模型",
    keywords: ["ai", "llm", "apikey", "api key", "openai", "claude", "gemini", "ollama", "deepseek", "qwen", "qwen3", "kimi", "vision", "thinking", "no_think", "模型", "密钥", "思考模式", "关闭思考", "视觉", "拉取模型"],
  },

  // --- 翻译 ---
  {
    id: "translate:dict",
    section: "translate",
    sectionTitle: "翻译",
    title: "离线词典下载（英汉、汉英、近义词、例句）",
    focusText: "离线词典",
    keywords: ["dictionary", "dict", "ecdict", "wordnet", "cedict", "tatoeba", "词库", "音标", "词根", "近义词", "例句", "查词", "单词"],
  },
  {
    id: "translate:study",
    section: "translate",
    sectionTitle: "翻译",
    title: "AI 精读模型选择与排序",
    focusText: "AI 精读",
    keywords: ["study", "精读", "语法", "词源", "大模型", "讲解"],
  },
  {
    id: "translate:provider",
    section: "translate",
    sectionTitle: "翻译",
    title: "翻译服务优先级（AI 模型 / 有道 / 百度）",
    focusText: "翻译服务",
    keywords: ["translate", "youdao", "baidu", "有道智云", "百度翻译", "优先级", "顺序"],
  },
  {
    id: "translate:autospeak",
    section: "translate",
    sectionTitle: "翻译",
    title: "翻译完自动朗读译文",
    focusText: "翻译完自动朗读译文",
    keywords: ["autospeak", "自动发音", "自动朗读", "译文朗读"],
  },

  // --- 文字识别 ---
  {
    id: "ocr:engine",
    section: "ocr",
    sectionTitle: "文字识别",
    title: "截图文字识别引擎（系统离线 / AI 视觉模型）",
    focusText: "识别引擎",
    keywords: ["ocr", "vision", "截图识字", "图片转文字", "离线识别", "大模型识别"],
  },
  {
    id: "ocr:lang",
    section: "ocr",
    sectionTitle: "文字识别",
    title: "离线文字识别语言",
    focusText: "识别的语言",
    keywords: ["ocr", "language", "日文识别", "韩文识别", "英文识别", "光学字符识别"],
  },
  {
    id: "ocr:permission",
    section: "ocr",
    sectionTitle: "文字识别",
    title: "截图屏幕录制权限",
    focusText: "屏幕录制权限",
    platforms: ["darwin"],
    keywords: ["screen", "permission", "录屏权限", "屏幕录制", "截不到窗口"],
  },

  // --- 语音朗读 ---
  {
    id: "speech:word",
    section: "speech",
    sectionTitle: "语音朗读",
    title: "英文单词真人发音与美音 / 英音",
    focusText: "单个英文单词",
    keywords: ["speech", "word", "accent", "us", "uk", "词典发音", "有道发音", "谷歌发音", "美音", "英音"],
  },
  {
    id: "speech:engine",
    section: "speech",
    sectionTitle: "语音朗读",
    title: "句子语音引擎（微软 Edge / 系统语音 / OpenAI / 本地 Kokoro）",
    focusText: "句子和长文本",
    keywords: ["tts", "edge", "kokoro", "openai", "system", "语音合成", "朗读引擎", "本地语音"],
  },
  {
    id: "speech:voices",
    section: "speech",
    sectionTitle: "语音朗读",
    title: "朗读语速与各语言音色",
    focusText: "语速",
    keywords: ["voice", "rate", "speed", "xiaoxiao", "yunxi", "语速", "男声", "女声", "音色"],
  },
  {
    id: "speech:edgetts",
    section: "speech",
    sectionTitle: "语音朗读",
    title: "Edge 语音连接参数与外部 edge-tts 命令",
    focusText: "Edge 语音的连接方式",
    keywords: ["edge-tts", "pip", "profile", "签名", "连接参数", "外部命令"],
  },

  // --- 日志 ---
  {
    id: "logs:console",
    section: "logs",
    sectionTitle: "日志",
    title: "保存日志到文件",
    focusText: "保存到日志文件",
    keywords: ["logs", "error", "export", "报错", "错误日志", "导出日志", "清空日志", "日志文件", "轮转"],
  },
  {
    id: "logs:debug",
    section: "logs",
    sectionTitle: "日志",
    title: "详细日志（调试信息）",
    focusText: "详细日志",
    keywords: ["debug", "verbose", "调试", "排查问题", "诊断"],
  },

  // --- 关于 ---
  {
    id: "about:update",
    section: "about",
    sectionTitle: "关于",
    title: "软件更新与检查更新",
    focusText: "软件更新",
    keywords: ["update", "upgrade", "check update", "version", "检查更新", "在线更新", "版本更新", "升级", "更新日志"],
  },
  {
    id: "about:auto-update",
    section: "about",
    sectionTitle: "关于",
    title: "自动检查更新、检查频率与后台下载",
    focusText: "自动检查更新",
    keywords: ["auto update", "auto check", "interval", "自动检查", "自动下载", "静默更新", "检查频率"],
  },
  {
    id: "about:channel",
    section: "about",
    sectionTitle: "关于",
    title: "更新通道（稳定版 / 测试版 Beta）",
    focusText: "更新通道",
    keywords: ["channel", "beta", "prerelease", "stable", "测试版", "稳定版", "预览版", "更新通道"],
  },
  {
    id: "about:info",
    section: "about",
    sectionTitle: "关于",
    title: "软件版本与配置目录",
    focusText: "配置目录",
    keywords: ["version", "home", "config.json", "版本号", "配置文件", "用户目录"],
  },
  {
    id: "about:doctor",
    section: "about",
    sectionTitle: "关于",
    title: "环境与系统权限检查（辅助功能 / 屏幕录制 / 完全磁盘访问）",
    focusText: "环境检查",
    keywords: ["doctor", "permissions", "accessibility", "python", "node", "辅助功能", "屏幕录制", "完全磁盘访问", "重置权限", "解释器"],
  },
  {
    id: "about:reset",
    section: "about",
    sectionTitle: "关于",
    title: "清空使用记录与恢复默认配置",
    focusText: "重置",
    keywords: ["reset", "default", "clear", "初始化", "恢复出厂", "恢复默认", "清空记录"],
  },
];

export function searchSettings(rawQuery: string, platform: string): SettingSearchEntry[] {
  const q = rawQuery.trim().toLowerCase();
  if (!q) return [];
  const tokens = q.split(/\s+/).filter(Boolean);

  const scored: { entry: SettingSearchEntry; score: number }[] = [];
  for (const entry of SETTING_SEARCH_ENTRIES) {
    if (entry.platforms && !entry.platforms.includes(platform as "darwin" | "windows" | "linux")) {
      continue;
    }
    const title = entry.title.toLowerCase();
    const sec = entry.sectionTitle.toLowerCase();
    const kws = entry.keywords.map((k) => k.toLowerCase());
    const haystack = `${title} ${sec} ${kws.join(" ")}`;
    if (!tokens.every((t) => haystack.includes(t))) continue;

    let score = 0;
    if (sec === q || title === q) score += 120;
    else if (title.startsWith(q) || sec.startsWith(q)) score += 90;
    else if (title.includes(q)) score += 70;
    else if (sec.includes(q)) score += 55;
    if (kws.some((k) => k === q)) score += 65;
    else if (kws.some((k) => k.startsWith(q))) score += 45;
    else score += 25;

    scored.push({ entry, score });
  }

  scored.sort((a, b) => b.score - a.score);
  return scored.slice(0, 18).map((s) => s.entry);
}

let clearTimer: ReturnType<typeof setTimeout> | undefined;

/**
 * 在右侧内容区定位并脉冲高亮匹配的设置行或卡片。
 * 对需要异步加载数据的页面（如环境检查、搜索来源）自动做一次延迟重试。
 */
export function highlightSettingTarget(focusText?: string, selector?: string) {
  if (!focusText && !selector) return;

  const tryLocate = (): boolean => {
    const root = document.querySelector(".st-content");
    if (!root) return false;

    let target: HTMLElement | null = null;
    if (selector) {
      target = root.querySelector<HTMLElement>(selector);
    }
    if (!target && focusText) {
      const needle = focusText.toLowerCase();
      const rows = Array.from(root.querySelectorAll<HTMLElement>(".st-row, .st-table-row, .st-doctor, .st-item"));
      target =
        rows.find((r) => r.querySelector(".st-row-label")?.textContent?.toLowerCase().includes(needle)) ??
        Array.from(root.querySelectorAll<HTMLElement>(".st-section, .ct-section")).find((s) =>
          s.querySelector("h2")?.textContent?.toLowerCase().includes(needle),
        ) ??
        null;
    }
    if (!target) return false;

    document.querySelectorAll(".is-search-hit").forEach((el) => el.classList.remove("is-search-hit"));
    target.scrollIntoView({ block: "center", behavior: "smooth" });
    target.classList.add("is-search-hit");
    clearTimeout(clearTimer);
    clearTimer = setTimeout(() => target?.classList.remove("is-search-hit"), 2000);
    return true;
  };

  setTimeout(() => {
    if (!tryLocate()) {
      setTimeout(tryLocate, 180);
    }
  }, 60);
}
