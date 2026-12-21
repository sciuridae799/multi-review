---
description: Run a 1-Chairman, 3-Worker adversarial multi-model code review on current git changes
argument-hint: "[--staged | --base <ref> | --demo] [--format markdown|json]"
---

Run `multi-review` to execute an isolated, anonymized multi-model review against the target git diff and present the structured `P0/P1/P2` adjudication.

## Execution Steps

1. **Determine diff target** from user arguments `$ARGUMENTS`:
   - If `--demo` is supplied, run offline demo mode directly.
   - If `--staged`, `--base <ref>`, or `--diff-file <path>` is supplied, pass it verbatim.
   - Otherwise, check `git status --short`:
     - Prefer `--staged` when staged changes exist.
     - Fall back to working-tree diff when unstaged changes exist.
     - Fall back to `--base main` when the working tree is clean on a feature branch.

2. **Locate configuration**:
   - Check whether `config.json` exists in the repository root or `~/.config/multi-review/config.json`.
   - Alternatively verify `MULTI_REVIEW_WORKERS` and `MULTI_REVIEW_CHAIRMAN` environment variables are set.
   - If neither exists and `--demo` was not requested, inform the user how to copy `config.example.json` or test immediately with `--demo`.

3. **Invoke CLI**:
   - Prefer `multi-review` on `$PATH`, or `go run ./cmd/multi-review` inside the `multi-review` repo.
   - Example:
     ```bash
     multi-review --staged --config config.json --format markdown
     ```

4. **Present Results**:
   - Output the `Verdict` (`BLOCK` / `NEEDS_REVISION` / `APPROVE`), degraded status if any worker timed out, and every `P0` / `P1` / `P2` finding with exact `file:line_start-line_end` citations.
   - Highlight the **Reviewer Disagreements** section explicitly; do not smooth over conflicting positions.
   - Do not modify source files automatically; ask the user which findings they want fixed first.
