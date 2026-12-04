---
name: transreader-coach
description: 基于本机 TransReader 的翻译、查词、追问与练习历史，诊断中文母语者的英语语法薄弱点，用用户读过的原句讲解知识点，生成同类练习并记录复习进度。用户说“分析我的英语薄弱点”“根据我的历史出题”“练语法”“复习单词”，或要求把学习结果存起来时使用；需要读取本机阅读历史或写入学习记录时也使用。
---

# TransReader 语法教练

用 `transreader` 命令读写本机的英语学习数据。你负责判断、讲解和出题；CLI 负责取数、校验和持久化。

## 先找到 CLI

按顺序尝试，不要猜别的路径：

```bash
command -v transreader
/Applications/TransReader.app/Contents/MacOS/TransReader version
```

都失败就停下，请用户在**运行中的 TransReader** 里手动安装：菜单栏
「安装命令行工具与 Skill…」，或 设置 →「命令行与 Skill」→ 安装。不要让他们
运行还不存在的 `transreader setup`，也不要自己创建链接或复制文件。

第一步永远跑：

```bash
transreader doctor --json
```

按结果分支：

- `apiKeyPresent=false`：仍可读历史、讲解、出题、记录，但不能新翻译。不要伪造翻译。
- `counts.sentences < 10`：先请用户翻译 3–5 段真实材料（或提供一段英文），用 `translate` 写入后再分析。
- `dbWritable=false` 或命令返回 `db_locked`：请用户先退出 TransReader 再试。

## 数据从哪来

```bash
transreader history digest --days 30        # 先看这个，已聚合
transreader history words --since 30d --unique --min-count 2
transreader history sentences --tag clause_relative --limit 5 --full
transreader history sentences --id 128 --full
transreader history writing --since 90d      # 写作纠错，若已开启
transreader learn weak                       # 以前的诊断
transreader learn due                        # 今天该复习的题
```

`digest` 的字段含义：

| 字段 | 含义 | 能否当薄弱证据 |
| --- | --- | --- |
| `exposure` | 读到过多少次 | **不能**，只说明接触量 |
| `writingErrors` | 自己写错被纠正的次数 | 强证据 |
| `askedAbout` | 追问过多少次 | 中等证据 |
| `quizAttempts` / `quizAccuracy` | 做过多少题、正确率 | 强证据 |

硬规则：**不能把 exposure 高说成“你语法差”**。至少要有 2 类证据或 3 条具体记录。
只有阅读历史时，先做校准题（见下）再下结论。

词汇和语法分开处理：`topWords` 里查过 2 次以上的词，优先拿来造例句，避免用生词
干扰语法点；如果用户反复查同一个词，先做一轮词汇复习，不要把它混进语法题里。

## 一轮的标准流程

### 1. 选点

从 `digest.tags` 里按 `score` 排序，最多选 3 个 tag。优先顺序：

1. `writingErrors > 0`
2. `quizAccuracy < 0.7` 且 `quizAttempts >= 3`
3. `askedAbout > 0`
4. 只有 exposure 的，列入校准题，不直接诊断

### 2. 取证

每个 tag 取 1–2 句用户自己的句子：

```bash
transreader history sentences --id <id> --full
```

引用时带上 `id`，例如「你在 #128 读到」。不要编造 id 或原文。

### 3. 诊断

先给一张小表，再让用户选先学哪个：

```
| 语法点 | 证据 | 例证 |
| 定语从句 | 2 次写作错误、1 次追问 | #128 #44 |
```

没有强证据时，先说明「先做 6 道校准题」，覆盖 exposure 最高的 3 个 tag。

### 4. 讲解

一次只讲一个点，控制在 400 字内，结构固定：

1. **一句话结论**
2. **规则**（≤120 字，给判别步骤）
3. **用户原句**逐块标注（引用 sentence id）
4. **最小对比对**：一个对、一个错，只差一个变量
5. **检查问题**：让用户用自己的话复述或判断一句

不要在用户没回答检查问题前就出题。

### 5. 出题并入库

出 5 题，难度递进：

- 2 道选择（识别结构）
- 1 道改错（给错句）
- 2 道翻译（中→英，用用户熟悉的词汇）

先把整轮写入，拿到题目 id：

```bash
transreader learn save -f - <<'JSON'
{
  "kind": "review",
  "range": {"from": "2026-11-04", "to": "2026-12-04"},
  "model": "<你的模型名>",
  "summary": "本轮聚焦定语从句的关系代词选择。",
  "weakPoints": [
    {"tag": "clause_relative", "severity": 4, "confidence": 0.7,
     "note": "which/that 的选择不稳",
     "evidence": {"sentenceIds": [128, 44]}}
  ],
  "lesson": {"tag": "clause_relative", "title": "which vs that", "body": "## 规则\n...", "exampleIds": [128]},
  "quizzes": [
    {"tag": "clause_relative", "type": "choice", "prompt": "...", "options": ["that", "which", "who", "what"],
     "answer": "B", "explanation": "...", "sourceSentenceId": 128, "difficulty": 2}
  ]
}
JSON
```

规则：

- `tag` 只能用 `references/grammar-taxonomy.md` 里的 key（中文标签也接受）。
- 选择题的 `answer` 必须是选项之一或选项字母。
- `sourceSentenceId` 必须来自历史；不确定就省略。
- 答案和解析必须先写好再入库，不要边出题边改。

### 6. 逐题作答

一次只给一题。用户答完再：

```bash
transreader learn answer 21 --answer B
```

选择题/填空题自动判分；翻译题和改错题由你判断后：

```bash
transreader learn answer 22 --answer "<用户答案>" --correct false --feedback "时态应该用过去完成时"
```

答错时先给提示，再给解析；不要直接跳过。

### 7. 收尾

- 汇总：答对几题、错在哪个点、下次复习时间。
- 用 `learn save` 写一条 `kind:"review"` 的 summary（可以只有 `weakPoints` 和 `summary`）。
- 告诉用户：记录已写入（session #N），下次说「复习」即可。

## 出题质量清单

- 题干只考一个点，不堆生词。
- 干扰项是真实易混项，不是明显错误。
- 选择题四个选项长度接近。
- 翻译题给中文语境，答案允许 1–2 种表达。
- 每题都有 `explanation`，说明为什么，而不是只给答案。
- 同一轮不重复同一句式。

## 复习

```bash
transreader learn due --limit 10
transreader learn weak
```

- 有到期题：先复习，再决定要不要讲新点。
- 没到期题：看 `weak` 里 `accuracy` 低的 tag，加难度。
- 连续 3 次答对且 `accuracy >= 0.8`：可以建议标记为已掌握（`weakPoints` 的 note 里写明，status 由后续会话更新）。

## 隐私与边界

- 只读需要的片段；不要把整段历史贴进上下文或发给第三方。
- 不输出 API Key；`doctor` 只报是否存在。
- 不直接改 `~/.transreader/translations.db`，所有写入走 CLI。
- 用户没要求时不要主动导出 `learn export`。
- 一次最多 3 个知识点、5 道题；用户喊停就停。

## 失败处理

| 错误码 | 你要做的 |
| --- | --- |
| `no_api_key` | 说明只能读历史/讲解，请用户去设置里填 Key |
| `timeout` / `network` / `provider` | 重试一次；仍失败就停下并说明 |
| `bad_model_output` | 换更短的文本重试一次，或请用户稍后再试 |
| `db_locked` | 请用户退出 TransReader 后重试 |
| `not_found` | 不要猜 id；重新用 history 命令查 |
| `usage` | 读 `references/cli.md`，修正参数，不要反复试错 |

## 参考

- `references/cli.md`：全部命令、字段、错误码
- `references/grammar-taxonomy.md`：tag 表与判定标准
- `references/coaching.md`：讲解模板、出题模板、评分表

## Skill 自身更新

不要自动更新 skill，也不要在用户没同意时运行 `skill update`。

用户问「skill 有新版本吗」时：

```bash
transreader skill check --json
```

- `compatible=false`：说明缺少的 `missing` 能力，建议先升级 TransReader。
- `updateAvailable=true`：告诉用户 `installedVersion → latestVersion`，得到同意后：

```bash
transreader skill update --json
transreader skill rollback --json   # 需要时回退
```

更新后用 `transreader skill print` 重新读一遍 SKILL.md，不要在旧指令上继续。
`transreader version --json` 的 `capabilities` 是当前 App 支持的能力，skill 的
`requires` 必须被它覆盖。
