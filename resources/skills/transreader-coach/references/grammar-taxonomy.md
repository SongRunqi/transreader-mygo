# 语法标签表

`history digest` 和 `learn save` 共用这份词表。key 稳定，label 给用户看。

| key | 中文 | 判定线索 |
| --- | --- | --- |
| `clause_relative` | 定语从句 | 定语从句、关系代词、which/that/who/whom/whose |
| `clause_adverbial` | 状语从句 | 状语从句、because/although/while/if/when |
| `clause_nominal_object` | 宾语从句 | 宾语从句、that 引导的宾语 |
| `clause_nominal_subject` | 主语从句 | 主语从句、what/whether 引导主语 |
| `clause_nominal_predicative` | 表语从句 | 表语从句 |
| `clause_nominal_appositive` | 同位语从句 | 同位语从句、fact/idea that |
| `nonfinite_infinitive` | 不定式 | 不定式、to do、目的状语 |
| `nonfinite_gerund` | 动名词 | 动名词、doing 作主语/宾语 |
| `nonfinite_participle` | 分词 | 现在分词、过去分词、分词短语 |
| `absolute_construction` | 独立主格 | 独立主格 |
| `tense_simple_present` | 一般现在时 | 一般现在时 |
| `tense_simple_past` | 一般过去时 | 一般过去时 |
| `tense_future` | 一般将来时 | will、be going to |
| `tense_present_perfect` | 现在完成时 | have/has done |
| `tense_past_perfect` | 过去完成时 | had done |
| `tense_future_perfect` | 将来完成时 | will have done |
| `tense_progressive` | 进行时 | be doing |
| `passive_voice` | 被动语态 | be + 过去分词 |
| `subject_verb_agreement` | 主谓一致 | 主谓一致、单复数 |
| `articles` | 冠词 | a/an/the |
| `prepositions` | 介词搭配 | 介词、固定搭配 |
| `modal_verbs` | 情态动词 | can/could/may/might/must/should/would |
| `subjunctive` | 虚拟语气 | 虚拟语气、if I were |
| `inversion` | 倒装 | 倒装、never have I |
| `emphasis` | 强调句 | it is ... that |
| `comparison` | 比较结构 | 比较级、than、as...as |
| `parallelism` | 平行结构 | 并列、平行 |
| `word_order` | 语序 | 语序、词序 |
| `conjunctions` | 连词 | 连词、连接词 |
| `pronouns` | 代词指代 | 代词、指代 |

## 证据强度

1. **写作纠错**（`writingErrors`）：自己产出时出错，最强。
2. **练习正确率**（`quizAccuracy`，至少 3 次）：验证过的掌握度，最强。
3. **追问**（`askedAbout`）：读到时没懂，中等。
4. **接触量**（`exposure`）：只说明读过，不能单独判弱。

## 判断规则

- 一个 tag 被判为薄弱：至少 2 类证据，或同一类 3 条记录。
- 只有 `exposure`：出校准题，不写 `weakPoints`。
- `quizAccuracy >= 0.8` 且最近 3 次全对：不列为薄弱；可以在 note 里写“待巩固”。
- 一次最多 3 个 tag；按 `score` 排序取前 3。
- 用户自述“我总是搞不清 which/that”也算一条证据，写进 `note`，但仍需题目验证。

## 常见混淆对

| 对 | 判别 |
| --- | --- |
| which vs that | 逗号后的非限制性从句、介词后只用 which |
| that vs what | what = the thing that，不能再带先行词 |
| 现在完成 vs 一般过去 | 是否与现在有关、是否有明确过去时间 |
| 过去完成 vs 一般过去 | 过去某点之前完成 |
| 不定式 vs 动名词 | 目的/将来意味 vs 已发生/抽象动作 |
| 分词 vs 定语从句 | 分词短语可还原为从句 |
