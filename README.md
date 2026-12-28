# TransReader (Go / MyGo)

TransReader 的 Go 重写版，用 [MyGo](https://mygo.run) 的原生 UI：界面不用网页，由 MyGo
直接用 GPU 绘制。支持 macOS 和 Windows。需要系统深层能力（读取选中文字、模拟按键、
OCR、框选截图）的部分放在原生模块 `modules/desktop` 里：macOS 用 Swift（辅助功能、
CGEvent、Vision），Windows 用 Rust（UI Automation、SendInput、Windows.Media.Ocr）。

## 运行

```bash
go tool mygo dev            # 开发，改 .go 文件自动重启
go tool mygo build          # 打包到 build/darwin-arm64/TransReader.app
open build/darwin-arm64/TransReader.app

go test ./...               # 单元测试与视图测试
TR_LIVE=1 go test -run 'TestLive' -v ./          # 真实调用一次 API / 有道
TR_GRAMMAR_LIVE=1 go test -run TestGrammarCasesLive -v ./  # 用配置里的模型跑 testdata/grammar_cases.json 的语法测试句；TR_GRAMMAR_CASE=关键词 只跑一句，TR_GRAMMAR_ENGINE=ai 或 deepl 临时换引擎
TR_DESKTOP=1 go test -run TestDesktop -v ./      # 驱动 TextEdit 验证写入
go tool mygo native check ./modules/desktop      # 检查 Swift 模块
```

### Windows

需要 Go 和 Rust（[rustup](https://rustup.rs)，默认的 MSVC 工具链即可）。macOS 上开发不需要 Rust。

```powershell
go tool mygo dev                                  # 开发
go tool mygo build -platform windows/amd64        # 打包到 build\windows-amd64\，并生成 NSIS 安装包
.\build\windows-amd64\TransReader.exe
go tool mygo native check -lang rust ./modules/desktop   # 检查 Rust 模块
```

在 Linux / macOS 上也能交叉编译：装好 `zig` 和 `cargo-zigbuild`，并
`rustup target add x86_64-pc-windows-gnu`，再运行
`go tool mygo build -platform windows/amd64 -skip-installer`。

Windows 版与 macOS 版的差别：

- 默认快捷键是 Ctrl+Alt+字母（macOS 是 ⌥⌘+字母）；设置里的 cmd 指 Windows 键
- 不需要授权，没有「权限」设置和权限引导；也没有 PopClip
- 写作辅助直接改写输入框的整段内容；只选中一部分时，按键输入替换选区
- 读取网页地址靠浏览器地址栏，「从已打开网页添加」每个浏览器窗口只能读到当前标签页
- 截图翻译用 Windows 自带 OCR，系统里需要有英语语言包（设置 → 时间和语言 → 语言）
- 以管理员身份运行的程序，普通权限的 TransReader 不能向它输入文字（Windows 的 UIPI 限制）
- 命令行工具 `transreader.exe` 是 GUI 程序：在终端直接运行时输出会出现在提示符之后，
  管道和重定向（Agent 调用时就是这样）不受影响

## 命令行与 Agent Skill

同一份可执行文件也是命令行工具，输出 JSON，适合脚本和 Agent 调用：

第一次安装：打开 TransReader，菜单栏「安装命令行工具与 Skill…」，或
设置 →「命令行与 Skill」→ 安装。安装是手动的，不会在后台自动写你的目录。

装好入口之后：

```bash
transreader setup                                   # 已装入口后重新安装/修复
transreader translate "The study shows that attention works."
transreader word ubiquitous
transreader history digest --days 30                # 30 天的语法/生词画像
transreader learn due                               # 今天要复习的题
transreader skill install                           # ~/.agents/skills 及各 Agent 目录
transreader skill check                             # 检查独立发版的 skill 更新
transreader skill update                            # 验签、校验能力、更新（保留回滚点）
transreader skill rollback                          # 回到上一版
transreader doctor                                  # 配置、数据库、入口、skill 自检
```

翻译和查词默认写入同一份历史库；`learn` 把诊断、讲解、练习和作答写回 SQLite，
`history digest` 区分「读到过」与「做错过」，避免把阅读量误判成语法薄弱。

自带 skill `transreader-coach` 会引导 Agent：读历史 → 诊断 → 用用户原句讲解 →
出同类题 → 逐题判分 → 写入复习计划。安装位置遵循 Agent Skills 约定：
`~/.agents/skills/transreader-coach`，并按已存在的 Agent 目录链接到
`~/.claude/skills`、`~/.codex/skills` 等。写作辅助的纠错记录默认关闭，可在
设置里开启，作为产出型错误的证据。

Skill 与 App 分开发版：推送 `skill-v1.4.0` 这样的 tag，`Skill release` workflow 会
生成 zip、带文件哈希的 `skill-manifest.json` 和 Ed25519 签名，并把 manifest 推到
`skill-latest` 分支。`skill check` 读取它；`skill update` 先验签、再检查
`requires` 里的 CLI capability，然后原子替换并保留上一版。`skill` 内容因此不必等
App 签名/公证发版。

界面测试（不需要辅助功能权限）：

```bash
go build -tags e2e -o /tmp/tr-e2e .
MYGO_AUTOMATION=/tmp/tr-e2e.sock /tmp/tr-e2e &
# 然后用 Unix socket 发 JSON: windows / tree / act / capture
```

## 功能

| 功能 | 说明 |
| --- | --- |
| 截取翻译 | 全局快捷键 → 系统框选 → Vision OCR → 翻译 |
| 划词监控 | 轮询选中文本，单词查词、句子翻译；应用可设为包含或排除（从运行中的应用选择），排除网址可从 Safari / Chrome 等已打开的标签页添加；Cmd+C 复制时自动取消 |
| 写作辅助 | 中文选中 → 英文；英文选中 → 语法修正，边流式边写回光标处 |
| 翻译剪贴板 | 菜单栏或快捷键翻译剪贴板内容 |
| 查询 | 全局快捷键（默认 Ctrl+Option+Cmd+F，Windows 为 Ctrl+Shift+Alt+F）打开主窗口的翻译页，光标直接在输入框里 |
| 查词 | 有道词典优先，失败时用 AI；音标、按词性分组的释义、例句、近义词、相关词 |
| 命令行 / Skill | `transreader` 输出 JSON：翻译、查词、历史摘要、学习记录；自带 `transreader-coach` skill |
| Skill 独立更新 | `skill-v*` 独立发版，签名 manifest，`check/update/rollback/pin`，不跟 App 版本绑定 |
| 词库 | 读写 `~/.transreader/vocab.canvas`，搜索、删除 |
| 阅读记录 | 与 Python 版共用的 SQLite 历史 |
| 统计 | 翻译次数、句子数、查词次数、平均用时、按天与应用分布 |
| 权限引导 | 浮窗贴着系统设置窗口显示，把 TransReader 图标直接拖进权限列表；授权后自动打勾并淡出关闭 |
| 设置 | 主窗口内的第五个标签页：服务商 / API Key / 模型 / 翻译模式（翻译 + 解析 / 仅翻译）/ 翻译引擎（谷歌、必应、DeepL）/ 朗读（系统、必应语音）/ 快捷键 / 划词 / 代理 / 权限 / 更新 |
| 菜单栏 | 托盘菜单、全局快捷键（含 Hyper = Ctrl+Option+Shift+Cmd） |
| PopClip | 菜单栏可安装扩展；`POST /api/translate` 与 `transreader://translate?text=` 都支持 |
| 系统通知 | 按设置发送完成 / 失败通知 |
| 网络代理 | HTTP 与 SOCKS5 |
| 自动更新 | 后台检查 GitHub Releases，菜单栏「检查更新…」可手动检查；安装后重启生效 |

## 权限引导

应用缺少辅助功能或屏幕录制权限时，会打开对应的系统设置页面，并在设置窗口旁边显示一个
引导浮窗：

- 浮窗里的应用图标可以直接拖到系统设置的权限列表（`transfer.FileData` 发起的系统级拖拽）
- 悬停时图标抬起、拖拽时变淡，等待授权时有一圈脉动的光环，箭头每秒朝列表方向轻推一次
- 浮窗位置按系统设置窗口的实际位置计算（用 `CGWindowList`，不需要任何权限）
- 授权成功后显示对勾，1.4 秒后淡出关闭

注意：构建使用 `mygo.json` 里配置的 Developer ID 证书签名并公证，重新构建后权限通常保留；只有更换签名身份或 bundle id 时，macOS 才会要求重新授权。

## Code signing policy

**Free code signing provided by SignPath.io, certificate by SignPath Foundation.**

Windows 构建的签名范围、团队角色与发布流程见 [docs/code-signing-policy.md](docs/code-signing-policy.md)，
数据处理说明见 [PRIVACY.md](PRIVACY.md)。

## 与 Python 版的关系

配置、词库、历史数据库都用同一份文件（`~/.transreader/`），所以两者可以读同一份数据。
写配置时只更新本版认识的键，其余原样保留。

## Skill 独立发版

Skill 不跟 App 版本绑定。修改 `resources/skills/transreader-coach/` 后：

```bash
# 1. 改 resources/skills/transreader-coach/VERSION，例如 1.4.0
# 2. 打 tag 并推送
git tag skill-v1.4.0
git push origin skill-v1.4.0
```

`Skill release` workflow 会：

1. 校验 tag 与 `VERSION` 一致；
2. 生成确定性 zip、`skill-manifest.json`、Ed25519 签名；
3. 发布 `skill-v1.4.0` release；
4. 把 manifest 推到 `skill-latest` 分支，供 `transreader skill check` 读取。

客户端更新是手动的：

```bash
transreader skill check
transreader skill update
transreader skill rollback
```

更新前会校验签名、每个文件的 sha256、`minAppVersion` 和 `requires` 里的 CLI
capability；不兼容的 skill 不会装上。默认复用 App 更新密钥签名，可在
`mygo.json` 的 `skillUpdates.publicKey` 换成独立密钥。

## 发布与自动更新

应用内置 MyGo updater（`plugins/updater/native`，界面用原生 UI 绘制），从 GitHub
Releases 检查更新。发版只需把新版本号提交到 main：

```bash
# 修改 mygo.json 的 version，并在 CHANGELOG.md 加上同名 ## 章节，一起提交到 main
git commit -am "Release 0.1.0"
git push origin main
```

main 上的版本号还没有对应的 `v<version>` tag 时，`.github/workflows/release.yml`
会自动发版；版本号已有 tag 的推送什么也不做。自动发版没跑成时，也可以自己推
`v<version>` tag，或在 Actions 页手动运行 Release（发 main 上的版本，已有 tag 就沿用）。

`.github/workflows/release.yml` 会：

1. 校验 `mygo.json` 版本和 `CHANGELOG.md` 章节一致（自己推 tag 时也校验 tag），
   需要时在该提交上建 `v<version>` tag；
2. 创建 draft release；
3. 在 macOS runner 上导入 Developer ID 证书和公证凭据，构建 `darwin/universal` 应用，
   签名、公证，并把票据装订到 app 和 DMG；
4. 生成签名的更新包、delta 更新和 `update-darwin-universal.json`，上传到该 release；
5. macOS 完成后，在 Windows runner 上构建 `windows/amd64` 应用和 NSIS 安装包
   `transreader-setup-<version>-amd64.exe`，连同 `install.ps1`、签名的更新包和
   `update-windows-amd64.json` 上传到同一个 release（安装包暂未做 Authenticode
   签名，打开时 Windows 会弹 SmartScreen 提示，见 [docs/code-signing-policy.md](docs/code-signing-policy.md)）；
6. 发布 release（tag 带 `-` 时作为 prerelease），已安装的应用随后就能自动更新。

需要在仓库的 Settings → Secrets and variables → Actions 里配置：

| Secret | 内容 |
| --- | --- |
| `MACOS_CERTIFICATE` | 含私钥的 Developer ID Application `.p12`，base64 编码 |
| `MACOS_CERTIFICATE_PASSWORD` | `.p12` 的密码 |
| `APPLE_ID` | Apple ID |
| `APPLE_TEAM_ID` | 团队 ID：`APLSZTYYRA` |
| `APPLE_APP_PASSWORD` | Apple ID 的 app 专用密码 |
| `MYGO_UPDATER_PRIVATE_KEY` | `mygo keygen` 生成的 `mygo-update.key` 内容 |

```bash
base64 -i certificate.p12 | gh secret set MACOS_CERTIFICATE
gh secret set MACOS_CERTIFICATE_PASSWORD
gh secret set APPLE_ID
gh secret set APPLE_TEAM_ID
gh secret set APPLE_APP_PASSWORD
gh secret set MYGO_UPDATER_PRIVATE_KEY < ~/Library/Application\ Support/mygo/update-keys/mygo-update.key
```

更新签名私钥保存在本机 `~/Library/Application Support/mygo/update-keys/mygo-update.key`，
务必另行备份：丢失后已安装的应用无法再接受新版本。公钥已经写入 `mygo.json` 的
`updates.publicKey`，之后不要更换。

## 文件

| 文件 | 内容 |
| --- | --- |
| `main.go` | 启动：窗口、托盘、快捷键 |
| `view.go` / `view_tabs.go` | 主界面：顶栏、侧栏、结果、词库、阅读、统计 |
| `card.go` | 翻译卡片与语法树 |
| `settings.go` | 设置标签页 |
| `state.go` | 应用状态与翻译任务 |
| `monitor.go` | 划词监控 |
| `assist.go` | 写作辅助、截图翻译、剪贴板翻译 |
| `word.go` / `vocab.go` / `history.go` | 查词、词库、历史与统计 |
| `llm.go` / `translate.go` / `prompt.go` | 流式调用与 JSON 解析；`prompt.go` 的提示词最初由 Python 版的 `translator.py` 生成，现在直接在这里改，「翻译」模式的提示词在 `translate.go` |
| `config.go` | 读写 `~/.transreader/config.json` |
| `external.go` / `notify.go` / `actions.go` | 深链与本地 HTTP、通知、PopClip 安装 |
| `cli*.go` / `learn.go` / `grammar_tags.go` | 命令行、学习记录、语法标签与历史摘要 |
| `skill.go` / `resources/skills/` | 自带 skill 的内容与安装 |
| `docs/cli-and-skill.md` | 命令行与 skill 的设计方案 |
| `modules/desktop/` | 原生模块：`desktop.go` 是接口；`swift/` 是 macOS 实现（辅助功能、模拟按键、Vision OCR、截屏）；`rust/src/win/` 是 Windows 实现（UI Automation、SendInput、剪贴板、框选截图、Windows OCR） |
| `platform_other.go` / `platform_windows.go` | 两个平台在 Go 这边的差别：默认快捷键与写法、权限设置、只属于 macOS 的菜单项、顶栏留白 |
| `audio_*.go` / `console_*.go` | 按平台播放发音；Windows 上命令行工具接上终端输出 |
| `.github/workflows/release.yml` | main 上版本号变化（或推 tag）触发的 macOS 签名、公证、打包，Windows 安装包构建，以及自动更新发布 |
| `.github/workflows/windows.yml` | PR 与 main 上的 Windows 构建检查 |
| `CHANGELOG.md` | 版本更新说明，发布时写入更新清单 |

## License

MIT，见 [LICENSE](LICENSE)。
