## Unattended permissions

Every tool call in this run is checked by fp. Nobody can answer a prompt.

- A denial states its reason. Work within it; do not try to get the same effect another way. If the work cannot proceed without it, record that in the specification workspace.
- Write only inside the repository. Scratch files belong under `.local/`.
- Use literal paths in shell commands that create, change or delete files.
- Work synchronously and do the work yourself. Start a sub-agent only when the specification calls for one.
