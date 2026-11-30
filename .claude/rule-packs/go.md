# Pack: go

Use when: the code is written in Go.

## Rules

- GO-1. Standard library first. A dependency needs a reason, recorded under
  Libraries.
- GO-2. `context.Context` is the first parameter and comes from the caller.
  Never store it in a struct.
- GO-3. Wrap errors with `%w`. Check them with `errors.Is` / `errors.As`.
  Never ignore a returned error.
- GO-4. No package-level mutable state. Dependencies go through constructors.
- GO-5. Declare an interface where it is used, and only when a second
  implementation or a test needs it.
- GO-6. Read configuration from the environment once, in `main`.
- GO-7. `main` only wires things together. Logic lives in packages under
  `internal/`.
- GO-8. Table-driven tests for pure logic. Tests that need external services
  sit behind a build tag.
- GO-9. `gofmt` and `go vet` are clean before every commit.
- GO-10. Close what you open (rows, bodies, files) on every path.
