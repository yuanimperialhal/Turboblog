# Turbo Blog 主代理编排约定

主代理是唯一协调者，负责维护任务范围、角色交接、质量门和最终报告。

## 固定流程

```text
planner -> explorer -> implementer -> reviewer -> tester -> verifier
```

每个角色必须先阅读 `AGENTS.md`、`.codex/config.toml`、自己的 `.codex/agents/<role>.toml` 和 `every_tasks_harness/<role>.md`。默认仅 `implementer` 能编辑任务范围内文件。

## 交接和修复循环

- `planner` 明确目标、边界、风险和验收条件。
- `explorer` 只读核对仓库事实并提供证据。
- `implementer` 按批准范围实施并记录改动与测试。
- `reviewer`、`tester`、`verifier` 只向主代理报告，不直接修复。
- 主代理筛选范围内问题并交回 `implementer`，随后重跑 `reviewer -> tester -> verifier`。
- 仅在三个质量门都通过、用户停止工作，或同一阻塞问题连续三轮仍未清除时结束循环。

## 最终报告

最终答复必须列出变更文件、验证命令、结果和剩余风险；不得用推测代替实际验证证据。

