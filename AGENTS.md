# Repository workflow for coding agents

- Start every task from an up-to-date `main` and create a dedicated branch
  before changing files. This applies to every change, including small fixes,
  documentation, CI, and release preparation.
- Never commit or push task work directly to `main`.
- After implementing and verifying a feature or fix, leave the changes local.
- Commit and push only as requested by the user. A request to commit and push
  authorizes those operations on the task branch.
- Run the release workflow only on the user's explicit request. Wait for
  required CI when preparing a pull request, and merge into `main` only
  when the user explicitly asks for that merge.
- Do not rewrite published history.
- Develop a minor release through task-sized branches merged into `main`. Use a
  `release/vX.Y.Z` branch only for final release preparation and stabilization,
  not as a long-lived replacement for `main`.

