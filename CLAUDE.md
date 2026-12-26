# CLAUDE.md

Cryptocli is a single Go binary that chains modules into a data pipeline: `cryptocli -- stdin -- upper -- stdout`. All the code is one package in `src/cryptocli/`, one file per module.

## Where things are written down

- `README.md`: for users. Its "Usage" section is generated, the rest is by hand.
- `specs/pipeline.md`: the contract every module follows. Read it before changing or adding one.
- The comment at the top of `src/cryptocli/aesGCM.go`: the encrypted format. Changing it breaks the data people already have.

## Rules

1. **Be concise.** No preamble, no filler comments, no sections written to look thorough.
2. **Simple beats clever.** The smallest thing that does the job, nothing for a hypothetical future. New code replaces old code rather than sitting beside it.
3. **Match the code around you.** It is not formatted with `gofmt`: do not reformat what you do not change. Test files are.
4. **Run it before you claim it.** Drive the real binary for a change in behavior, and say what you did not verify. The S3 and Elasticsearch modules need a service that is not here.
5. **Docs change with the code.** A flag, metadata, an example or the pipeline contract: same PR.
6. **A bug fix comes with a test that fails without it.**
7. **Checks pass before "done"**: `go vet`, `go test -race`, then both reviewers on the diff.
8. **Always ship through a PR**, never a commit on `master`. This repo is public: no credentials, private hosts or names in code, commits or PRs.

## Commands

From `src/cryptocli/`:

```
go build -o cryptocli .
go vet .
go test -race .           # about 30s, most of it is the aes-gcm key derivation
```

From the root:

```
sh generate_doc.sh        # prints the README's "Cryptocli" and "Modules" usage; needs the binary and jq
sh build.sh               # release zip and its sha256 in src/cryptocli/; needs zip
```

## Reviewers

Two read-only agents in `.claude/agents/`: `code-reviewer` (correctness, the pipeline contract, security, tests, leftovers) and `docs-reviewer` (README, specs and this file against what the binary does). Fold in the direct fixes, two rounds at most, then list what is left instead of redesigning.
