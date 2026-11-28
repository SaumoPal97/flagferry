# Contributing Guide

Contributions are welcome through GitHub pull requests. This guide follows the
conventions of [Flagsmith's own repositories](https://github.com/Flagsmith/flagsmith/blob/main/CONTRIBUTING.md).

## Create an issue

Before opening a pull request, please [create an issue](https://github.com/SaumoPal97/flagferry/issues/new/choose)
describing the problem or the feature, after checking that one doesn't exist already.
Small, obvious fixes such as typos can go straight to a pull request.

## Set up

You need Go (the version in `go.mod`), Docker for the demo and end-to-end tests,
and [pre-commit](https://pre-commit.com) or [prek](https://github.com/j178/prek)
for the git hooks.

```sh
make install-hooks   # lint and format on commit, run the tests on push
make test            # unit tests, against an in-memory Flagsmith
make coverage        # coverage.html
make lint            # every linter and formatter
make demo            # self-hosted Flagsmith with drifted demo data
make e2e             # end-to-end against that Flagsmith
```

## Write tests

- Test behaviour a user would recognise, and name tests after it:
  `TestPromoteRefusesToWriteWithoutATerminalOrYes`, not `TestApplyPlansBranch3`.
- Structure each test with `// Given`, `// When` and `// Then` comments.
- Use the fake Flagsmith in `internal/flagsmithtest` rather than mocking the client.
- Aim for every changed line to be covered.

## Submit a pull request

- Target `main` and keep each pull request to one concern.
- Title it as a [Conventional Commit](https://www.conventionalcommits.org/):
  `type(Scope): Imperative description`, for example
  `fix(Promote): Keep segment priority when a segment is renamed`.
  Titles become the changelog, so write them for its readers.
- Fill in the pull request template, and make sure CI is green before asking for review.

Code, comments and documentation use UK English, as Flagsmith does (the linter checks spelling).

## Releases

Releases are automated. [release-please](https://github.com/googleapis/release-please)
keeps a release pull request open from the Conventional Commits on `main`; merging it
tags the version and [GoReleaser](https://goreleaser.com) attaches the binaries.
