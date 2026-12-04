# Changelog

## 0.2.0

- 新增命令行 `transreader`：翻译、查词、历史摘要、学习记录，全部 JSON 输出
- `history digest` 聚合 30 天语法与生词画像，区分接触量、追问、写作错误与练习正确率
- `learn save/due/answer/weak`：诊断、讲解、练习、作答与间隔复习写回 SQLite
- 自带 `transreader-coach` skill，安装到 `~/.agents/skills` 并链接各 Agent 目录
- 菜单栏与设置页新增命令行/Skill 安装入口；写作纠错记录可选入库
- Skill 独立发版：`skill-v*` tag、签名 manifest、`skill check/update/rollback/pin`
- Skill 更新前校验 CLI capability 与最低 App 版本；App 升级不覆盖已安装的新版 skill

## 0.1.2

- 设置页可录制全局快捷键，保存后立即生效；Esc 取消，Delete 恢复默认
- 词库、阅读记录、统计页支持滚动
- 设置页显示当前版本，并新增「检查更新…」、自动检查开关与更新状态

## 0.1.1

- 划词监控防重复触发：当前选中文本与最新结果一致时不再重复翻译

## 0.1.0

首个版本：

- 划词监控：选中单词查词，选中句子翻译；支持应用白名单、网址排除与剪贴板翻译
- 划词查词、翻译剪贴板、截取屏幕翻译、写作辅助
- 词库、阅读记录、统计
- 菜单栏应用、全局快捷键、PopClip 扩展与本地 HTTP / 深链接口
- 签名与公证的 macOS 应用，可从 GitHub Releases 自动更新
