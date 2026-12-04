# Contributing to Inferion

Inferion welcomes contributions to distributed inference infrastructure, GPU interoperability, reliability, documentation and security.

## Getting started

Read the [README](README.md) and inspect the current source before selecting work. Development milestone documentation may describe features not yet available in the default branch.

1. Open an issue to discuss substantial features or architectural changes.
2. Fork the repository and create a focused branch from the intended base.
3. Use the Go version declared in `go.mod` and document any external runtime or hardware prerequisites.
4. Keep changes focused; include regression tests and explain any compatibility implications.
5. Open a pull request with a clear description, test results and known limitations.

## Validation

From the repository root, when supported by your environment:

```sh
go test ./... -count=1
go test -race ./... -count=1
go vet ./...
git diff --check
```

For GPU changes, report the operating system, GPU model, driver, backend, runtime version, workload and reproducible results. Distinguish hardware validation from mock or synthetic tests. Do not claim unmeasured performance improvements.

## Security and provenance

Do not commit API tokens, worker credentials, private signing keys, deployment configuration, private model artifacts, logs containing prompts or proprietary data. Use the [security policy](SECURITY.md) for vulnerabilities.

Submit only code and materials you have the right to contribute. Contributions intentionally submitted for inclusion are licensed under Apache-2.0 as provided in section 5 of the [LICENSE](LICENSE), unless explicitly stated otherwise. Preserve upstream copyright notices and license obligations and disclose third-party code or assets in the pull request.

Be respectful, constructive and specific in technical discussions. Review and acceptance remain at the discretion of maintainers.

## Visual identity

Use the canonical assets and design tokens in [brand/](brand/README.md). Brand changes must preserve accessibility, platform behavior and release integrity. Do not introduce unapproved marks or vendor affiliation claims.
