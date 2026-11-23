---
name: pick-next-issue
description: Claim the next ready issue from the queue and implement it. Use when started by the watcher task or asked to take the next issue.
---

# Pick the next issue

All calls use `gh api` against `repos/SilmarilSoftware/mithrandir`.

1. **Check the limit.** List open pull requests whose branch starts with
   `mikecutalo/` or `claude/` (the older agent prefix). If four or more are open, end without doing anything.
2. **List the queue.** Get open issues labelled `ready`
   (`issues?labels=ready&state=open&per_page=100`). Ignore pull requests in
   the result. If the list is empty, end.
3. **Drop blocked issues.** For each `Blocked by #N` line in an issue body,
   check that issue N is closed. Skip the issue if any blocker is open.
4. **Order.** Earliest milestone due date first (no milestone last), then `p1`
   before `p2` before unlabelled, then lowest issue number.
5. **Claim.** On the first issue: add `in-progress`, remove `ready`, and
   comment "Claimed by a Claude session" with the session link if you have one.
   Re-read the issue. If another session's claim comment appeared before
   yours, end and leave the issue to it.
6. **Implement.** Follow the `implement-issue` skill for that issue.

Take one issue per run. Never take an issue that is not labelled `ready`.
