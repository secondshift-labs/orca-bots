Run `{{gadfly}} update` for your owner, and then `{{orcaBots}} update`, and do nothing else. Run the second one even when the first one fails.

- For each that ends with status 0, report its last line.
- For each that ends with another status, report which one it was, that status, and each of its lines that starts with `error:` or `fix:`.
- Whatever its status, report each line of either that starts with `warning:`, with the `fix:` line that follows it.
- Report each line that starts with "updated the automation", with the indented lines under it. That command rewrote that automation of yours, and those lines say what it replaced.
- When either printed that a harness's plugin was not installed, report that line too.
