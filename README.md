# TransReader (Go / MyGo)

TransReader 的 Go 重写版，用 [MyGo](https://mygo.run) 的原生 UI：界面不用网页，由 MyGo
直接用 GPU 绘制。需要 macOS 深层能力（辅助功能、模拟按键、Vision OCR）的部分放在
Swift 原生模块 `modules/desktop` 里。

## 运行

```bash
go tool mygo dev            # 开发，改 .go 文件自动重启
go tool mygo build          # 打包到 build/darwin-arm64/TransReader.app
open build/darwin-arm64/TransReader.app

go test ./...               # 单元测试与视图测试
TR_LIVE=1 go test -run 'TestLive' -v ./          # 真实调用一次 API / 有道
TR_DESKTOP=1 go test -run TestDesktop -v ./      # 驱动 TextEdit 验证写入
go tool mygo native check ./modules/desktop      # 检查 Swift 模块
```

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
| 划词监控 | 轮询选中文本，单词查词、句子翻译；白名单应用、排除网址、Cmd+C 复制时自动取消 |
| 写作辅助 | 中文选中 → 英文；英文选中 → 语法修正，边流式边写回光标处 |
| 翻译剪贴板 | 菜单栏或快捷键翻译剪贴板内容 |
| 查词 | 有道词典优先，失败时用 AI；音标、按词性分组的释义、例句、近义词、相关词 |
| 词库 | 读写 `~/.transreader/vocab.canvas`，搜索、删除 |
| 阅读记录 | 与 Python 版共用的 SQLite 历史 |
| 统计 | 翻译次数、句子数、查词次数、平均用时、按天与应用分布 |
| 权限引导 | 浮窗贴着系统设置窗口显示，把 TransReader 图标直接拖进权限列表；授权后自动打勾并淡出关闭 |
| 设置 | 主窗口内的第五个标签页：服务商 / API Key / 模型 / 显示模式 / 快捷键 / 划词 / 代理 / 权限 / 更新 |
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

## 与 Python 版的关系

配置、词库、历史数据库都用同一份文件（`~/.transreader/`），所以两者可以读同一份数据。
写配置时只更新本版认识的键，其余原样保留。

## 发布与自动更新

应用内置 MyGo updater（`plugins/updater/native`，界面用原生 UI 绘制），从 GitHub
Releases 检查更新。推送与 `mygo.json` 中 `version` 一致的 tag 即可发布：

```bash
# 先修改 mygo.json 的 version，并在 CHANGELOG.md 加上同名 ## 章节
git tag v0.1.0
git push origin v0.1.0
```

`.github/workflows/release.yml` 会：

1. 校验 tag、`mygo.json` 版本和 `CHANGELOG.md` 章节一致；
2. 创建 draft release；
3. 在 macOS runner 上导入 Developer ID 证书和公证凭据，构建 `darwin/universal` 应用，
   签名、公证，并把票据装订到 app 和 DMG；
4. 生成签名的更新包、delta 更新和 `update-darwin-universal.json`，上传到该 release；
5. 发布 release（tag 带 `-` 时作为 prerelease），已安装的应用随后就能自动更新。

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
| `llm.go` / `translate.go` / `prompt.go` | 流式调用与 JSON 解析；提示词由 `translator.py` 生成 |
| `config.go` | 读写 `~/.transreader/config.json` |
| `external.go` / `notify.go` / `actions.go` | 深链与本地 HTTP、通知、PopClip 安装 |
| `modules/desktop/` | Swift 原生模块：辅助功能、模拟按键、OCR、截屏 |
| `.github/workflows/release.yml` | tag 触发的签名、公证、打包与自动更新发布 |
| `CHANGELOG.md` | 版本更新说明，发布时写入更新清单 |
