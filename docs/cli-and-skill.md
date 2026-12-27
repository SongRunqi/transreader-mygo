# TransReader CLI + 语法教练 Skill 方案

> **状态：0.2.0 已实现**。文件末尾的「需要拍板的选择」已按推荐落地：
> 同二进制 + `~/.local/bin` 链接、默认写历史、写作纠错默认关、结构化学习表、
> skill 装 `~/.agents/skills` 并自动链接已存在的 Agent、GUI 只加菜单入口。
>
> 目标：让 TransReader 在 GUI 之外成为一个可被脚本 / Agent 调用的本地英语学习工具：
> 翻译句子、查单词、读历史、写学习记录，全部输出稳定 JSON；并自带一个符合 Agent
> Skills 规范的 skill，安装后能引导 Agent 基于用户真实历史做诊断、讲解、出题、复习。

---

## 1. 范围

### 做

- 同一个可执行文件增加 CLI 子命令，不启动窗口、不进 Dock，stdout 只输出 JSON。
- `translate` / `word`：复用现有提示词、流式解析、有道查词、代理与 API Key 配置。
- `history`：按时间/条数/关键词读取历史句子、历史查词、统计，并提供给 Agent 用的聚合摘要 `digest`。
- `learn`：把诊断、讲解、练习、作答、复习结果写回 SQLite，形成可累积的学习档案。
- 自带 `transreader-coach` skill，`skill install` 安装到 `~/.agents/skills` 及各 Agent 目录。
- `doctor` / `setup`：自检、安装命令行入口、安装 skill。

### 不做（本期）

- 不在 GUI 里新增完整「学习」标签页（只加菜单入口和设置开关）。
- 不引入云端账号或同步；所有数据仍在 `~/.transreader/`。
- 不替代 Agent 做讲解和判卷；CLI 负责取数、校验、持久化、间隔复习调度。
- 不改变 Python 版共用表的语义，只新增表。

---

## 2. 现有可复用资产

| 现有能力 | 位置 | CLI 复用方式 |
| --- | --- | --- |
| 翻译 + 语法树 | `translate.go`、`prompt.go` | 抽 `translateCollect()`，收集流式 `Final` |
| 查词（有道→AI） | `word.go` | 直接调用 `lookupWord()` |
| 历史库 | `history.go` | 复用 `openHistory()`，新增查询与学习表 |
| 配置 / 代理 / Key | `config.go`、`llm.go` | 直接 `loadConfig()` + `newChatClient()` |
| 词库 | `vocab.go` | 增加 `vocab list/add/remove` |
| JSON 结构 | `Sentence`、`wordResult` | 作为 CLI 的 data 主体，保持字段名不变 |
| 历史里的追问 | `Explanation` | 作为「理解缺口」证据参与诊断 |
| 资源打包 | `//go:embed` | skill 文件 embed 进二进制 |

关键约束：`~/.transreader/translations.db` 与 Python 版共用，因此**只能新增表，不能改旧表**。

---

## 3. 总体架构

```
                    ┌──────────────────────────────┐
  terminal / agent ─┤ transreader <command> --json │
                    └──────────────┬───────────────┘
                                   │
                    ┌──────────────▼───────────────┐
                    │ cli.go  参数解析 / JSON 封装  │
                    └──────────────┬───────────────┘
              ┌────────────────────┼────────────────────┐
              ▼                    ▼                    ▼
      translate/word        history/digest         learn/skill
      (llm.go, word.go)     (history.go)           (learn_store.go)
              └────────────────────┼────────────────────┘
                                   ▼
                     ~/.transreader/{config.json, translations.db, vocab.canvas}
```

- **同一个二进制**：`main()` 先看 `os.Args[1]` 是否是已知子命令；是则走 headless CLI，
  否则原样进入现有 `mygo.App`。避免再发一个 20MB 的 CLI 二进制。
- **GUI 代码与 CLI 代码解耦**：把 `main()` 里的窗口/托盘/快捷键逻辑挪到 `runGUI()`，
  CLI 分支不调用 `mygo.App.Run()`、不注册 updater、不写 `app.log`。
- **stdout 纯净**：CLI 分支把 `log` 输出固定到 stderr；任何库的日志都不能进 stdout。

---

## 4. CLI 设计

### 4.1 命令总览

```
transreader doctor [--json]
transreader setup [--bin-dir ~/.local/bin] [--skill auto|none|all]

transreader translate [TEXT...] [-f FILE | -] [--mode analyze|translate]
                      [--engine ai|google|bing|deepl] [--no-save] [--source cli] [--compact] [--timeout 120]
transreader word WORD [--no-save] [--youdao-only|--ai-only]

transreader vocab list|add|remove [...]

transreader history sentences [--limit 20] [--since 7d] [--until ...]
                              [--app Safari] [--q TEXT] [--id N]
                              [--tag relative-clause] [--full] [--fields ...]
transreader history words [--limit 50] [--since 30d] [--unique] [--min-count 2] [--q TEXT]
transreader history writing [--limit 50] [--since 30d]
transreader history digest [--days 30]
transreader history search TEXT

transreader learn save [-f FILE | -] [--dry-run]
transreader learn due [--limit 10] [--tag ...]
transreader learn answer QUIZ_ID --answer B [--correct true|false] [--feedback TEXT]
transreader learn weak [--limit 20]
transreader learn list [--kind ...] [--since 90d]
transreader learn export [--format md|json]

transreader skill install [--target auto|all|agents|claude-code|codex|cursor|...]
                          [--project] [--copy] [--force]
transreader skill status
transreader skill uninstall [--force]
transreader skill print

transreader version
```

常用示例：

```bash
transreader translate "The study shows that attention mechanisms have become essential."
pbpaste | transreader translate - --compact
transreader translate -f chapter.md --mode translate

transreader word ubiquitous
transreader history words --since 30d --unique --min-count 2
transreader history digest --days 30

transreader skill install --target auto
transreader doctor
```

### 4.2 统一输出契约

所有命令默认 JSON（`--json` 作为显式同义词保留），人类可读格式用 `--format text|md`。

成功：

```json
{
  "schema": "transreader.cli/1",
  "ok": true,
  "command": "translate",
  "data": { },
  "warnings": []
}
```

失败：

```json
{
  "schema": "transreader.cli/1",
  "ok": false,
  "command": "translate",
  "error": {
    "code": "no_api_key",
    "message": "未配置 DeepSeek 的 API Key",
    "hint": "在 TransReader 设置里填写，或改 ~/.transreader/config.json"
  }
}
```

- stdout 只有这一份 JSON；进度、调试、警告走 stderr。
- `--pretty` 缩进；默认紧凑，方便管道。
- 中文字符不转义（`json.Encoder.SetEscapeHTML(false)`）。
- 退出码：`0` 成功；`1` 运行时错误；`2` 参数错误；`3` 配置/鉴权；`4` 网络/服务商；
  `5` 未找到；`6` 数据损坏或写库失败；`7` skill 已存在且未 `--force`。

### 4.3 `translate`

`data`：

```json
{
  "id": 128,
  "at": "2026-12-04T16:20:31+08:00",
  "source": "cli",
  "provider": "deepseek",
  "model": "deepseek-chat",
  "elapsedMs": 2210,
  "sentences": [
    {
      "en": "The study shows that attention mechanisms have become essential.",
      "zh": "该研究表明，注意力机制已成为关键。",
      "structure": "主谓宾（宾语从句）",
      "tense": "一般现在时 / 现在完成时",
      "tip": "that 引导宾语从句；have become 是现在完成时。",
      "analysis": { "chunks": [ ] },
      "explanations": []
    }
  ]
}
```

- 默认**写入历史**（`source="cli"`），这样 Agent 的诊断有数据可读；`--no-save` 关闭。
- `--compact` 去掉 `analysis.chunks`，长文/批量时显著省 token。
- `--mode` 默认 `analyze`：译文加语法分析，不跟随应用「翻译模式」里的选择。`translate` 只翻译，不请求语法分析，`sentences[]` 里没有 `analysis`，`structure`/`tense`/`tip` 为空；用翻译引擎时也不再调用 AI 服务商。旧值 `read` 等同 `analyze`。`data.mode` 是实际使用的模式。
- `--engine` 覆盖当前模式的翻译方式（配置里 `translate_engine` 是「翻译 + 解析」用的，`translate_only_engine` 是「仅翻译」用的）。`google` / `bing` 用谷歌、必应的免费接口逐句翻译，不需要 Key（不是官方 API，用得太频繁可能被暂时限制）；`deepl` 时由 DeepL 逐句翻译（`deepl_api_keys` 按顺序使用，额度用完自动换下一个）。用翻译引擎时 AI 服务商只做语法分析；`data.engine` 是实际使用的引擎，DeepL 时 `data.deepl` 列出每个 Key 的用量（`key` 只含末四位，`used`/`limit`/`remaining`，Pro 不限额时 `unlimited: true`）。AI 服务商没配置时只返回译文并在 `warnings` 里说明；语法分析失败时译文照常返回，原因写进 `warnings`。
- 输入优先级：位置参数 > `-f` > stdin（`-`）；多段用空格连接。
- 模型输出非法 JSON 时返回 `bad_model_output`，`message` 带前 200 字原文，便于 Agent 重试。

### 4.4 `word`

`data` 基本就是现有 `wordResult`，补 `id`、`at`：

```json
{
  "id": 88,
  "at": "2026-12-04T16:21:02+08:00",
  "word": "ubiquitous",
  "phonetic": "/juːˈbɪkwɪtəs/",
  "audio": "https://...",
  "meanings": [
    { "pos": "adj", "zh": "无处不在的", "senses": [{ "definition": "...", "examples": [] }] }
  ],
  "examples": [],
  "synonyms": [],
  "rel_words": [],
  "source": "youdao"
}
```

- 默认写 `word_lookups`；`--no-save` 关闭。
- 输入是词组或句子时，`word` 返回 `not_a_word`，提示改用 `translate`（复用 `wordRe`）。

### 4.5 `history sentences`

默认字段（**不含** `chunks`，控制体积）：

```json
{
  "total": 540,
  "returned": 20,
  "sentences": [
    {
      "id": 128,
      "sentenceIndex": 0,
      "at": "2026-12-04T16:20:31+08:00",
      "sourceApp": "Safari",
      "sourceUrl": "https://...",
      "en": "The study shows ...",
      "zh": "该研究表明……",
      "structure": "主谓宾（宾语从句）",
      "tense": "一般现在时 / 现在完成时",
      "tip": "...",
      "explanations": []
    }
  ]
}
```

- `--full` 带上 `analysis`；`--fields` 可精确裁剪（`id,at,en,zh,structure,tense,tip`）。
- `--tag` 用第 6 节的语法标签过滤（读取时解析，见 6.2）。
- `--id` 取单条完整记录（含所有句子），供讲解时引用原文。
- `total` 是满足条件的总数，`returned` 是本次返回数，Agent 可据此决定是否继续翻页。

### 4.6 `history words`

默认按词去重（`--unique` 为默认行为，`--all` 保留每次查询）：

```json
{
  "total": 63,
  "words": [
    {
      "word": "ubiquitous",
      "count": 3,
      "firstSeen": "2026-11-02",
      "lastSeen": "2026-12-01",
      "phonetic": "/juːˈbɪkwɪtəs/",
      "meanings": [{ "pos": "adj", "zh": "无处不在的" }],
      "lookupIds": [12, 45, 88]
    }
  ]
}
```

- `--min-count` 只保留多次查过的词（更可能是真难点）。
- 词库是另一条线：`vocab list` 读 `vocab.canvas`，返回 `word/zh/pos/meaning/context/addedAt`。

### 4.7 `history digest`（Agent 的主入口）

一次调用给出 30 天画像，避免 Agent 自己拉几百条记录：

```json
{
  "range": { "from": "2026-11-04", "to": "2026-12-04", "days": 30 },
  "totals": {
    "translations": 120,
    "sentences": 540,
    "wordLookups": 88,
    "uniqueWords": 63,
    "explanations": 7,
    "writingReviews": 12,
    "studySessions": 3
  },
  "tags": [
    {
      "tag": "clause_relative",
      "label": "定语从句",
      "exposure": 37,
      "askedAbout": 4,
      "writingErrors": 2,
      "quizAttempts": 6,
      "quizAccuracy": 0.5,
      "sentenceIds": [12, 44, 91],
      "example": "The study shows that attention mechanisms, which were ..."
    }
  ],
  "tenses": [{ "tag": "tense_present_perfect", "label": "现在完成时", "exposure": 21 }],
  "topWords": [
    { "word": "ubiquitous", "count": 3, "meaning": "无处不在的", "lastSeen": "2026-12-01" }
  ],
  "recentQuestions": [
    { "sentenceId": 44, "selected": "which were first proposed", "question": "这里为什么用 which？", "at": "2026-11-28" }
  ],
  "writingErrors": [
    { "type": "主谓一致", "count": 4, "examples": ["The list of items are ..."] }
  ],
  "previousSessions": [
    { "id": 3, "at": "2026-11-30", "summary": "定语从句 which/that", "tags": ["clause_relative"] }
  ]
}
```

注意字段语义：`exposure` 只是「读到过」，**不等于薄弱**。诊断必须结合
`writingErrors` / `askedAbout` / `quizAccuracy`，没有这些证据时先做校准测验（见 7.4）。

### 4.8 `learn save`

一次写入一轮学习（诊断 + 讲解 + 练习），事务提交：

```json
{
  "kind": "review",
  "range": { "from": "2026-11-04", "to": "2026-12-04" },
  "model": "claude-sonnet-4-5",
  "summary": "本轮聚焦定语从句的关系代词选择。",
  "weakPoints": [
    {
      "tag": "clause_relative",
      "severity": 4,
      "confidence": 0.72,
      "note": "which/that 的选择与非限制性从句的逗号不稳",
      "evidence": { "sentenceIds": [12, 44, 91], "questionIds": [], "writingIds": [3, 8] }
    }
  ],
  "lesson": {
    "tag": "clause_relative",
    "title": "which vs that：先看从句是否限制",
    "body": "## 规则\n...",
    "exampleIds": [12, 44]
  },
  "quizzes": [
    {
      "tag": "clause_relative",
      "type": "choice",
      "prompt": "选出正确的一项：The report, ___ was published ...",
      "options": ["that", "which", "who", "what"],
      "answer": "B",
      "explanation": "逗号后的非限制性定语从句不能用 that。",
      "sourceSentenceId": 12,
      "difficulty": 2
    }
  ]
}
```

返回：

```json
{
  "sessionId": 4,
  "weakPointIds": [7],
  "lessonId": 3,
  "quizIds": [21, 22, 23, 24, 25]
}
```

校验：`tag` 必须在词表内；`type=choice` 时 `answer` 必须是选项之一；`exampleIds` /
`sourceSentenceId` 必须存在于 `translations`；`severity` 1–5；单次最多 20 题。
`--dry-run` 只校验不落库。

### 4.9 `learn due` / `learn answer`

`due` **不返回答案**，避免 Agent 提前泄题：

```json
{
  "quizzes": [
    {
      "id": 21,
      "tag": "clause_relative",
      "label": "定语从句",
      "type": "choice",
      "prompt": "...",
      "options": ["that", "which", "who", "what"],
      "difficulty": 2,
      "dueAt": "2026-12-04"
    }
  ]
}
```

作答后由 CLI 判分并更新 SRS：

```bash
transreader learn answer 21 --answer B
```

```json
{
  "quizId": 21,
  "correct": true,
  "correctAnswer": "B",
  "explanation": "逗号后的非限制性定语从句不能用 that。",
  "streak": 2,
  "intervalDays": 7,
  "nextDue": "2026-12-11"
}
```

- `choice/fill` 默认自动判分（大小写、首尾空白归一）。
- `translate/correct` 由 Agent 判断后传 `--correct true|false --feedback "..."`。
- 每次作答写 `quiz_attempts`，并更新 `quizzes` 的 `interval_days/ease/streak/lapses/due_at`。

SRS 规则（简单、可解释）：

```
新题: interval = 1
答对: interval = clamp(round(max(1, interval) * ease), 1, 120); ease = min(3.0, ease + 0.1)
答错: interval = 1; ease = max(1.3, ease - 0.2); lapses += 1
nextDue = now + interval 天
```

### 4.10 `doctor`

```json
{
  "version": "0.2.0",
  "configPath": "/Users/x/.transreader/config.json",
  "configExists": true,
  "provider": "deepseek",
  "model": "deepseek-chat",
  "apiKeyPresent": true,
  "dbPath": "/Users/x/.transreader/translations.db",
  "dbWritable": true,
  "counts": {
    "translations": 120,
    "sentences": 540,
    "wordLookups": 88,
    "studySessions": 3,
    "quizzes": 45
  },
  "cli": { "inPath": true, "executable": "/Users/x/.local/bin/transreader" },
  "skill": {
    "installed": true,
    "version": "1.0.0",
    "paths": ["/Users/x/.agents/skills/transreader-coach"]
  },
  "warnings": ["写作纠错记录未开启，语法诊断会少一类证据"]
}
```

Agent 每次会话第一步跑它，决定能做什么（没 Key 仍可读历史、讲解、出题、记录；
只是不能新翻译）。

---

## 5. 数据层

### 5.1 新增表（只加不改）

```sql
PRAGMA busy_timeout = 5000;

CREATE TABLE IF NOT EXISTS study_sessions (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  created_at REAL NOT NULL,
  kind TEXT NOT NULL,                    -- diagnosis | lesson | quiz | review
  range_from TEXT DEFAULT '',
  range_to TEXT DEFAULT '',
  summary TEXT DEFAULT '',
  model TEXT DEFAULT '',
  payload TEXT NOT NULL,                 -- 原始 bundle，便于回溯与重放
  schema_version INTEGER NOT NULL DEFAULT 1
);

CREATE TABLE IF NOT EXISTS weak_points (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  session_id INTEGER REFERENCES study_sessions(id) ON DELETE SET NULL,
  tag TEXT NOT NULL,
  label TEXT NOT NULL DEFAULT '',
  severity INTEGER NOT NULL DEFAULT 3,   -- 1..5
  confidence REAL NOT NULL DEFAULT 0.5,
  status TEXT NOT NULL DEFAULT 'active', -- active | improving | mastered
  note TEXT DEFAULT '',
  evidence TEXT NOT NULL DEFAULT '{}',   -- {"sentenceIds":[],"questionIds":[],"writingIds":[]}
  created_at REAL NOT NULL,
  updated_at REAL NOT NULL
);

CREATE TABLE IF NOT EXISTS lessons (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  session_id INTEGER REFERENCES study_sessions(id) ON DELETE SET NULL,
  weak_point_id INTEGER REFERENCES weak_points(id) ON DELETE SET NULL,
  tag TEXT NOT NULL,
  title TEXT NOT NULL,
  body TEXT NOT NULL,                    -- Markdown
  example_ids TEXT NOT NULL DEFAULT '[]',
  created_at REAL NOT NULL
);

CREATE TABLE IF NOT EXISTS quizzes (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  session_id INTEGER REFERENCES study_sessions(id) ON DELETE SET NULL,
  lesson_id INTEGER REFERENCES lessons(id) ON DELETE SET NULL,
  weak_point_id INTEGER REFERENCES weak_points(id) ON DELETE SET NULL,
  tag TEXT NOT NULL,
  type TEXT NOT NULL,                    -- choice | fill | correct | translate
  prompt TEXT NOT NULL,
  options TEXT NOT NULL DEFAULT '[]',
  answer TEXT NOT NULL,
  explanation TEXT NOT NULL DEFAULT '',
  source_sentence_id INTEGER,            -- translations.id，可空
  difficulty INTEGER NOT NULL DEFAULT 2,
  due_at REAL NOT NULL,
  interval_days INTEGER NOT NULL DEFAULT 0,
  ease REAL NOT NULL DEFAULT 2.5,
  streak INTEGER NOT NULL DEFAULT 0,
  lapses INTEGER NOT NULL DEFAULT 0,
  created_at REAL NOT NULL
);

CREATE TABLE IF NOT EXISTS quiz_attempts (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  quiz_id INTEGER NOT NULL REFERENCES quizzes(id) ON DELETE CASCADE,
  answer TEXT NOT NULL,
  correct INTEGER NOT NULL,
  feedback TEXT NOT NULL DEFAULT '',
  created_at REAL NOT NULL
);

CREATE TABLE IF NOT EXISTS writing_reviews (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  timestamp REAL NOT NULL,
  original TEXT NOT NULL,
  corrected TEXT NOT NULL,
  notes TEXT NOT NULL,                   -- JSON: [{type,from,to,reason}]
  source_app TEXT DEFAULT '',
  created_at TEXT DEFAULT (datetime('now','localtime'))
);

CREATE TABLE IF NOT EXISTS meta (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_weak_points_tag ON weak_points(tag);
CREATE INDEX IF NOT EXISTS idx_quizzes_due ON quizzes(due_at);
CREATE INDEX IF NOT EXISTS idx_quiz_attempts_quiz ON quiz_attempts(quiz_id);
CREATE INDEX IF NOT EXISTS idx_study_sessions_created ON study_sessions(created_at);
```

- `meta` 存 `schema_version`、`taxonomy_version`、`skill_version`，不依赖 `PRAGMA user_version`
  （避免和 Python 版潜在用途冲突）。
- 迁移用「启动时 `CREATE TABLE IF NOT EXISTS` + `meta.schema_version`」，只有加列时才写
  `ALTER TABLE`（SQLite 支持 `ADD COLUMN`）。
- 所有写入用 `BEGIN IMMEDIATE`，避免 App 正在跑时与 CLI 竞争。

### 5.2 并发

App 长时间持有数据库连接，CLI 仍可读写：

- 现有 WAL 已开启；补 `PRAGMA busy_timeout=5000`。
- CLI 每次命令结束即关闭 DB；学习写入是毫秒级小事务。
- App 的 `history` 结构体已经是 `sync.Mutex` + 单连接，无需大改。
- 写库失败返回 `db_locked`，skill 指引 Agent 提示用户「关掉应用后重试」而不是静默重试。

### 5.3 与 App 的联动

- CLI 翻译/查词直接进现有 `translations` / `word_lookups`，下次 App 刷新「阅读/统计」就能看到。
- `learn` 数据本期只在 CLI/skill 里用；App 后续可加「学习」标签页直接读这些表。
- 写作辅助的纠错结果（`promptGrammarFix` 已返回「修改类型」chunk）在 P5 接入
  `writing_reviews`，这是**产出型错误**，比阅读历史更能说明语法薄弱点。

---

## 6. 语法标签体系与 digest 算法

### 6.1 固定词表（示例）

| tag | 中文 | 主要识别词 |
| --- | --- | --- |
| `clause_relative` | 定语从句 | 定语从句、which、that、who、whom、whose |
| `clause_adverbial` | 状语从句 | 状语从句、because、although、while、if、when |
| `clause_nominal` | 名词性从句 | 宾语从句、主语从句、表语从句、同位语从句 |
| `nonfinite_infinitive` | 不定式 | 不定式、to do |
| `nonfinite_participle` | 分词 | 现在分词、过去分词、分词短语 |
| `nonfinite_gerund` | 动名词 | 动名词、doing |
| `absolute_construction` | 独立主格 | 独立主格 |
| `passive_voice` | 被动语态 | 被动、be done、was/were + 过去分词 |
| `tense_present_perfect` | 现在完成时 | 现在完成时、have/has done |
| `tense_past_perfect` | 过去完成时 | 过去完成时、had done |
| `tense_progressive` | 进行时 | 现在进行时、过去进行时 |
| `subject_verb_agreement` | 主谓一致 | 主谓一致 |
| `articles` | 冠词 | 冠词、a/an/the |
| `prepositions` | 介词 | 介词、固定搭配 |
| `modal_verbs` | 情态动词 | 情态动词、can/may/must |
| `subjunctive` | 虚拟语气 | 虚拟语气 |
| `inversion` | 倒装 | 倒装 |
| `comparison` | 比较结构 | 比较级、than、as...as |
| `parallelism` | 平行结构 | 并列、平行 |
| `word_order` | 语序 | 语序、词序 |

词表放 `grammar_tags.go`，同时被 `digest`、`learn save` 校验、skill 文档引用。
改词表时递增 `meta.taxonomy_version`。

### 6.2 从历史句子抽标签

对每条 `Sentence`：

1. 直接读 `structure`、`tense`、`tip` 里的中文关键词；
2. 递归遍历 `analysis.chunks[].role`（「定语从句」「引导词」「谓语」等）；
3. 用英文正则兜底：`\bwhich\b`、`\bhave/has + \w+ed\b`、`\b(was|were|is|are) + \w+ed\b` 等；
4. 追问（`explanations[].selected/question/answer`）单独计 `askedAbout`，权重低于作答错误；
5. 写作纠错（`writing_reviews.notes[].type`）映射到 tag，单独计 `writingErrors`。

`digest` 在读取时计算：几万句规模仍在 100ms 内。后续量大再加 `sentence_tags` 缓存表，
用 `taxonomy_version` 判断是否重建。

### 6.3 证据与结论的边界

- `exposure` 高 = 经常读到复杂结构，**不能直接判为薄弱**。
- `writingErrors` = 自己写错，强证据。
- `askedAbout` = 读不懂而追问，中等证据。
- `quizAccuracy` = 验证过的掌握度，强证据。
- 三类强证据都没有时，Agent 先出 5–8 道**校准题**（覆盖 exposure 最高的 3 个 tag），
  作答后再下结论。

这条要写进 SKILL.md 的硬规则，否则 Agent 很容易把「读得多」误判成「不会」。

---

## 7. Skill 设计

### 7.1 目录（源文件放仓库，构建时 embed）

```
resources/skills/transreader-coach/
├── SKILL.md
├── VERSION                      # 1.0.0，doctor 用它比对
├── references/
│   ├── cli.md                   # 全部命令、JSON schema、错误码
│   ├── grammar-taxonomy.md      # tag 表、判定标准、例句
│   └── coaching.md              # 讲解模板、出题模板、评分标准
└── agents/
    └── openai.yaml              # 与仓库现有 skill 约定一致
```

`agents/openai.yaml`：

```yaml
interface:
  display_name: "TransReader 语法教练"
  short_description: "根据你的翻译与查词历史找语法薄弱点，讲解并出同类练习"
```

### 7.2 frontmatter

```yaml
---
name: transreader-coach
description: >
  基于本机 TransReader 的翻译、查词、追问与练习历史，诊断中文母语者的英语语法
  薄弱点，用用户自己的句子讲解知识点，生成同类练习并记录复习进度。用户说
  “分析我的英语薄弱点”“根据我的历史出题”“练语法”“复习生词”时使用；需要
  读取本机历史或写入学习记录时也使用。
---
```

描述要具体到触发场景，避免用户只是问一个普通语法问题时误触发。

### 7.3 SKILL.md 主体大纲

```markdown
# TransReader 语法教练

## 这个 skill 能做什么
- 读本机历史：句子、单词、追问、写作纠错、以往练习
- 诊断 → 讲解 → 出题 → 判分 → 写回 → 安排复习

## 先决条件
1. 找 CLI：`command -v transreader`
   找不到就试 `/Applications/TransReader.app/Contents/MacOS/TransReader`
   再找不到，让用户运行 `transreader setup`，不要自己猜路径。
2. 跑 `transreader doctor --json`，按结果决定：
   - `apiKeyPresent=false`：仍可读历史/讲解/出题/记录，但不能新翻译
   - `counts.sentences < 10`：先请用户翻译 3–5 段真实材料，或直接给一段文本

## 工作流（每轮最多 6 次 CLI 调用）
1. 取画像：`history digest --days 30 --json`
2. 选点：按证据强度排序，最多 3 个 tag
3. 取证：`history sentences --id ... --full`，每个 tag 1–2 句
4. 诊断：输出证据表，让用户选先学哪个
5. 讲解：规则 → 用户原句标注 → 对比错例 → 1 个检查问题
6. 出题：5 题（2 选择 + 1 改错 + 2 翻译），先 `learn save` 拿 ID
7. 作答：一题一题给，用户答完才 `learn answer`
8. 收尾：`learn save` 写 summary；告诉用户下次 `learn due`

## 证据规则
- 不把 exposure 当薄弱；至少 2 类证据或 3 条记录
- 没有产出型证据时先做校准题
- 引用历史必须带真实 id；不许编造句子和 id
- 用户没要求时不要展示整段历史

## 讲解模板
- 一句话结论
- 规则（≤120 字）
- 用户原句逐块标注（引用 sentence id）
- 一个最小对比对（对/错）
- 一个检查问题

## 出题规则
- 先确认答案再入库；选择题 answer 必须是选项之一
- 难度递进：识别 → 选择 → 改错 → 翻译
- 不用用户没读过的生词堆题
- 作答前不展示答案和解析

## 写回
用 `learn save -f -`，不要自己拼 SQL。
结束时报告 sessionId、题数、下次复习时间。

## 不要做
- 不要修改 ~/.transreader 下的数据库文件
- 不要把 API Key 或整段历史发到外部
- 不要一次讲超过 3 个知识点
- 不要在用户答错后直接跳答案，先给提示
```

### 7.4 Agent 的完整回合

**第一次使用（无学习记录）**

1. `doctor` → `digest`，发现只有阅读历史。
2. 说明「阅读历史只能说明你接触过什么，先做 6 道校准题」。
3. 从 exposure 最高的 3 个 tag 出题，`learn save --kind diagnosis`。
4. 用户作答 → `learn answer` → `digest` 刷新 → `learn save` 写诊断。
5. 选最弱的一个 tag 讲解，再出 5 题。

**日常复习**

1. `learn due` 有题 → 直接复习，答完写回。
2. 没题 → `learn weak` 看 status，挑 `improving` 的 tag 加难度。
3. 每周一次 `digest` 复盘，输出「进步 / 仍弱 / 已掌握」。

### 7.5 安装位置

规范目录（与 `npx skills` / vercel-labs skills 一致）：

| 目标 | 全局路径 |
| --- | --- |
| 通用（canonical） | `~/.agents/skills/transreader-coach/` |
| Claude Code | `~/.claude/skills/transreader-coach/` |
| Codex | `~/.codex/skills/transreader-coach/` |
| Cursor | `~/.cursor/skills/transreader-coach/` |
| Gemini CLI | `~/.gemini/skills/transreader-coach/` |
| OpenCode | `~/.config/opencode/skills/transreader-coach/` |
| Windsurf | `~/.codeium/windsurf/skills/transreader-coach/` |

- 默认 `--target auto`：写 `~/.agents/skills/...`，再对**已存在**的 Agent 目录建符号链接
  （`--copy` 改为复制，兼容不跟随链接的客户端）。
- `--project`：写到项目的 `.agents/skills`（Codex 约定）和 `.claude/skills`。
- `--force` 覆盖；不加时若已存在且版本不同，返回 `skill_exists` 并提示升级命令。
- `skill uninstall` 只在文件哈希与安装清单一致时删除，避免误删用户改过的内容。
- 安装清单写到 `~/.agents/skills/transreader-coach/.transreader-manifest.json`，
  含版本、每个文件的 sha256、安装时间。

### 7.6 为什么 skill 不直接调 HTTP 接口

App 已有 `127.0.0.1:15487/api/translate`，但：

- 端口可配置、App 可能没启动；
- 接口是异步的，只返回 `{"ok":true}`，拿不到结果；
- CLI 能直接读写历史与学习表，语义更完整。

因此 skill 只依赖 CLI。HTTP 接口保持现状，作为 PopClip 兼容层。

---

## 8. 打包与分发

1. **嵌入 skill**：`//go:embed all:resources/skills/transreader-coach`，二进制增加约 100KB。
2. **命令行入口**：第一次从运行中的 App 手动安装（菜单栏「安装命令行工具与
   Skill…」或设置页按钮）；`transreader setup` 是入口已存在后的重装/修复方式。
   它在 `~/.local/bin/transreader` 建符号链接，
   指向当前可执行文件（`os.Executable()` + `EvalSymlinks`）。
   - 不默认写 `/usr/local/bin`，避免 sudo。
   - PATH 里没有 `~/.local/bin` 时打印需要追加的 export 行。
   - 升级 App 后符号链接仍指向同一 bundle 路径，无需重装。
3. **不要手改 `build/.../install.sh`**：它由 `mygo build` 生成，重新构建会被覆盖。
   安装逻辑放在 `transreader setup` 与 GUI 菜单项里。
4. **GUI 菜单**：托盘菜单加「安装命令行工具与 Skill…」，执行同一套安装逻辑并显示结果。
5. **设置页**（P5）：显示 CLI 状态、skill 版本、重新安装按钮、写作纠错记录开关。
6. **README**：新增「命令行与 Agent Skill」一节，给出 5 行上手示例。

跨平台：路径用 `os.UserHomeDir` + `filepath`；Windows 下 `~/.agents/skills` 用
`%USERPROFILE%\.agents\skills`，符号链接失败时自动退回复制。

---

## 9. 安全与隐私

- 历史里可能有工作文档、私人邮件：CLI 只读本机；skill 明确要求「只取需要的片段」，
  不整库外发。
- `doctor` 只报告 `apiKeyPresent: true/false`，绝不输出 Key。
- `translate` / `word` 的数据会发给用户配置的模型服务商，这与 GUI 行为一致；
  skill 首次使用时应告知一次。
- `learn save` 的 `payload` 可能含用户原文；提供 `learn delete --session ID` 与
  `learn export` 便于用户清理/带走。
- 写作纠错入库默认关闭（`writing_review_enabled=false`），在设置里明确说明用途。

---

## 10. 测试与验收

### 单元 / 集成

- `cli_test.go`：参数解析、stdout 纯净、退出码、统一 envelope。
- `translate_test.go`：用 `httptest` 假 SSE 服务，验证 `sentences` 完整、`--no-save` 不写库、
  非法 JSON 的错误码。
- `digest_test.go`：标签抽取（中英文、chunk role、tip）、去重、时间窗口。
- `learn_store_test.go`：bundle 校验、事务回滚、SRS 推进、答错重置、due 不泄答案。
- `skill_test.go`：临时 HOME 下安装到各路径、符号链接、`--force`、哈希校验、卸载安全。
- 并发测试：App 连接持有 + CLI 写入，`busy_timeout` 生效。
- `go test ./...`、`go tool mygo vet .`、`CGO_ENABLED=0 go test ./...`。

### 手工验收

```bash
# 1. 无 GUI、无 Dock
transreader translate "The study shows that ..." | jq -r '.data.sentences[0].zh'

# 2. 历史可读
transreader history words --since 30d --unique | jq '.data.total'
transreader history digest --days 30 | jq '.data.tags[0]'

# 3. skill 安装
HOME=$(mktemp -d) transreader skill install --target all
find "$HOME/.agents/skills/transreader-coach" -type f

# 4. 学习闭环
transreader learn save -f /tmp/session.json
transreader learn due
transreader learn answer 1 --answer B
transreader learn weak
```

验收标准：

- [ ] CLI 启动不创建窗口、不注册全局快捷键、不写 app.log。
- [ ] 所有命令 stdout 是合法 JSON，stderr 才有人类日志。
- [ ] 翻译/查词默认进历史，`--no-save` 可关。
- [ ] `digest` 能把「接触量」和「错误证据」分开。
- [ ] `learn save` 一次事务写入诊断、讲解、练习题；非法输入整体回滚。
- [ ] `learn due` 不含答案，`learn answer` 返回解析与下次复习时间。
- [ ] skill 安装到规范目录，`doctor` 能识别版本不一致。
- [ ] App 与 CLI 同时读写不报 `database is locked`。

---

## 11. 实施拆分

| 阶段 | 内容 | 预估 |
| --- | --- | --- |
| P0 | `main` 拆 `runGUI`/`runCLI`；envelope、退出码、`doctor`、`version` | 0.5–1 天 |
| P1 | `translate`、`word`、`vocab`；历史写入与 `--no-save` | 1.5–2 天 |
| P2 | `history sentences/words/search/digest` + 标签词表 | 2 天 |
| P3 | 学习表、`learn save/due/answer/weak/list`、SRS | 2 天 |
| P4 | skill 内容、embed、`skill install/status/uninstall`、`setup` | 1.5–2 天 |
| P5 | GUI 菜单/设置开关、`writing_reviews` 接入、文档、测试补齐 | 2 天 |

合计约 9–11 人日。P0–P2 完成即可先给 Agent 用「只读 + 翻译」，P3 之后闭环。

---

## 12. 主要风险与对策

| 风险 | 对策 |
| --- | --- |
| CLI 分支意外初始化 GUI / 写日志 | 先分派再 `setupLogging`；CLI 里 `log.SetOutput(os.Stderr)`；加测试断言无窗口 |
| stdout 被库日志污染 | 所有命令走 `writeJSON`；子进程/库日志重定向；e2e 用 `jq` 校验 |
| App 持锁导致 CLI 写失败 | WAL + `busy_timeout=5000`；短事务；返回可读的 `db_locked` |
| 阅读历史被误判为薄弱 | digest 区分 exposure / errors / accuracy；无强证据先校准 |
| Agent 泄题 | `learn due` 不返回 answer；答案只在 `answer` 后返回 |
| 题库质量差 | `learn save` 校验选项与答案；skill 要求先写解析；难度递进 |
| token 爆炸 | `digest` 预聚合；列表默认不含 chunks；`--fields` / `--limit` |
| skill 被误触发 | description 限定「基于历史/练习/复习」场景；不覆盖普适语法问答 |
| 升级覆盖 skill | skill 版本独立；`doctor` 比对；`setup` 可重装 |
| 用户隐私 | 本地库、Key 不落 JSON、写作记录默认关、提供导出/删除 |

---

## 13. 需要拍板的选择

1. **CLI 入口**：同二进制子命令 + `~/.local/bin` 符号链接（推荐），还是单独发 CLI 二进制？
2. **默认写历史**：`translate`/`word` 默认入库（推荐，Agent 才有数据），还是默认不入库？
3. **写作纠错入库**：默认关、设置里开（推荐），还是默认开？
4. **学习数据形态**：结构化表 + 原始 payload（推荐），还是只存一条 JSON 日志？
5. **skill 安装范围**：只装 `~/.agents/skills` + 自动检测已有 Agent（推荐），还是默认全装？
6. **GUI 本期范围**：只加菜单项（推荐），还是同时做「学习」标签页？

---

## 14. Skill 独立版本与独立更新

> **实现状态（0.2.0）**：同仓库 `skill-v*` tag、`skill-latest` 分支、签名 manifest、
> `skill check/update/rollback/pin`、capability gate 已落地。离线 `--file`、按版本
> 指定下载、独立签名密钥尚未实现（默认复用 App 更新密钥，可在
> `mygo.json` 的 `skillUpdates.publicKey` 覆盖）。

### 14.1 能做到，但要把「版本独立」和「兼容性」分开

- **发布节奏独立**：skill 的 `1.x` 不必跟 App 的 `0.2.x` 一起发版；改一段讲解、
  加一类题，只发 skill。
- **运行兼容仍要声明**：skill 调用的是 CLI，CLI 的 JSON 契约由 App 提供。skill 必须
  声明自己需要的最低 App 版本 / CLI capability；否则「独立更新」会把旧 App 上的
  skill 更新成跑不动的版本。

建议三条版本线：

| 版本线 | 例子 | 谁决定 |
| --- | --- | --- |
| App 版本 | `0.2.0` | App 发版 |
| CLI schema / capability | `transreader.cli/1`、`learn.save/v1` | CLI 变更 |
| Skill 版本 | `1.4.0` | skill 发版 |

### 14.2 推荐架构：内置兜底 + 独立发布 + 手动更新

1. **内置兜底**：App 继续 `go:embed` 一份 skill，只用于首次安装、离线、或更新失败。
   它标记为 `source: bundled`，不是唯一来源。
2. **独立发布**：skill 有自己的 release（见 14.3），产物是 zip + manifest + 签名。
3. **手动更新**：`transreader skill update` 或设置页/菜单「检查 Skill 更新…」。
   不自动后台更新，符合当前「手动安装」的原则。
4. **本地备份**：当前版本仍在 `~/.agents/skills/transreader-coach`，更新前把旧版
   复制到 `~/.transreader/skill-backups/transreader-coach/<version>-<时间>`；新版本
   先解压到临时目录，验签验哈希后两次 rename 切换，失败恢复旧版。`skill rollback`
   把备份换回来。
5. **App 升级不覆盖新 skill**：`skill install --force` 默认拒绝降级；只有
   `--allow-downgrade` 才允许用内置旧版覆盖已安装新版。

### 14.3 发布物与签名

GitHub Releases（同一仓库用 `skill-v*` tag，或独立仓库 `transreader-skills`）：

```
transreader-coach-1.4.0.zip
skill-manifest.json
skill-manifest.json.sig
```

`skill-manifest.json`：

```json
{
  "schema": "transreader.skill/1",
  "name": "transreader-coach",
  "version": "1.4.0",
  "minAppVersion": "0.2.0",
  "requires": ["history.digest/v1", "learn.save/v1", "learn.answer/v1"],
  "publishedAt": "2026-12-10T10:00:00Z",
  "archive": {
    "url": "https://github.com/.../releases/download/skill-v1.4.0/transreader-coach-1.4.0.zip",
    "sha256": "..."
  },
  "files": [
    {"path": "SKILL.md", "sha256": "...", "size": 7170},
    {"path": "references/cli.md", "sha256": "...", "size": 5641}
  ]
}
```

签名放在同目录的 `skill-manifest.json.sig`，内容是 Ed25519 对 manifest **原始字节**
的签名（base64）。这样不需要规范化 JSON。

- 默认复用 App 更新密钥（CI 已有 `MYGO_UPDATER_PRIVATE_KEY`）；想隔离就在
  `mygo.json` 的 `skillUpdates.publicKey` 配独立公钥，并用独立密钥签名。
- 下载后先验签、再验每个文件的 sha256、再解压；任何一步失败都不落盘。
- zip 解压要防路径穿越（`..`、绝对路径、符号链接）。
- 签名防止「skill 被替换成诱导 Agent 外发数据的提示词」这类供应链攻击。

### 14.4 CLI 命令面

```bash
transreader skill status                 # 已安装 / 内置 / 最新缓存 / 是否兼容
transreader skill check [--channel stable|beta]
transreader skill update [--check] [--force] [--channel stable|beta]
transreader skill rollback                # 回到上一个版本
transreader skill pin 1.3.0               # 固定版本，update 不跨过
transreader skill unpin
```

`skill status` 增加：

```json
{
  "installed": true,
  "version": "1.4.0",
  "source": "remote",
  "embeddedVersion": "1.0.0",
  "latestVersion": "1.5.0",
  "latestCompatible": false,
  "updateAvailable": true,
  "pinned": ""
}
```

`doctor` 只读上次 `skill check` 的缓存，不每次联网；`skill check` 显式刷新。
`learn`/`history` 命令不受影响。

### 14.5 兼容性 gate：capability 比版本号可靠

`transreader version --json` 增加：

```json
{"capabilities": ["translate/v1", "word/v1", "history.digest/v1",
                  "learn.save/v1", "learn.answer/v1", "skill.update/v1"]}
```

skill manifest 的 `requires` 是 capability 列表；`skill update` 在安装前比对，
缺一个就拒绝并说明原因（或 `--force` 装但标记 degraded）。这样：

- skill 只改文案 → 不要求 App 升级；
- skill 需要新命令 → 声明新 capability，旧 App 不会装；
- App 升级新增 capability → 不影响旧 skill。

### 14.6 发布流程（CI）

新增 `.github/workflows/skill-release.yml`（或独立仓库）：

1. 触发：tag `skill-v*`。
2. 校验 tag 与 `resources/skills/transreader-coach/VERSION` 一致。
3. 校验 `SKILL.md`、`VERSION`；生成 `requires` 列表（客户端安装前再校验）。
4. 生成确定性 zip（固定时间戳/权限），计算 sha256。
5. 生成 manifest，用 CI secret `MYGO_UPDATER_PRIVATE_KEY` 签名（或独立密钥）。
6. 创建 `skill-v*` release，上传 zip、manifest、sig；把 manifest 推到
   `skill-latest` 分支（同仓库时避免占用 `releases/latest`）。
7. 可选：同时在 skills.sh / `npx skills` 生态发布一份，方便其他 Agent 直接安装。

同一仓库时，`releases/latest` 会被 App 发版抢占，所以「最新 skill」用独立仓库、
`skill-latest` 移动 tag，或 raw `main` 上由 CI 更新的 manifest；不要依赖
`releases/latest`。

### 14.7 备选方案对比

| 方案 | 独立性 | 体验 | 风险/成本 |
| --- | --- | --- | --- |
| 继续随 App 发版（现状） | 无 | 最简单 | skill 改动要等 App 签名/公证 |
| 独立 Release + manifest + 签名（推荐） | 完整 | App/CLI 一条命令 | 需维护签名与兼容门禁 |
| 发布到 skills.sh，`npx skills update` | 完整 | 生态通用 | 依赖 Node；无 App 内提示/兼容检查 |
| Skill 运行时从 URL 拉文档 | 强 | 总是最新 | 离线差、不可复现、提示词注入面大 |
| 独立 MCP server | 完整 | 可做动态工具 | 重；当前 CLI 已够 |

推荐：**同一仓库先做独立 Release（skill-v*）+ manifest 签名 + capability gate**；
等更新频率真的很高，再拆独立仓库。skills.sh 作为额外分发渠道，不作为唯一来源。

### 14.8 实施拆分

| 阶段 | 内容 | 预估 |
| --- | --- | --- |
| S1 | manifest/zip/签名校验；`skill check/update/status`；内置兜底 | 1.5–2 天 |
| S2 | 备份 + 原子切换 + rollback/pin；降级保护 | 1 天 |
| S3 | capability 列表与 gate；`doctor` 缓存；设置页/菜单入口 | 1 天 |
| S4 | CI 发布 workflow、签名密钥、文档 | 0.5–1 天 |

总计约 4–5 人日。S1 完成即可让 skill 独立发版；S2/S3 是安全与体验补强。
