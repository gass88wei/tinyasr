tinyasr 桌面版（Linux x64）
===========================

运行
----
  tar -xzf tinyasr-linux-x64.tar.gz
  cd tinyasr-linux-x64
  ./tinyasr-app

首次打开会加载页面与语音引擎（几秒）。
只需要系统自带的 GTK 3 与 WebKitGTK 4.1，不需要安装其他依赖。

界面
----
  全中文深色界面：顶部为标题栏，下方工具条依次是「录音」「模型（语种）」「识别语种」
  「选择文件…」「清空」「保存音频」，状态行与语种识别结果显示在工具条下方，
  转写结果在底部的大文本卡片里。下拉框、进度条、滚动条均为自定义样式。

功能
----
  * 实时录音转写：点「录音」开始、点「停止」结束，边说边逐词出字
  * 文件转写：点「选择文件…」选音频/视频，或直接把文件拖到页面上（拖入时高亮）
  * 语言自动识别（tinylid），或手动选择 75 种语言之一
  * 词级时间轴：转录结果可点词播放，并自动分段、带标点与大小写
  * 保存录音：点「保存音频」把录音保存为 WAV 到系统下载目录（如 ~/Downloads）
  * 内置静音检测（Silero VAD）与长文本段落切分（tinypar）

模型
----
语音识别模型在 models/ 目录。随包内置 5 种语言的模型：
  zh.tzf.gz          中文（简体/繁体）
  en-ru-uk.tzf.gz    英语 / 俄语 / 乌克兰语
  ja.tzf.gz          日语
  ko.tzf.gz          韩语
  yue.tzf.gz         粤语
  silero_vad.onnx.gz / tinylid.bin.gz / tinypar.tpar.gz
                     静音检测 / 语种识别 / 段落切分（辅助模型）

其他语言的模型（每个约 30–38 MB）不随包附带：第一次选择或自动检测到该语言时，
程序会从 hf-mirror.com（Hugging Face 镜像）下载并缓存到
~/.local/share/tinyasr/models，之后离线也能用。

说明
----
  * 音频与文字只在本机处理，不会上传到任何地方
  * 模型与代码遵循 Apache License 2.0（见 LICENSE），模型源自 tinyasr 项目
  * 自检：./tinyasr-app --selftest-ui（窗口与页面）
          ./tinyasr-app --selftest（端到端识别自带测试音频）
