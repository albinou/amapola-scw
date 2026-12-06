# Agent instructions

## Markdown validation

Use `rumdl` to lint and format Markdown files before finishing a task.

Use the installed `rumdl` from `PATH` (for example `/usr/bin/rumdl`). Do not
install or use a project-local copy.

Run it from the repository root:

```bash
rumdl check .
rumdl fmt .
```

`rumdl fmt` rewrites files in place, so review the diff afterwards. The
generated `.rumdl_cache/` directory is ignored by Git.
