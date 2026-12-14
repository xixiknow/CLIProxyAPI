# 智能运维本地验收

本期包含 GPT 账号测智、鹈鹕画廊和运维分组策略。所有功能默认关闭。以下命令在后端仓库根目录使用 PowerShell 执行，前端仓库位于同级目录 `Cli-Proxy-API-Management-Center`。测试只使用临时数据库和模拟响应。

## 独立数据库

依赖 Go 1.26、Bun 1.4.3、Node 24、PostgreSQL 17。浏览器联调另需本机 Chrome 与可由 Node 加载的 Playwright。已有独立 PostgreSQL 时可跳过 Compose，直接设置 `CPA_SMARTOPS_TEST_DATABASE_URL` 指向仅绑定 `127.0.0.1` 的测试库。该变量不会启用业务服务。

```powershell
$env:SMARTOPS_LOCAL_PASSWORD = [guid]::NewGuid().ToString('N')
docker compose -f deploy/smartops/compose.yaml up -d --wait
$env:CPA_SMARTOPS_TEST_DATABASE_URL = "postgres://postgres:$($env:SMARTOPS_LOCAL_PASSWORD)@127.0.0.1:57438/smartops?sslmode=disable"
go test ./internal/smartops/... -count=1
go test ./sdk/cliproxy/auth -run TestDiagnosticSingleCredential -count=1
```

Compose 会保留单独的数据卷。复用已有卷时需使用首次初始化的密码。测试自动创建随机 schema，验证迁移可重复执行，结束时仅移除本次 schema。未指定测试库时数据库集成测试会跳过。不要复用网关的 `PGSTORE_*`、生产数据库或其他项目容器。

## 单文件面板及浏览器复验

```powershell
Push-Location ../Cli-Proxy-API-Management-Center
bun install --frozen-lockfile
bun run type-check
bun test tests/localeParity.test.ts tests/smartOps.test.ts
bun run lint
bun run build
Pop-Location
$env:CPA_SMARTOPS_BROWSER_FIXTURE = Join-Path $env:TEMP (New-Guid).ToString()
New-Item -ItemType Directory -Path $env:CPA_SMARTOPS_BROWSER_FIXTURE | Out-Null
Write-Output $env:CPA_SMARTOPS_BROWSER_FIXTURE
go test ./internal/smartops -v -count=1 -run '^TestBrowserFixture$'
```

第二个终端将 `CPA_SMARTOPS_BROWSER_FIXTURE` 设置为上方输出的同一个临时目录，等待 `ui-url` 文件出现并执行以下命令。Playwright 若装在单独的工具目录，可用 `NODE_PATH` 指向该目录的 `node_modules`。

```powershell
node deploy/smartops/browser-smoke.cjs
```

此脚本只连接测试服务分配的 IPv4 回环地址，拦截其他网络请求。登录数据、账号和作品均为测试夹具。它检查创建分组、策略预览与确认、急停、恢复、版本回滚、抽题、Esc 取消、单次确认提交、进度、报告、客户端画廊、密钥清理、沙箱和 390 像素视口宽度。截图写在临时目录。脚本退出时写入 `ui-stop`，Go 夹具会关闭监听器并清理数据。仅在使用上面的独立 Compose 实例时执行 `docker compose -f deploy/smartops/compose.yaml down`。

## 运行与回退

- 独立运行时另行配置环境变量 `CPA_SMARTOPS_DATABASE_URL`，用 `go run ./cmd/smartops-migrate` 建表。迁移命令只作用于专用数据库。服务未连接或版本不匹配时，能力接口返回 `ready=false`。
- 示例配置见 `config.example.yaml` 的 `smart-ops`。受控环境启用 `enabled` 和 `intelligence.enabled` 并重启后，进入 `#/smart-ops`。手动测试可能计费。定时器单独启用，默认 UTC，计划默认暂停。先检查账号和模型，再确认用量。单账号并发默认 2，单次最多 8 个样本，每日调用上限默认 100。
- `#/smart-ops/iq-results` 支持筛选、对比和报告。随机绘图题可复用同轮快照。答题情况和调用状态分开显示。ModelTrace 只提供参考排序，样本不足不报告概率。运维分组规则仅对分组测智生效，未修改常规业务流量。
- `#/pelican-showcase` 是管理视图，`/pelican-showcase` 是客户端入口。网页与下游 API 分开控制。已收录的快照独立于测试记录，删除历史不会撤下公开作品。下架应在画廊删除作品或关闭展示。请先确认自定义题目与作品允许分享。
- 关闭运维分组调用可使用分组急停。停止全部测智时先停用计划、取消排队任务，再禁用 `smart-ops.enabled` 并重启。已发送请求可能计费。不要直接清空数据库。回滚代码时保留专用库与备份。

## 验收边界

当前本地联调不验证真实上游、生产域名、反向代理或计费回单。后续应在获准的预发布环境核对真实模型映射、SIWC 路径、费用对账和代理转发。生产调度接管、自动配置与凭证恢复、受控实验、分组缓存、脱敏采集、AI 运维、负载均衡、团队账本、抽奖和 QQ 机器人仍需分期开发验收。

## 计划与费用复验

- 执行 `go run ./cmd/smartops-migrate` 时按序应用 `001.sql` 和 `002.sql`。已完成的版本会跳过。版本 2 会给旧计划设置 100 次上限，同时受全局上限约束。仅尚存的尝试记录能够回填到各组和计划。新建计划须填写每日调用上限。
- 计划启用前预览下次运行时间和未来 24 小时的轮次。轮次按配置时区计算，预算按 UTC 自然日重置。并行、重试、ModelTrace 分题均按实际尝试单独预留。暂停计划只阻止新的定时触发，已有任务在记录页取消。
- 同一计划有活动任务时，用另一个幂等键手动触发将收到 409。计划额度耗尽时返回 429。定时任务跳过这些轮次并更新下次执行时间。全局预算是每次调用前的最终限制，可能出现部分成功。
- 通过测智记录页的目标、模型、类型、计划、执行状态及 UTC 日期筛选。仅选择分组会切换到该分组的累计费用，其他筛选项只影响记录列表。估算费用只包含可计价的尝试，未知次数单列。删除历史不减少累计费用。
- 画廊设置中的保留天数为 0 时停用按天清理，仍执行每组数量上限。删除分组前先处理活动任务、关联计划和已收录的快照。客户端网页详情地址为 `/pelican-showcase/data/items/:id`，保留 `/pelican-showcase/items/:id` 作为别名。

## 本地验收记录（2026-12-13）

| 项目 | 验收方式与结果 |
| --- | --- |
| 实际环境 | Windows 本机 Go、PostgreSQL 17、Bun 1.4.3、Node 24 和 Chrome。Docker 引擎不可用，未运行 Compose。 |
| 数据与调度 | 独立回环数据库随机 schema。迁移重复执行、并发幂等、双样本共享一次预算、活动计划互斥、过期租约、终态清理及费用留存通过。 |
| 权限与降级 | `internal/api/server_showcase_test.go` 使用服务端完整路由和 v8 鉴权中间件，模拟客户端身份提供者。无专用连接配置时运维数据返回 503，原有健康检查和模型列表可用。`internal/smartops/integration_test.go` 另行验证客户端读取、条件请求重新鉴权和关闭按天清理。 |
| 交互 | 浏览器夹具通过。确认前取消零次提交，确认后恰好一次。计划预览、保存、暂停、模型筛选、分组策略预览和回滚、作品沙箱、清除客户端 Key 均通过。 |
| 布局 | 桌面 1380 像素及移动 390 像素宽度断言通过。画廊登录页的简中、繁中、英文、俄文、土耳其文、韩文、越南文分别使用浅色、深色、纯白、浅色、深色、纯白、浅色。未逐一人工检查截图，未覆盖全部语言和主题的排列组合。 |
| 测试边界 | `TestBrowserFixture` 使用本地管理身份、模拟账号及绘图响应。未访问线上环境，未发起实际计费调用。不同服务的客户端画廊数据格式需要适配，详见 `docs/management-api-v8.md`。 |

### 全量回归与已知问题

- 后端基线 `2093eee6`。`go test ./...` 中 4 个包共 5 例失败，基线可复现。涉及 Google Ultra 文件权限、两条 Windows SIWC 符号链接测试、Codex 压缩矩阵和 Claude 工具搜索 golden 文件。`internal/api`、`internal/config`、`internal/smartops/...`、`internal/proxypool/...`、`internal/usageledger`、`sdk/cliproxy/auth` 均通过。
- 前端基线 `34951f8`。全量 2575 项通过、8 项跳过、10 项失败。`tests/quotaTimelineDst.test.ts` 的 8 项子进程启动错误和 `tests/xaiQuotaUnavailable.test.ts` 的 2 项美元格式差异均在基线复现。七语言和智能运维专项 10 项通过。ESLint 0 错误，已有的 `useModelDiscovery.ts:223` 提示仍在。
- 单文件构建成功。单文件插件对内联脚本与 CSP 发出提示，浏览器夹具加载和交互通过。预发布时还需核对反向代理实际响应头、管理面板和隔离预览。不要为消除构建提示而放宽作品沙箱。
