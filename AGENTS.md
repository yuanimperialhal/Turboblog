# Turbo Blog Codex 执行规则

本项目必须使用仓库内的 Codex harness。开始任何代码修改、调试、测试或文档任务前，必须完整阅读 `Agent.md`、`.codex/config.toml`、`.codex/agents/*.toml` 和 `every_tasks_harness/*.md`，不得跳过 `Agent.md`。

固定角色顺序为：

```text
planner -> explorer -> implementer -> reviewer -> tester -> verifier
```

- 不得另建其他 harness、角色顺序或目录布局，审查角色名必须使用 `reviewer`。
- 默认只有 `implementer` 可以进行任务范围内的文件修改。
- `reviewer`、`tester`、`verifier` 只向主代理报告问题，不得直接编辑文件。
- 质量门发现范围内问题后，主代理必须交回 `implementer` 修复，再依次重跑 `reviewer -> tester -> verifier`。
- 在三个质量门全部通过前，不得宣称任务完成。
- harness 文件缺失、冲突或不可读时，必须停止并报告，不得临时发明替代流程。

