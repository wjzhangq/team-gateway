---
description: 归档已完成的 OpenSpec change 并按 Conventional Commits 提交
argument-hint: [可选的提交信息]
allowed-tools: Bash(openspec:*), Bash(git:*), Read, Glob
---

## 执行前快照(自动注入)

- 活跃的 changes 与任务进度:
!`openspec list 2>/dev/null || echo "NO_OPENSPEC"`

- Git 状态:
!`git status --short`

- 已暂存变更概要:
!`git diff --cached --stat`

- 未暂存变更概要:
!`git diff --stat`

## 任务:收尾并提交(ship)

把一个**已完成的** OpenSpec change 归档,并将归档产生的变更连同当前工作一起提交。
严格按下列步骤执行;任何一步守卫不通过就**立即停止并说明原因**,不要擅自推进。

### 1. 确定目标 change
- 从上面的 `openspec list` 里找出**活跃的**(非 archive)change。
- 若显示 `NO_OPENSPEC` 或没有活跃 change:停止,告知"没有可归档的 change"。
- 恰好一个活跃 change:选它。多个:**停止**,列出让我指定,不要猜。
- 记为 `<CHANGE>`。

### 2. 完成度守卫(硬性)
- 读取 `openspec/changes/<CHANGE>/tasks.md`。
- 存在任何未勾选任务(`- [ ]`):**停止**,列出未完成项,不归档。
- 全部为 `- [x]` 才继续。

### 3. 规格校验
- 运行 `openspec validate <CHANGE> --no-interactive`
  (若此形式不支持,回退 `openspec change validate <CHANGE>`)。
- 出现 ERROR:**停止**并报告。WARNING 可继续,但要一并列出。

### 4. 归档(用 CLI,禁止手动 mv 文件)
- 运行 `openspec archive <CHANGE> -y`。
- 该命令会把 delta specs 合并进 `openspec/specs/`,并将目录移到
  `openspec/changes/archive/YYYY-MM-DD-<CHANGE>/`。
- 命令非零退出:**停止**,原样贴出错误,**不要** commit。

### 5. 暂存并核对
- 运行 `git add -A`,再 `git status --short`。
- 确认这三类都进了暂存区:被移动/删除的原 change 目录、新增的 archive 目录、
  被更新的 `openspec/specs/**`。
- 暂存区为空:**停止**,说明无可提交内容。

### 6. 生成提交信息并提交
- 若 `$ARGUMENTS` 非空:以它作为提交标题的基础。
- 否则:阅读 `openspec/changes/archive/*-<CHANGE>/proposal.md` 与暂存 diff,
  生成 **Conventional Commits** 信息:
  - 标题:`<type>(<scope>): <简述>`,type 据实从 feat/fix/refactor/chore 选。
  - 正文:2–4 条要点,说明这次 change 实现了什么。
  - 页脚:`OpenSpec-Change: <CHANGE>`。
- 用 `git commit -m <标题> -m <正文> -m <页脚>` 提交,**不要**触发交互式编辑器。

### 7. 收尾报告
- 打印:归档目录名、被更新的 spec 文件清单、`git log -1 --oneline`。

## 回滚
若第 4 步之后、第 6 步之前你决定中止:提醒我可用
`git restore --staged . && git checkout -- .` 撤销工作区变更(会丢弃归档移动)。
**不要**自动回滚,交给我决定。