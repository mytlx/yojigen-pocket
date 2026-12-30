/** 功能页的标题和图标（从一个功能页跳到另一个时用）。和 Go 里的 FeatureDefs 保持一致。 */
export const featureTitles: Record<string, string> = {
  clicker: "鼠标连点器", macro: "键盘宏", inputtest: "按键测试",
  calc: "计算器", clipboard: "剪贴板历史", snippets: "文本片段", sticky: "桌面便利贴", find: "高级搜索", filetype: "文件格式分析", wintools: "Windows 工具", pin: "窗口置顶",
  translate: "翻译", ocr: "图片文字识别", reader: "摸鱼阅读", json: "JSON 工具", codec: "编码转换", hash: "哈希计算",
  timestamp: "时间戳转换", regex: "正则测试", jwt: "JWT 解析", random: "UUID 与密码", color: "颜色转换",
  urlparse: "URL 解析", text: "文本处理", hosts: "Hosts 切换",
};

export const featureIcons: Record<string, string> = {
  clicker: "svg:mouse-click", macro: "svg:keyboard-macro", inputtest: "svg:gamepad",
  calc: "svg:calculator", clipboard: "svg:clipboard", snippets: "svg:snippet", sticky: "svg:sticky", find: "svg:search", filetype: "svg:file-search", wintools: "svg:wrench", pin: "svg:pin",
  translate: "svg:languages", ocr: "svg:scan-text", reader: "svg:book-open", json: "svg:braces", codec: "svg:binary",
  hash: "svg:fingerprint", timestamp: "svg:clock", regex: "svg:regex", jwt: "svg:key-round",
  random: "svg:dices", color: "svg:palette", urlparse: "svg:link", text: "svg:case-sensitive", hosts: "svg:network",
};
