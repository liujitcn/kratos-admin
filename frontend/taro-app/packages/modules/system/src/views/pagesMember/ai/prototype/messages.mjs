const messages = {
  "zh-CN": {},
  "demo": {
    "\u52a0\u5165\u8f93\u5165\u6846": ["加入輸入框", "Add to input", "入力欄に追加"],
    "\u5f85\u7ba1\u7406\u7aef\u5904\u7406\u786e\u8ba4\u8bf7\u6c42\u3002": ["待管理端處理確認請求。", "Awaiting admin confirmation.", "管理者の確認待ちです。"],
    "\u5916\u90e8\u6267\u884c\u7ed3\u679c\u5c1a\u4e0d\u786e\u5b9a\uff0c\u9700\u5728\u7ba1\u7406\u7aef\u6838\u5bf9\u5904\u7406\u3002": ["外部執行結果尚不確定，需在管理端核對處理。", "The external result is uncertain. Verify it in the admin panel.", "外部の実行結果は不明です。管理画面で確認してください。"],
    "\u5b9a\u65f6\u4efb\u52a1\u7ed3\u679c \u00b7 \u53ea\u8bfb": ["排程任務結果 · 唯讀", "Scheduled task result · Read-only", "スケジュールタスクの結果 · 読み取り専用"],
    "\u8bed\u97f3\u8bc6\u522b\u5185\u5bb9": ["語音辨識內容", "Speech recognition content", "音声認識結果"],
    "\u539f\u578b\u901a\u8fc7\u6587\u672c\u6a21\u62df\u8bc6\u522b\u7ed3\u679c\uff0c\u4e0d\u8c03\u7528\u9ea6\u514b\u98ce\u3002": ["原型透過文字模擬辨識結果，不呼叫麥克風。", "This prototype simulates recognition with text and does not use the microphone.", "このプロトタイプはテキストで認識を模擬し、マイクを使用しません。"],
    "\u6587\u4ef6\u4f4d\u4e8e\u56de\u6536\u7ad9\uff0c\u4ec5\u53ef\u67e5\u770b\u6587\u4ef6\u4fe1\u606f\u3002": ["檔案位於資源回收筒，僅可查看檔案資訊。", "This file is in the trash. Only its metadata is available.", "このファイルはゴミ箱にあります。メタデータのみ表示できます。"],
    "\u5f53\u524d\u6587\u4ef6\u6ca1\u6709\u53ef\u76f4\u63a5\u5c55\u793a\u7684\u6587\u672c\u5185\u5bb9\uff0c\u53ef\u4e0b\u8f7d\u67e5\u770b\u3002": ["目前檔案沒有可直接顯示的文字內容，可下載查看。", "This file has no displayable text. Download it to view.", "このファイルに表示可能なテキストがありません。ダウンロードして確認してください。"],
    "\u9879": ["項", "items", "件"],
    "\u6761\u8bb0\u5f55": ["筆紀錄", "records", "件の記録"],
    "\u4e0b\u6b21\u6267\u884c\uff1a": ["下次執行：", "Next run:", "次回実行："],
    "\u6267\u884c\u65f6\u95f4\uff1a": ["執行時間：", "Run time:", "実行日時："],
    "\u6a21\u578b\uff1a": ["模型：", "Model:", "モデル："],
    "\u65f6\u533a\uff1a": ["時區：", "Time zone:", "タイムゾーン："],
    "\u77e5\u8bc6\u5e93\uff1a": ["知識庫：", "Knowledge base:", "ナレッジベース："],
    "\u672c\u6b21\u6267\u884c\u6307\u4ee4": ["本次執行指令", "Run instructions", "今回の実行指示"],
    "\u4e2a\u4eba\u7a7a\u95f4": ["個人空間", "Personal space", "個人スペース"],
    "\u67e5\u770b": ["查看", "View", "表示"],
    "\u56de\u6536\u7ad9": ["資源回收筒", "Trash", "ゴミ箱"],
    "\u8303\u56f4": ["範圍", "Scope", "範囲"],
    "\u6765\u6e90\uff1a": ["來源：", "Source:", "ソース："],
    "\u542f\u7528\u72b6\u6001\uff1a": ["啟用狀態：", "Status:", "状態："],
    "\u5f00\u653e\u7ec8\u7aef\uff1a": ["開放終端：", "Terminals:", "対応端末："],
    "\u5de5\u5177\u80fd\u529b \u00b7 ": ["工具能力 · ", "Tool capabilities · ", "ツール機能 · "],
    "\u8c03\u7528\u72b6\u6001\uff1a": ["呼叫狀態：", "Call status:", "呼び出し状態："],
    "\u8c03\u7528\u63d0\u793a\uff1a": ["呼叫提示：", "Instructions:", "呼び出し指示："],
    "\u8f93\u5165\u53c2\u6570": ["輸入參數", "Input parameters", "入力パラメータ"],
    "\u63d2\u4ef6": ["外掛", "Plugin", "プラグイン"],
    "\u8ba4\u8bc1\u65b9\u5f0f": ["驗證方式", "Authentication", "認証方式"],
    "\u6388\u6743\u8303\u56f4\uff1a": ["授權範圍：", "Scopes:", "スコープ："],
    "\u72b6\u6001\u66f4\u65b0\u65f6\u95f4\uff1a": ["狀態更新時間：", "Updated:", "更新日時："],
    "\u8fde\u63a5\u6b63\u5e38\uff0c\u53ef\u7528\u4e8e\u81ea\u52a8\u5de5\u5177\u8c03\u7528\u3002": ["連線正常，可用於自動工具呼叫。", "Connection is healthy and ready for automatic tool calls.", "接続は正常です。自動ツール呼び出しに利用できます。"],
    "\u53ea\u8bfb\u5de5\u5177": ["唯讀工具", "Read-only tool", "読み取り専用ツール"],
    "\u6709\u6548\u671f\u81f3 ": ["有效期至 ", "Valid until ", "有効期限 "],
    "\u6a21\u578b\u56de\u590d": ["模型回覆", "Model reply", "モデル返信"],
    "\u5df2\u81ea\u52a8\u8c03\u7528 ": ["已自動呼叫 ", "Automatically called ", "自動呼び出し済み "],
    "\u6587\u4ef6": ["檔案", "File", "ファイル"],
    "\u6839\u636e\u95ee\u9898\u81ea\u52a8\u9009\u62e9": ["根據問題自動選擇", "Automatically selected based on your question:", "質問に基づき自動選択："],
    "\u5df2\u5b8c\u6210\u8bfb\u53d6\u3002": ["已完成讀取。", "Read completed.", "読み取りが完了しました。"],
    "\u5f53\u524d": ["目前", "Current", "現在"],
    "\u53ef\u5728\u4fa7\u680f\u7684\u63d2\u4ef6\u9875\u9762\u67e5\u770b\u3002": ["可在側欄的外掛頁面查看。", "View it in the Plugins sidebar.", "サイドバーのプラグインページで確認できます。"],
    " \u4e2a\u6587\u4ef6": [" 個檔案", " files", "個のファイル"],
    "\u5de5\u5177\u9009\u62e9\uff1a": ["工具選擇：", "Tool selection:", "ツール選択："],
    "\u6309\u6267\u884c\u6307\u4ee4\u81ea\u52a8\u5339\u914d": ["按執行指令自動匹配", "Matched automatically to run instructions", "実行指示に基づき自動選択"],
    "\u9009\u62e9\u6587\u4ef6": ["選擇檔案", "Choose files", "ファイルを選択"],
    "\u6682\u65e0\u53ef\u7528\u6587\u4ef6": ["暫無可用檔案", "No files available", "利用可能なファイルがありません"],
    "\u56de\u590d\u4fe1\u606f": ["回覆資訊", "Reply details", "返信の詳細"],
    "\u6d88\u606f\u4fe1\u606f": ["訊息資訊", "Message details", "メッセージの詳細"],
    "\u72b6\u6001": ["狀態", "Status", "状態"],
    "\u5de5\u5177\u8c03\u7528": ["工具呼叫", "Tool calls", "ツール呼び出し"],
    " \u7bc7\u6587\u6863": [" 篇文件", " documents", "件のドキュメント"],
    "对话根据语意自动调用已启用且可用的工具。": ["對話根據語意自動呼叫已啟用且可用的工具。", "The assistant automatically calls enabled and available tools based on your message.", "アシスタントはメッセージに応じて有効な利用可能なツールを自動呼び出しします。"],
    "你好！今天有什么需要我协助的吗？": ["你好！今天有什麼需要我協助的嗎？", "Hello! How can I help you today?", "こんにちは。今日はどのようなお手伝いをしましょうか？"],
    "Token 与耗时在接入真实响应后显示。": ["Token 與耗時在接入真實回應後顯示。", "Token usage and latency appear after a real response is connected.", "実際の応答を接続すると、トークン使用量と処理時間が表示されます。"],
    "每周": ["每週", "Every ", "毎週"],
    "上传": ["上傳", "Uploaded ", "アップロード "],
    "生成": ["產生", "Generated ", "生成 "],
    "查看": ["查看", "View ", "表示 "],
    "团队知识库": ["團隊知識庫", "Team knowledge base", "チームナレッジベース"],
    "项目资料": ["專案資料", "Project materials", "プロジェクト資料"],
    "一二三四五六日": ["一二三四五六日", "MTWTFSS", "月火水木金土日"],
    "帮我总结一段内容": ["幫我總結一段內容", "Summarize a passage for me", "文章を要約して"],
    "帮我分析一份数据": ["幫我分析一份資料", "Analyze some data for me", "データを分析して"],
    "帮我制定一个计划": ["幫我制定一個計畫", "Make a plan for me", "計画を立てて"],
    "给我一些灵感": ["給我一些靈感", "Give me some inspiration", "アイデアをください"],
    "加入输入框": ["加入輸入框", "Add to input", "入力欄に追加"],
    "正在整理信息…": ["正在整理資訊…", "Organizing information…", "情報を整理中…"],
    "可以。我会先提炼核心信息，再整理成清晰的结论和行动项。你可以继续补充内容、文件或具体要求。": ["可以。我會先提煉核心資訊，再整理成清晰的結論和行動項。你可以繼續補充內容、檔案或具體要求。", "Sure. I will identify the key information and organize clear conclusions and action items. You can continue with content, files, or specific requirements.", "はい。まず重要な情報を抽出し、明確な結論とアクション項目に整理します。内容、ファイル、具体的な要望を続けてお知らせください。"],
    "近期访问量与成交数持续增长。\n\n1. 优先关注增长明显的项目。\n2. 对异常波动补充原因说明。\n3. 将重点指标加入后续跟踪。": ["近期存取量與成交數持續成長。\n\n1. 優先關注成長明顯的專案。\n2. 對異常波動補充原因說明。\n3. 將重點指標加入後續追蹤。", "Visits and transactions continue to grow.\n\n1. Focus on projects with strong growth.\n2. Explain unusual fluctuations.\n3. Track key metrics going forward.", "閲覧数と成約数は引き続き増加しています。\n\n1. 成長の著しいプロジェクトを優先する。\n2. 異常な変動の原因を説明する。\n3. 主要指標を継続的に追跡する。"],
    "建议按优先级安排：\n\n1. 先完成接口回归测试。\n2. 再安排页面验收。\n3. 最后确认发布计划与负责人。": ["建議按優先順序安排：\n\n1. 先完成介面回歸測試。\n2. 再安排頁面驗收。\n3. 最後確認發布計畫與負責人。", "Plan by priority:\n\n1. Finish API regression tests.\n2. Schedule page acceptance.\n3. Confirm the release plan and owner.", "優先順位に沿って進めます：\n\n1. API回帰テストを完了する。\n2. ページ検証を実施する。\n3. リリース計画と担当者を確認する。"],
    "连接正常，可用于自动工具调用。": ["連線正常，可用於自動工具呼叫。", "Connection is healthy and ready for automatic tool calls.", "接続は正常です。自動ツール呼び出しに利用できます。"],
    "每次最多选择 6 个附件。": ["每次最多選擇 6 個附件。", "Select up to 6 attachments at a time.", "添付は一度に6個まで選択できます。"],
    "将恢复初始示例任务、文件、插件与会话。": ["將恢復初始範例任務、檔案、外掛與會話。", "This restores the initial sample tasks, files, plugins, and conversations.", "初期のサンプルタスク、ファイル、プラグイン、会話を復元します。"]
  },
  "zh-TW": {
    "运行中": "執行中", "已暂停": "已暫停", "需处理": "需處理", "已归档": "已歸檔", "排队中": "排隊中", "执行中": "執行中", "待确认": "待確認", "已完成": "已完成", "执行失败": "執行失敗", "已停止": "已停止", "结果未知": "結果未知", "已连接": "已連接", "已过期": "已過期", "已断开": "已中斷", "系统": "系統", "租户共享": "租戶共用", "个人": "個人", "上传文件": "上傳檔案", "生成文件": "產生檔案",
    "没有找到匹配的内容": "找不到符合的內容", "未启用": "未啟用", "未开放应用端": "未開放應用端", "需要连接账号": "需要連接帳號", "暂无可用工具": "暫無可用工具", "新对话": "新對話", "没有找到会话": "找不到會話", "AI 助手": "AI 助手", "文件": "檔案", "插件": "外掛", "执行记录": "執行紀錄", "执行详情": "執行詳情", "定时任务": "排程任務", "知识库": "知識庫", "每天": "每天", "工作日": "工作日", "仅一次": "僅一次", "未设置": "未設定", "全部": "全部", "搜索定时任务": "搜尋排程任務", "查看详情": "查看詳情", "全部任务": "全部任務", "刷新": "重新整理", "详情": "詳情", "查看结果": "查看結果", "还没有执行记录": "尚無執行紀錄", "执行记录不存在": "執行紀錄不存在", "未指定": "未指定", "搜索文件": "搜尋檔案", "回收站为空": "資源回收筒是空的", "没有找到文件": "找不到檔案", "搜索插件": "搜尋外掛", "可自动调用": "可自動呼叫", "账号": "帳號", "工具": "工具", "搜索账号": "搜尋帳號", "暂时没有连接账号": "暫無連線帳號", "搜索工具": "搜尋工具", "已启用": "已啟用", "已禁用": "已停用", "只读": "唯讀", "执行前确认": "執行前確認", "参数与策略": "參數與原則", "插件目录": "外掛目錄", "连接账号": "連接帳號", "待管理端确认": "待管理端確認", "请选择或新建会话": "請選擇或建立會話", "快捷操作": "快速操作", "您可以这样问": "您可以這樣問", "文本与数据": "文字與資料", "效率助手": "效率助手", "复制": "複製", "更多": "更多", "停止生成": "停止產生", "发送": "傳送", "新会话": "新會話", "文件分析": "檔案分析", "分析文件": "分析檔案", "取消": "取消", "确认": "確認", "应用端": "應用端", "管理端": "管理端", "无": "無", "尚未发现工具": "尚未發現工具", "查看账号": "查看帳號", "查看工具": "查看工具", "文件不存在": "檔案不存在", "下载": "下載", "已开始下载": "已開始下載", "已添加": "已新增", "已刷新": "已重新整理", "查看执行记录": "查看執行紀錄", "添加附件": "新增附件", "上传本地文件": "上傳本機檔案", "从文件中选择": "從檔案中選擇", "选择文件": "選擇檔案", "暂无可用文件": "暫無可用檔案", "确定": "確定", "只读工具": "唯讀工具", "已停止生成。": "已停止產生。", "已复制": "已複製", "复制内容": "複製內容", "回复信息": "回覆資訊", "消息信息": "訊息資訊", "选择模型": "選擇模型", "默认模型": "預設模型", "选择知识库": "選擇知識庫", "完成": "完成", "语音输入": "語音輸入", "重置演示": "重設示範", "演示数据已重置": "示範資料已重設", "没有找到会话": "找不到會話", "个人空间": "個人空間", "全部范围": "全部範圍", "来源": "來源", "范围": "範圍", "标识": "識別碼", "地址": "網址", "启用状态": "啟用狀態", "开放终端": "開放終端", "工具能力": "工具能力", "调用状态": "呼叫狀態", "调用提示": "呼叫提示", "输入参数": "輸入參數", "认证方式": "驗證方式", "授权范围": "授權範圍", "状态更新时间": "狀態更新時間", "操作确认信息": "操作確認資訊", "有效期至": "有效期限至", "模型回复": "模型回覆", "正在生成…": "正在產生…", "新建": "新增", "历史会话": "歷史會話", "首页": "首頁", "消息": "訊息", "我的": "我的", "明亮": "明亮", "暗黑": "暗色", "侧栏": "側欄", "重置": "重設", "关闭弹层": "關閉彈層", "返回对话": "返回對話", "打开历史会话侧栏": "開啟歷史會話側欄", "助手功能": "助手功能", "底部导航": "底部導覽", "原型评审控件": "原型評審控件", "继续输入问题": "繼續輸入問題", "输入问题": "輸入問題", "搜索会话": "搜尋會話", "Taro 原型 · 本地演示": "Taro 原型 · 本機示範", "Taro AI 助手侧栏原型": "Taro AI 助手側欄原型"
  },
  "en-US": {
    "运行中": "Running", "已暂停": "Paused", "需处理": "Needs attention", "已归档": "Archived", "排队中": "Queued", "执行中": "Running", "待确认": "Awaiting approval", "已完成": "Completed", "执行失败": "Failed", "已停止": "Stopped", "结果未知": "Unknown result", "已连接": "Connected", "已过期": "Expired", "已断开": "Disconnected", "系统": "System", "租户共享": "Shared by tenant", "个人": "Personal", "上传文件": "Uploaded file", "生成文件": "Generated file",
    "没有找到匹配的内容": "No matching content", "未启用": "Disabled", "未开放应用端": "Unavailable in the app", "需要连接账号": "Account connection required", "暂无可用工具": "No tools available", "新对话": "New conversation", "没有找到会话": "No conversations found", "AI 助手": "AI Assistant", "文件": "Files", "插件": "Plugins", "执行记录": "Run history", "执行详情": "Run details", "定时任务": "Scheduled tasks", "知识库": "Knowledge base", "每天": "Daily", "工作日": "Weekdays", "仅一次": "Once", "未设置": "Not set", "全部": "All", "搜索定时任务": "Search scheduled tasks", "查看详情": "View details", "全部任务": "All tasks", "刷新": "Refresh", "详情": "Details", "查看结果": "View result", "还没有执行记录": "No runs yet", "执行记录不存在": "Run not found", "未指定": "Not specified", "搜索文件": "Search files", "回收站为空": "Trash is empty", "没有找到文件": "No files found", "搜索插件": "Search plugins", "可自动调用": "Can be called automatically", "账号": "Account", "工具": "Tools", "搜索账号": "Search accounts", "暂时没有连接账号": "No connected accounts", "搜索工具": "Search tools", "已启用": "Enabled", "已禁用": "Disabled", "只读": "Read-only", "执行前确认": "Confirm before running", "参数与策略": "Parameters and policy", "插件目录": "Plugin catalog", "连接账号": "Connected accounts", "待管理端确认": "Awaiting admin approval", "请选择或新建会话": "Select or create a conversation", "快捷操作": "Quick actions", "您可以这样问": "Try asking", "文本与数据": "Text and data", "效率助手": "Productivity", "复制": "Copy", "更多": "More", "停止生成": "Stop generating", "发送": "Send", "新会话": "New conversation", "文件分析": "File analysis", "分析文件": "Analyze file", "取消": "Cancel", "确认": "Confirm", "应用端": "App", "管理端": "Admin", "无": "None", "尚未发现工具": "No tools found", "查看账号": "View account", "查看工具": "View tools", "文件不存在": "File not found", "下载": "Download", "已开始下载": "Download started", "已添加": "Added", "已刷新": "Refreshed", "查看执行记录": "View run history", "添加附件": "Add attachment", "上传本地文件": "Upload local file", "从文件中选择": "Choose from files", "选择文件": "Choose files", "暂无可用文件": "No files available", "确定": "Done", "只读工具": "Read-only tool", "已停止生成。": "Generation stopped.", "已复制": "Copied", "复制内容": "Copy content", "回复信息": "Reply details", "消息信息": "Message details", "选择模型": "Choose model", "默认模型": "Default model", "选择知识库": "Choose knowledge base", "完成": "Done", "语音输入": "Voice input", "重置演示": "Reset demo", "演示数据已重置": "Demo data reset", "个人空间": "Personal space", "全部范围": "All scopes", "来源": "Source", "范围": "Scope", "标识": "Identifier", "地址": "Endpoint", "启用状态": "Status", "开放终端": "Terminals", "工具能力": "Tool capabilities", "调用状态": "Call status", "调用提示": "Call instructions", "输入参数": "Input parameters", "认证方式": "Authentication", "授权范围": "Scopes", "状态更新时间": "Updated", "操作确认信息": "Approval details", "有效期至": "Valid until", "模型回复": "Model reply", "正在生成…": "Generating…", "新建": "New", "历史会话": "Conversation history", "首页": "Home", "消息": "Messages", "我的": "Me", "明亮": "Light", "暗黑": "Dark", "侧栏": "Sidebar", "重置": "Reset", "关闭弹层": "Close dialog", "返回对话": "Back to conversation", "打开历史会话侧栏": "Open conversation history", "助手功能": "Assistant features", "底部导航": "Bottom navigation", "原型评审控件": "Prototype review controls", "继续输入问题": "Ask a follow-up question", "输入问题": "Enter your question", "搜索会话": "Search conversations", "Taro 原型 · 本地演示": "Taro prototype · Local demo", "Taro AI 助手侧栏原型": "Taro AI Assistant sidebar prototype"
  },
  "ja-JP": {
    "运行中": "実行中", "已暂停": "一時停止", "需处理": "対応が必要", "已归档": "アーカイブ", "排队中": "待機中", "执行中": "実行中", "待确认": "承認待ち", "已完成": "完了", "执行失败": "失敗", "已停止": "停止", "结果未知": "結果不明", "已连接": "接続済み", "已过期": "期限切れ", "已断开": "切断", "系统": "システム", "租户共享": "テナント共有", "个人": "個人", "上传文件": "アップロードファイル", "生成文件": "生成ファイル",
    "没有找到匹配的内容": "一致する内容がありません", "未启用": "無効", "未开放应用端": "アプリで利用できません", "需要连接账号": "アカウント接続が必要です", "暂无可用工具": "利用可能なツールがありません", "新对话": "新しい会話", "没有找到会话": "会話がありません", "AI 助手": "AI アシスタント", "文件": "ファイル", "插件": "プラグイン", "执行记录": "実行履歴", "执行详情": "実行の詳細", "定时任务": "スケジュールタスク", "知识库": "ナレッジベース", "每天": "毎日", "工作日": "平日", "仅一次": "一度のみ", "未设置": "未設定", "全部": "すべて", "搜索定时任务": "スケジュールタスクを検索", "查看详情": "詳細を見る", "全部任务": "すべてのタスク", "刷新": "更新", "详情": "詳細", "查看结果": "結果を見る", "还没有执行记录": "実行履歴がありません", "执行记录不存在": "実行履歴が見つかりません", "未指定": "未指定", "搜索文件": "ファイルを検索", "回收站为空": "ゴミ箱は空です", "没有找到文件": "ファイルがありません", "搜索插件": "プラグインを検索", "可自动调用": "自動呼び出し可能", "账号": "アカウント", "工具": "ツール", "搜索账号": "アカウントを検索", "暂时没有连接账号": "接続アカウントがありません", "搜索工具": "ツールを検索", "已启用": "有効", "已禁用": "無効", "只读": "読み取り専用", "执行前确认": "実行前に確認", "参数与策略": "パラメータとポリシー", "插件目录": "プラグインカタログ", "连接账号": "接続アカウント", "待管理端确认": "管理者の承認待ち", "请选择或新建会话": "会話を選択または作成してください", "快捷操作": "クイック操作", "您可以这样问": "質問してみましょう", "文本与数据": "テキストとデータ", "效率助手": "生産性", "复制": "コピー", "更多": "その他", "停止生成": "生成を停止", "发送": "送信", "新会话": "新しい会話", "文件分析": "ファイル分析", "分析文件": "ファイルを分析", "取消": "キャンセル", "确认": "確認", "应用端": "アプリ", "管理端": "管理画面", "无": "なし", "尚未发现工具": "ツールがありません", "查看账号": "アカウントを見る", "查看工具": "ツールを見る", "文件不存在": "ファイルが存在しません", "下载": "ダウンロード", "已开始下载": "ダウンロードを開始しました", "已添加": "追加しました", "已刷新": "更新しました", "查看执行记录": "実行履歴を見る", "添加附件": "添付を追加", "上传本地文件": "ローカルファイルをアップロード", "从文件中选择": "ファイルから選択", "选择文件": "ファイルを選択", "暂无可用文件": "利用可能なファイルがありません", "确定": "完了", "只读工具": "読み取り専用ツール", "已停止生成。": "生成を停止しました。", "已复制": "コピーしました", "复制内容": "内容をコピー", "回复信息": "返信の詳細", "消息信息": "メッセージの詳細", "选择模型": "モデルを選択", "默认模型": "デフォルトモデル", "选择知识库": "ナレッジベースを選択", "完成": "完了", "语音输入": "音声入力", "重置演示": "デモをリセット", "演示数据已重置": "デモデータをリセットしました", "个人空间": "個人スペース", "全部范围": "すべての範囲", "来源": "ソース", "范围": "範囲", "标识": "識別子", "地址": "エンドポイント", "启用状态": "状態", "开放终端": "対応端末", "工具能力": "ツール機能", "调用状态": "呼び出し状態", "调用提示": "呼び出し指示", "输入参数": "入力パラメータ", "认证方式": "認証方式", "授权范围": "スコープ", "状态更新时间": "更新日時", "操作确认信息": "承認の詳細", "有效期至": "有効期限", "模型回复": "モデル返信", "正在生成…": "生成中…", "新建": "新規", "历史会话": "会話履歴", "首页": "ホーム", "消息": "メッセージ", "我的": "マイページ", "明亮": "ライト", "暗黑": "ダーク", "侧栏": "サイドバー", "重置": "リセット", "关闭弹层": "ダイアログを閉じる", "返回对话": "会話に戻る", "打开历史会话侧栏": "会話履歴を開く", "助手功能": "アシスタント機能", "底部导航": "ボトムナビゲーション", "原型评审控件": "プロトタイプ確認", "继续输入问题": "質問を続けて入力", "输入问题": "質問を入力", "搜索会话": "会話を検索", "Taro 原型 · 本地演示": "Taro プロトタイプ · ローカルデモ", "Taro AI 助手侧栏原型": "Taro AI アシスタントサイドバー"
  }
}

for (const [index, code] of ['zh-TW', 'en-US', 'ja-JP'].entries()) Object.assign(messages[code], Object.fromEntries(Object.entries(messages.demo).map(([key, value]) => [key, value[index]])))
delete messages.demo

const requested = new URLSearchParams(window.location.search).get('locale')
const locale = ['zh-CN', 'zh-TW', 'en-US', 'ja-JP'].includes(requested) ? requested : 'zh-CN'

/** 按当前演示语言翻译界面文案，未知文案保留原文。 */
export function t(text, params = {}) {
  let value = messages[locale][text] ?? text
  for (const [key, replacement] of Object.entries(params)) value = value.replaceAll(`{${key}}`, replacement)
  return value
}

/** 翻译模板结果中的文本节点与无障碍属性，保留标签和插值结果。 */
export function html(strings, ...values) {
  let output = strings.reduce((result, part, index) => result + part + (index < values.length ? String(values[index] ?? '') : ''), '')
  output = output.replace(/>([^<]+)</g, (_, text) => `>${t(text)}<`)
  output = output.replace(/>([^<]+)</g, (_, text) => `>${t(text)}<`)
  output = output.replace(/(aria-label|placeholder)="([^"]*[\u3400-\u9fff][^"]*)"/g, (_, name, text) => `${name}="${t(text)}"`)
  return output
}

/** 当前演示语言。 */
export const currentLocale = locale

/** 翻译静态 HTML 的 data-i18n 文本与常用属性。 */
export function translateDocument() {
  document.documentElement.lang = locale
  document.querySelectorAll('body *').forEach(node => {
    if (!node.children.length && node.textContent.trim()) node.textContent = t(node.textContent.trim())
  })
  document.querySelectorAll('[data-i18n]').forEach(node => { node.textContent = t(node.dataset.i18n) })
  document.querySelectorAll('[data-i18n-aria]').forEach(node => { node.setAttribute('aria-label', t(node.dataset.i18nAria)) })
  document.querySelectorAll('[data-i18n-placeholder]').forEach(node => { node.setAttribute('placeholder', t(node.dataset.i18nPlaceholder)) })
}
