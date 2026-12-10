Run gadfly's review sweep for your owner. Do not review anything yourself, and post nothing on GitHub.

1. Find the workspace of the project `{{project}}`. In `orca repo list --json`, take the projects whose `displayName` is exactly `{{project}}`.
   - With one, its workspace is `id:<its id>::<its path>`.
   - With none, end with one line: "Review sweep: not started, there is no {{project}} project. Run `{{orcaBots}} gadfly-review setup`."
   - With two or more, end with one line: "Review sweep: not started, more than one {{project}} project (<their paths>)".
2. Start one worker in that workspace, so that each review's worktree nests under it. Run the command below as it is written, with `<workspace>` replaced and nothing else changed. The spec is the text between the two `SPEC` lines. It goes to Orca on stdin, so that the shell changes none of its quotes and backticks.

```sh
orca orchestration worker-start --worktree "<workspace>" --agent claude --task-title "Review sweep" --spec-file - <<'SPEC'
Run the sweep of the gadfly-review-batch skill, with `sweep --quiet-repeats` as its arguments. Follow the skill as written. The sweep approves its own plan, so launch it without asking. Never ask about a pull request under "Your pick". Post nothing on GitHub, publish nothing, and summarize no finding. Skip the skill's last step, which closes the session: Orca closes this worker when it finishes.

Report with worker_done, in the words that the sweep and the launch printed:
- each line that the launch printed for a pull request, whether the review started or not;
- each line that holds FAILED, and each line that starts with "review-batch:";
- these sections of the sweep's report, whole, where it printed them: "Unread reviews", "Launched before, and no agent is left", and "Held for a session limit";
- each line that starts with "- kept" and whose reason only a person can clear: something locked, uncommitted changes, a process inside the worktree, a HEAD or commits on no other ref, an agent that waits on you or is blocked on a prompt, or an unpublished loupe round;
- each line of the section "Skipped" whose reason is this machine: no local clone, or a clone that Orca does not track or tracks more than once;
- that another sweep holds the lock, when the sweep refused for that;
- that the sweep printed nothing, when it did.
Leave out the sections "Your pick" and "Left the queue since the last sweep", every other line of "Skipped", and what the housekeeping closed, removed or nudged without a failure. Leave out a "- kept" line whose reason passes by itself: an agent that is working, a tab that is at rest, a file that was modified minutes ago, or a pull request that is still open.
SPEC
```

3. End with NO_REPLY.

When the worker reports, write to your owner:

- One line for each pull request that was launched: "<owner/repo#n>: review running in <worktree path>".
- One line for each pull request that the launch tried and that did not start, with its reason, and one for each step that FAILED. A pull request that the sweep only skipped was not tried, so it gets no line here.
- One line for each thing that waits for your owner: the unread reviews, a review that was launched before and has no agent left, an agent that is held for a session limit, a worktree or a tab that the housekeeping kept for a reason that only a person can clear, a pull request that this machine cannot review, and a fault that stopped the sweep.

The sweep ran with `--quiet-repeats`, so it has left out what it already said today. Report what the worker passed on, and add nothing from an earlier hour.

When another sweep held the lock, or the worker has nothing of the above to report, end with NO_REPLY.
