# Turbo Blog 持续集成与发布

向开发分支推送代码即可在 [GitHub Actions](https://github.com/yuanimperialhal/Turboblog/actions) 查看检查结果。**合并到 `master` 可能触发 Railway 部署。推送版本标签会发布容器镜像。** 两个流程独立运行。

## 合并前检查

[CI](../.github/workflows/ci.yml) 响应分支推送、拉取请求和合并队列，也支持手动运行及发布流程调用。展开失败的作业即可查看对应步骤。

| 检查 | 验证内容 |
| --- | --- |
| Vue 前端与 Pi 助手 | 分别按锁文件安装依赖，执行前端 Vitest、类型检查、Vite 构建和 Pi 编译、测试 |
| Go 后端 | 格式、模块校验、静态分析、竞态检测、编译，以及 PostgreSQL 17、pgvector 和重排的集成测试 |
| 应用和启动器 | 用临时 SQLite 与本机模拟模型验证博客和问答，在 Linux、Windows 检查启动脚本 |
| 工程配置和镜像 | pytest 契约、Compose 配置、actionlint、两个镜像的构建和健康检查 |

建议为 `master` 开启分支保护，要求通过拉取请求合并，并将 `CI gate` 设为必需检查。在 GitHub 规则集中限制 `v*` 标签的创建、修改和删除权限，避免已发布版本被覆盖。

本地在仓库根目录运行以下命令。需要 Node.js 24、Go 1.26、Python（安装 pytest 和 PyYAML）及 Docker。向量测试另需隔离的 PostgreSQL 和 pgvector，详见[测试工作流](PROJECT_GUIDE.md#测试工作流)。

```sh
npm test
go -C backend test -race -mod=readonly -count=1 ./...
npm run smoke
node --test scripts/launch.test.mjs
python3 -m pytest -q tests
bash scripts/ci-images.sh
```

## 依赖维护

[Security](../.github/workflows/security.yml) 在拉取请求中检查新增依赖风险，发现高危或严重漏洞会失败。请确保仓库启用依赖关系图。每周二 02:17 UTC 或手动运行时，分别通过 `npm audit` 检查前端、Pi 的生产依赖，通过 `govulncheck` 检查 Go 代码。审计失败时核对公告、升级受影响的依赖，再运行测试。

[Dependabot](../.github/dependabot.yml) 每周检查两个 npm 项目、Go 模块、GitHub Actions 和两个 Dockerfile，分组提交次版本与补丁更新。定时任务和 Dependabot 配置需进入默认分支才生效。参见 [GitHub 依赖审查](https://github.com/actions/dependency-review-action)和 [Dependabot 配置](https://docs.github.com/en/code-security/reference/supply-chain-security/dependabot-options-reference)。

## 发布镜像与回滚

1. 在已合入 `master` 的提交上创建并推送新的数字版本标签，例如 `v1.2.3`。各段均使用无前导零的整数。[发布工作流](../.github/workflows/release.yml) 验证标签和提交，并为该提交重新运行 CI。
2. CI 全部通过后，发布作业用本次运行的 `tested-images` 产物，将博客和 Pi 镜像推送到 `ghcr.io/yuanimperialhal/turboblog` 和 `ghcr.io/yuanimperialhal/turboblog-agent`。每个镜像同时标记版本号与 `sha-<完整提交 SHA>`。只有发布作业需要 `packages: write`，使用 GitHub 自动签发的令牌。参见 [GitHub 容器发布指南](https://docs.github.com/en/actions/tutorials/publish-packages/publish-docker-images)。
3. 部署前核对工作流摘要中的两条镜像引用并备份数据库与上传目录。使用 GHCR 镜像的环境可按上一成功版本的 `镜像名@sha256:摘要` 恢复，避免标签变化导致版本不一致。镜像回退不会恢复数据，涉及表结构变更时先确认旧程序兼容性。

## Railway 部署与回滚

Railway 可从 `master` 直接构建，沿用 [Railway 部署配置](DEPLOYMENT.md#railway)。工作流不调用 Railway 部署 API。要让现有服务等检查通过再部署，请在每个关联服务的设置中确认分支、授权并开启 [Wait for CI](https://docs.railway.com/deployments/github-autodeploys#wait-for-ci)。仓库中的 YAML 无法自动开启该开关。

上线后确认博客 `/api/health`、首页及文章可访问，启用 Pi 时也要在私网检查其 `/health`。如需回滚，在 Railway 选择上一个健康部署，或通过拉取请求撤销对应提交。若需要恢复数据，先停止写入，再按[持久数据说明](DEPLOYMENT.md#持久数据)恢复备份。
