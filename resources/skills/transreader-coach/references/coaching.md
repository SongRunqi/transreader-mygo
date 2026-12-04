# 讲解与出题模板

## 诊断报告

```markdown
我看了你最近 30 天的记录：120 次翻译、540 句、63 个生词、7 次追问。

| 语法点 | 证据 | 例证 |
| --- | --- | --- |
| 定语从句 | 2 次写作错误，1 次追问 | #128、#44 |
| 现在完成时 | 6 题错 4 | #201 |

阅读量本身说明不了掌握程度，所以我把“读到过”和“做错过”分开算。
你想先学哪一个？
```

## 讲解

```markdown
**一句话**：逗号后的非限制性定语从句不能用 that。

**规则**：先看从句是否“补充说明”。有逗号、去掉后主句仍完整 → 非限制性 → 用 which/who，不用 that。

**你的句子**（#128）：
The report, [which was published last week], shows ...
          └ 非限制性定语从句，补充说明 report

**对比**：
✓ The report, which was published last week, shows ...
✗ The report, that was published last week, shows ...

**检查**：如果逗号去掉，句子意思变不变？变 → 限制性；不变 → 非限制性。
```

## 出题模板

### 选择

```json
{
  "tag": "clause_relative",
  "type": "choice",
  "prompt": "The report, ___ was published last week, shows a clear trend.",
  "options": ["that", "which", "who", "what"],
  "answer": "B",
  "explanation": "逗号后是非限制性定语从句，先行词是物，用 which；that 不能引导非限制性定语从句。",
  "difficulty": 2
}
```

### 改错

```json
{
  "tag": "subject_verb_agreement",
  "type": "correct",
  "prompt": "改错：The list of items are on the desk.",
  "answer": "The list of items is on the desk.",
  "explanation": "主语是 the list（单数），of items 是修饰语；谓语用 is。",
  "difficulty": 2
}
```

### 翻译

```json
{
  "tag": "tense_past_perfect",
  "type": "translate",
  "prompt": "翻译：等我们到的时候，会议已经开始了。",
  "answer": "The meeting had already started when we arrived.",
  "explanation": "“到的时候”是过去，会议开始更早，用过去完成时 had started。",
  "difficulty": 3
}
```

### 填空

```json
{
  "tag": "nonfinite_gerund",
  "type": "fill",
  "prompt": "He avoided ___ (answer) the question.",
  "answer": "answering",
  "explanation": "avoid 后接动名词。",
  "difficulty": 1
}
```

## 评分

| 结果 | 处理 |
| --- | --- |
| 选择/填空错 | 指出干扰项为什么错，再给一条最小规则 |
| 改错漏改 | 只讲漏掉的那一处，不重讲全句 |
| 翻译可懂但不地道 | 先肯定，再给更自然的表达，不判错 |
| 翻译语法错 | 判错，标出错误类型，链接到对应 tag |
| 连续 3 次对 | 提高难度或换 tag，不要重复刷同题 |

## 收尾

```markdown
本轮：5 题对 3。
- 已掌握：which 引导非限制性定语从句
- 仍不稳：that 在介词后（错 2 次）
- 下次复习：2026-12-07（3 天后）

记录已写入 session #4。下次说“复习”我就从到期题开始。
```
