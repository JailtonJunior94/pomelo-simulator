# Codex Project Instructions

Use `./.codex/` as the local source of truth for project workflow, rules, templates, and reusable skills.

## Structure
- Commands: `./.codex/commands/`
- Skills: `./.codex/skills/`
- Rules: `./.codex/rules/`
- Context: `./.codex/context/`
- Templates: `./.codex/templates/`
- Scripts: `./.codex/scripts/`

## Execution Rules
- Apply all rules in `./.codex/rules/` before executing commands or skills.
- Read `./.codex/context/paths.md`, `./.codex/context/stack.md`, and `./.codex/context/tooling.md` when the task needs repository context.
- Prefer templates under `./.codex/templates/` when generating PRDs, tech specs, tasks, or execution reports.
- Use scripts under `./.codex/scripts/` when a workflow requires validation helpers.

## Skill Routing
- Use `reviewer` for review, audit, QA, or approval gates.
- Use `bugfix` for root-cause fixes with regression tests.
- Use `refactor` for safe incremental refactors.
- Use `semantic-commit` for Conventional Commit generation from diffs.

## Notes
- The `.codex` tree mirrors the existing `.claude` workflow for Codex usage in this repository.
