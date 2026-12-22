# transreader CLI 参考

所有命令输出一个 JSON 信封：

```json
{"schema": "transreader.cli/1", "ok": true, "command": "history digest", "data": {}, "warnings": []}
```

失败：

```json
{"schema": "transreader.cli/1", "ok": false, "command": "translate",
 "error": {"code": "no_api_key", "message": "...", "hint": "..."}}
```

退出码：0 成功，2 参数，3 配置/Key，4 网络/服务商，5 未找到，6 数据库，7 skill 已存在。

## translate

```bash
transreader translate "text" [--mode analyze|translate] [--compact] [--no-save] [--timeout 120]
pbpaste | transreader translate -
transreader translate -f chapter.md
```

`data`：`id`（写入历史后的行号）、`at`、`source`、`provider`、`model`、`elapsedMs`、`characters`、`sentences[]`。

`sentences[]` 字段：`en`、`zh`、`structure`、`tense`、`tip`、`analysis.chunks[]`（`--compact` 时省略）、`explanations[]`。

`--mode` 默认 `analyze`（带语法分析）；`translate` 只翻译，没有 `analysis`，`structure`/`tense`/`tip` 为空。需要语法数据时不要传 `translate`。

默认写入历史，`--no-save` 关闭。写库失败只给 `warnings`，翻译结果仍返回。

## word

```bash
transreader word ubiquitous [--no-save] [--youdao-only|--ai-only]
```

`data`：`word`、`phonetic`、`audio`、`meanings[]`、`examples[]`、`synonyms[]`、`rel_words[]`、`source`、`at`。

不是单词时返回 `not_a_word`。

## history sentences

```bash
transreader history sentences [--limit 20] [--since 7d] [--until 2026-12-01]
  [--app Safari] [--q text] [--tag clause_relative] [--id 128] [--full]
  [--fields id,at,en,zh,structure,tense,tip]
```

`data`：`total`（匹配的句子数）、`returned`、`sentences[]`。

默认字段：`id`、`sentenceIndex`、`at`、`sourceApp`、`sourceUrl`、`en`、`zh`、`structure`、`tense`、`tip`、`explanations`。
`--full` 加 `analysis`；`--fields` 精确选择。

`--id` 返回该条翻译的全部句子。

## history words

```bash
transreader history words [--limit 50] [--since 30d] [--q text] [--min-count 2] [--all]
```

默认按词去重：`{word, count, lastSeen, phonetic, meanings[], lookupIds[]}`。
`--all` 返回每次查询。

## history digest

```bash
transreader history digest [--days 30]
```

`data`：

- `range`、`taxonomyVersion`
- `totals`：`translations`、`sentences`、`wordLookups`、`uniqueWords`、`explanations`、`writingReviews`、`studySessions`
- `tags[]`：`tag`、`label`、`category`、`exposure`、`askedAbout`、`writingErrors`、`quizAttempts`、`quizAccuracy`、`score`、`sentenceIds[]`、`example`
- `tenses[]`：`tags` 中时态的子集
- `topWords[]`：`word`、`count`、`meaning`、`lastSeen`
- `recentQuestions[]`：`sentenceId`、`selected`、`question`、`at`
- `writingErrors[]`：`type`、`count`、`examples[]`
- `previousSessions[]`：`id`、`at`、`summary`、`tags[]`

## history writing

```bash
transreader history writing [--limit 50] [--since 90d]
```

`data.corrections[]`：`id`、`at`、`original`、`corrected`、`notes[]`（`type`、`from`、`to`、`reason`）、`sourceApp`。

只有设置里开启 `writing_review_enabled` 后才有记录。

## history search

```bash
transreader history search "attention"
```

`data`：`query`、`sentences[]`、`words[]`。

## learn save

```bash
transreader learn save -f session.json
transreader learn save -f - --dry-run
```

必填：`weakPoints` / `lesson` / `quizzes` 至少一项。

```json
{
  "kind": "diagnosis|lesson|quiz|review",
  "range": {"from": "2026-11-04", "to": "2026-12-04"},
  "model": "model-name",
  "summary": "一句话",
  "weakPoints": [
    {"tag": "clause_relative", "severity": 4, "confidence": 0.7,
     "note": "说明", "evidence": {"sentenceIds": [12], "writingIds": [3]}}
  ],
  "lesson": {"tag": "clause_relative", "title": "...", "body": "Markdown", "exampleIds": [12]},
  "quizzes": [
    {"tag": "clause_relative", "type": "choice", "prompt": "...",
     "options": ["A", "B"], "answer": "B", "explanation": "...",
     "sourceSentenceId": 12, "difficulty": 2}
  ]
}
```

`type`：`choice`、`fill`、`correct`、`translate`。`difficulty` 1–5，默认 2。一次最多 20 题。

返回：`sessionId`、`weakPointIds[]`、`lessonId`、`quizIds[]`。

## learn due

```bash
transreader learn due [--limit 10] [--tag clause_relative]
```

`data.quizzes[]`：`id`、`tag`、`label`、`type`、`prompt`、`options[]`、`difficulty`、`dueAt`、`sourceSentenceId`。

**不含答案和解析。**

## learn answer

```bash
transreader learn answer 21 --answer B
transreader learn answer 22 --answer "..." --correct false --feedback "时态应为过去完成时"
```

`choice` / `fill` 自动判分；`correct` / `translate` 必须由 Agent 给 `--correct`。

返回：`quizId`、`correct`、`answer`、`correctAnswer`、`explanation`、`feedback`、`streak`、`intervalDays`、`nextDue`。

## learn weak

```bash
transreader learn weak [--limit 20]
```

`weakPoints[]`：`id`、`tag`、`label`、`severity`、`confidence`、`status`、`note`、`evidence`、`attempts`、`accuracy`、`updatedAt`。

## learn list / export / delete

```bash
transreader learn list [--limit 20] [--kind review]
transreader learn export [--format md|json]
transreader learn delete --session 4
```

## version

```bash
transreader version
```

`data` 里有 `version`、`skillVersion`、`schema` 和 `capabilities[]`。skill 发布
manifest 的 `requires` 必须被 `capabilities` 覆盖，否则 `skill check` 会标为不兼容。

## doctor

```bash
transreader doctor
```

`data`：`version`、`configPath`、`configExists`、`provider`、`model`、`apiKeyPresent`、`dbPath`、`dbWritable`、`counts`、`cli`、`skill`、`warnings[]`。

## skill check / update / rollback / pin

```bash
transreader skill check [--channel stable|beta] [--allow-unsigned]
transreader skill update [--check] [--force] [--channel ...]
transreader skill rollback
transreader skill pin 1.4.0
transreader skill unpin
```

`check` 返回 `installedVersion`、`bundledVersion`、`latestVersion`、`requires`、
`missing`、`compatible`、`updateAvailable`、`pinned`。

`update` 只接受签名 manifest；先检查 `minAppVersion` 与 `requires`，再下载 zip、
校验每个文件哈希，成功后保留上一版供 `rollback`。`--force` 可越过 pin/兼容检查，
但不会被 Agent 自动使用。`update` 只更新全局 `~/.agents/skills`；项目安装用
`skill install --project` 重新安装。

## setup / skill

第一次安装从运行中的 App 里做：菜单栏「安装命令行工具与 Skill…」，或
设置 →「命令行与 Skill」→ 安装。入口已经存在时，也可以用：

```bash
transreader setup [--bin-dir ~/.local/bin] [--skill auto|none|all]
transreader skill install [--target auto|all|agents|claude-code|codex|cursor|...] [--project] [--copy] [--force]
transreader skill status
transreader skill uninstall [--force]
transreader skill print
```
