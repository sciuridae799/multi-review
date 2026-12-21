# multi-review

一主三从多模型对抗代码审阅 CLI 与 Agent 插件，基于 Go 1.22+ 纯标准库实现，零第三方依赖。
三个平价异构模型按独立风险视角并行查错，经随机去标识后由高能力主模型交叉核验、标出分歧，输出行号锚定的 `P0/P1/P2` 审阅单。

![multi-review architecture](assets/architecture.png)

## Quick Start

### 1. 离线运行内置 Demo

无需任何 API Key，直接对内置的 Go 账本提现变更跑通完整的并发扇出、随机匿名化、Schema 过滤与主模型裁决流水线：

```bash
go run ./cmd/multi-review --demo
```

输出结构化 JSON 或作为 CI 阻塞门禁执行：

```bash
go run ./cmd/multi-review --demo --format json --out review.json --fail-on-block
```

### 2. 多厂商实跑配置

复制配置模板并填入各厂商环境变量，兼容 OpenAI、OpenRouter、DeepSeek、火山方舟 Doubao Ark 与阿里云百炼 Qwen DashScope：

```bash
cp config.example.json config.json
export DEEPSEEK_API_KEY="sk-..."
export ARK_API_KEY="ark-..."
export DASHSCOPE_API_KEY="sk-..."
export OPENROUTER_API_KEY="sk-or-..."

go run ./cmd/multi-review --staged --config config.json
```

也可直接通过环境变量对接任意 OpenAI 兼容聚合网关，省去配置文件：

```bash
export OPENAI_API_KEY="sk-or-..."
export OPENAI_BASE_URL="https://openrouter.ai/api/v1"
export MULTI_REVIEW_WORKERS="deepseek/deepseek-chat,qwen/qwen-plus,google/gemini-2.5-flash"
export MULTI_REVIEW_CHAIRMAN="anthropic/claude-sonnet-4.6"

go run ./cmd/multi-review --base main
```

### 3. 编译单文件二进制

```bash
go build -o multi-review ./cmd/multi-review
./multi-review --staged --config config.json
```

## Design Decisions

| 机制 | 设计取舍 | 工程收益 |
| --- | --- | --- |
| 三路专职视角 | 将单次泛化审阅拆分为 `逻辑与边界`、`并发与安全`、`契约与架构` 三条隔离并发通道 | 三个模型互不可见、各守攻击面，消除单模型自做自审的同质盲区 |
| 随机去标识 | 阶段二使用 `crypto/rand` 打乱顺序并重命名为 `Reviewer A/B/C`，同步剥离真实模型名与视角标签 | 主模型只凭 Diff 证据裁决，避免品牌光环偏见；独立审计表支持裁决后按需回溯 |
| 显式分歧标记 | 主模型不得将冲突观点折中平均，必须将各方立场与最终裁定写入 `disagreements` | 真实暴露高危边界的权衡争议，留给人工工程师做最终决策 |
| 硬 Schema 校验 | 强制校验文件归属、合法行号区间与 `>= 0.50` 置信度，同时自动剔除命名与风格噪音 | 拦截虚构文件和风格噪音，保留高信噪比可执行缺陷；命中 `P0` 自动将 Verdict 升格为 `BLOCK` |
| 单路降级容错 | 每个 Worker 绑定独立超时与 429/5xx 指数退避，单路超时或非法 JSON 自动剔除 | 避免单个上游波动拖垮整条流水线，剩余模型继续完成裁决并在报告头标记 `DEGRADED` |
| 纯 Go 标准库 | 零外部模块依赖，仅使用 `net/http`、`sync`、`crypto/rand`、`os/exec` 与 `flag` | 供应链零风险，单文件静态编译后可直接嵌入 CI 镜像与本地 Agent 工作流 |

## CLI Reference

| Flag | 默认值 | 说明 |
| --- | --- | --- |
| `--staged` | `false` | 审阅暂存区变更，对应 `git diff --cached` |
| `--base <ref>` | 空 | 审阅分支相对基准提交的变更，对应 `git diff <ref>...HEAD` |
| `--diff-file <path>` | 空 | 读取本地统一 Diff 文件，传入 `-` 时从标准输入读取 |
| `--demo` | `false` | 运行内置离线演示，无需外部模型 Key |
| `--config <path>` | 空 | 指定 JSON 配置文件路径 |
| `--format <fmt>` | `markdown` | 输出格式，支持 `markdown` 或 `json` |
| `--out <path>` | 空 | 将审阅报告写入指定文件，留空则输出到标准输出 |
| `--audit` | `true` | 在裁决报告末尾附带 `Reviewer A/B/C` 对应的真实模型审计表 |
| `--seed <int64>` | 空 | 指定随机洗牌种子，用于复现测试或确定性回放 |
| `--fail-on-block` | `false` | 最终 Verdict 为 `BLOCK` 时以退出码 `2` 终止，便于接入 CI 门禁 |

环境变量覆盖优先级高于配置文件：`MULTI_REVIEW_WORKERS` 支持 JSON 数组或逗号分隔的 `model@base_url` 列表，`MULTI_REVIEW_CHAIRMAN` 支持 JSON 对象或 `model@base_url`，认证信息按模型 `api_key`、`api_key_env` 与 `OPENAI_API_KEY` 依次解析。

## Agent Plugin & Skill

仓库内置 Claude Code 插件清单、Slash Command 与 Agent Skill，可直接挂载到 Coding Agent 工作流中作为提交前对抗闸门：

- 插件清单：[`.claude-plugin/plugin.json`](.claude-plugin/plugin.json)
- 斜杠命令：[`commands/multi-review.md`](commands/multi-review.md)，在会话中输入 `/multi-review --staged` 即可触发
- Agent Skill：[`skills/multi-review/SKILL.md`](skills/multi-review/SKILL.md)

## Demo Output Excerpt

执行 `go run ./cmd/multi-review --demo` 产出的真实节选，展示 `P0/P1/P2` 分级、风格噪音自动过滤、匿名归属与显式分歧裁决：

```markdown
# Multi-Review Report

- **Verdict**: `BLOCK`
- **Findings**: 6 total (`P0`: 2, `P1`: 3, `P2`: 1) | **Filtered Nits/Invalid**: 1
- **Status**: `FULL_QUORUM` (3/3 workers succeeded)

## Findings

### P0 — Blocking

#### [F01] Unsynchronized map access and TOCTOU race enable double-spend and map panic

- **Location**: `internal/ledger/withdraw.go:42-66` | **Confidence**: 98% | **Raised By**: Reviewer C
- **Analysis**: s.seen is accessed concurrently without s.mu (lines 43, 66), triggering a fatal concurrent map read/write panic. Balance checking on line 48 also occurs outside s.mu before deduction on line 54, allowing concurrent requests to bypass both idempotency and balance checks.
- **Recommendation**: Protect idempotency reservation and balance debit in one atomic critical section under s.mu using a pending/settled state machine per IdempotencyKey.

#### [F02] Blind balance refund on gateway timeout causes silent loss when upstream settles

- **Location**: `internal/ledger/withdraw.go:58-64` | **Confidence**: 95% | **Raised By**: Reviewer C
- **Analysis**: Any error from s.gateway.Transfer—including the 3s context timeout—triggers an immediate balance refund (lines 60-63). If the upstream gateway already executed the payout before timing out, the ledger credits the account back while funds leave externally.
- **Recommendation**: Refund automatically only on explicit terminal gateway rejections; keep funds locked in pending state on timeouts and reconcile via an idempotent status poll.

## Reviewer Disagreements

### D01 · Severity of swallowed s.audit.Emit error on settled withdrawal (`internal/ledger/withdraw.go:67`)

- **Reviewer A**: P1 — Money-movement audit loss breaks financial reconciliation and compliance guarantees; requires durable outbox or retry queue.
- **Reviewer B**: P2 — Audit emission is auxiliary telemetry and should not fail an already-settled payout; structured logging and a metric counter are sufficient.
- **Chairman Ruling**: Ruled P1. Both reviewers are partly right: audit failure must not roll back a settled transfer, yet silently discarding it on a ledger path is unacceptable. Use an asynchronous durable outbox with alerting.

## Execution Telemetry

| Reviewer | Perspective | Status | Latency | Valid Findings | Filtered |
| --- | --- | --- | ---: | ---: | ---: |
| Reviewer B | 逻辑与边界 | ok | 16ms | 3 | 0 |
| Reviewer C | 并发与安全 | ok | 16ms | 2 | 0 |
| Reviewer A | 契约与架构 | ok | 16ms | 2 | 1 |

### Audit Mapping

Hidden from Chairman during synthesis:

- `Reviewer A` -> qwen-plus (契约与架构)
- `Reviewer B` -> deepseek-chat (逻辑与边界)
- `Reviewer C` -> doubao-1-5-pro-32k (并发与安全)
```

## Project Layout

```text
multi-review/
├── cmd/multi-review/        # CLI 入口、参数解析与端到端测试
├── internal/
│   ├── schema/              # 严格结构化 Finding Schema、校验器与风格过滤
│   ├── prompt/              # 三视角对抗 System Prompt 与 Chairman 裁决模板
│   ├── anonymize/           # crypto/rand 匿名洗牌与可逆审计映射
│   ├── client/              # 纯标准库 OpenAI 兼容客户端、超时与 429/5xx 重试
│   ├── council/             # 并发扇出调度、降级容错、Markdown/JSON 渲染与内置 Demo
│   └── diff/                # git diff 采集、文件集合提取与 [L<n>] 行号标注
├── .claude-plugin/          # Claude Code 插件清单
├── commands/                # /multi-review 斜杠命令定义
├── skills/multi-review/     # Agent Skill 规范
├── assets/                  # 2D 架构图 SVG 与 2x Retina PNG
└── config.example.json      # DeepSeek + Doubao Ark + Qwen -> Chairman 多厂商模板
```

## Verification

全量单元测试覆盖并发扇出验证、盲审防泄露检查、单路超时降级、429 重试、非法 JSON 拦截与 CLI 端到端运行，所有网络测试均基于 `httptest.NewServer` 本地隔离执行：

```bash
go vet ./...
go test -v -race ./...
```
