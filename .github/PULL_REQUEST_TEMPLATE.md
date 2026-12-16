Closes #

## What changed

<!-- Two or three sentences. What does the app do now that it did not before? -->

## Why, and what was decided

<!-- This is the decision record; the repository keeps no ADRs. Why the change,
any technical choice it makes, and what was considered and rejected.
Or "No new decisions". -->

## How it is tested

<!-- Name the layer (unit, store, API, workflow, end to end) and the test.
For a bug the tests missed, also name its class, why the tests missed it and
the layer that would catch the whole class ("When a bug got past the tests"
in AGENTS.md). -->

## Preview

<!-- For UI changes: a screenshot from `make dev-demo`. Otherwise "n/a". -->

## Checklist

- [ ] `make check` passes locally
- [ ] The test was written first and failed before the change
- [ ] `docs/architecture.md`, `docs/testing.md` or `docs/ui.md` updated if this changes something they describe
- [ ] New migration added if the schema changed (no shipped migration edited)
- [ ] Generated code regenerated and committed
- [ ] No protected path touched, or it is called out in the first line above
