---
name: multi-review
description: Run an adversarial 1-Chairman, 3-Worker multi-model code review over staged changes, a branch diff, or a unified diff file to eliminate single-model self-review blind spots. Use when the user asks for a multi-model review, pre-merge gate check, adversarial diff audit, or invokes /multi-review.
---

# multi-review Skill

Use the `multi-review` Go CLI to inspect git diffs through three isolated heterogeneous workers (`逻辑与边界`, `并发与安全`, `契约与架构`), randomized anonymization (`Reviewer A/B/C`), and a frontier Chairman model that cross-verifies evidence, flags disagreements, and emits `P0/P1/P2` findings.

## When to Use

- Before committing or opening a PR on high-risk logic, concurrency, auth, payment, or API contract changes.
- Whenever the user asks for a second opinion, adversarial review, or multi-model verification of code just written by an agent.

## Invocation

Offline verification without API keys:

```bash
go run ./cmd/multi-review --demo
```

Review staged changes with a multi-vendor config file:

```bash
multi-review --staged --config config.json --format markdown
```

Review a feature branch against `main` in JSON for automated gating:

```bash
multi-review --base main --config config.json --format json --fail-on-block
```

Environment-only invocation against any OpenAI-compatible gateway:

```bash
export OPENAI_API_KEY="sk-..."
export OPENAI_BASE_URL="https://openrouter.ai/api/v1"
export MULTI_REVIEW_WORKERS="deepseek/deepseek-chat,qwen/qwen-plus,google/gemini-2.5-flash"
export MULTI_REVIEW_CHAIRMAN="anthropic/claude-sonnet-4.6"
multi-review --staged
```

## Interpreting Output

- **`BLOCK`**: At least one verified `P0` defect exists; fix before merging.
- **`NEEDS_REVISION`**: Verified `P1` defects exist; resolve or document risk acceptance.
- **`APPROVE`**: Zero verified `P0`/`P1` defects remain.
- **`DEGRADED`**: One or more workers timed out or returned invalid output; Chairman synthesized from surviving reviewers and flagged coverage gaps.
- **Reviewer Disagreements**: Surface verbatim to the user together with the Chairman ruling so human engineers can inspect contested tradeoffs.
