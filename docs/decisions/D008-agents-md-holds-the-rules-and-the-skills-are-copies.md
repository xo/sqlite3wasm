# D8. AGENTS.md holds the rules and the skills are copies

Status: Decided.

`AGENTS.md` holds every rule for a coding agent. `CLAUDE.md` holds one line,
`@AGENTS.md`, so that every agent reads the same rules. The `simple-english`
and `go-pedantry` skills are ordinary folders under `.agents/skills` and
`.claude/skills`, and `skills-lock.json` names their source. Only four
documents are in the root, and every other one is in `docs/`.

`.golangci.yml` is `default: all` with a disable list, and each disabled
linter has its reason beside it.

## Reason

This is the layout of every `xo` repository, so an agent that works in one
works in all of them. A symbolic link becomes a text file in a Windows
checkout, and a copy always works.

The skills were copied from the checkout of `odbc` on this machine. They are
the same bytes, and the hashes in `skills-lock.json` are the ones that project
wrote.

`TestClaudeImportsAgents`, `TestTheRootHoldsFourDocuments` and
`TestSkillsAreCopies` hold this.
