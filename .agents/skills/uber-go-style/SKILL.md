---
name: uber-go-style
description: Apply the Uber Go Style Guide when writing, editing, refactoring, testing, or reviewing Go (Golang) code, including .go files, Go packages, and diffs. Use for idiomatic Go, Uber style checks, and decisions about APIs, error handling, concurrency, naming, and tests.
license: Apache-2.0
---

# Uber Go style

Use these rules to make concrete decisions about Go code. The [complete guide](references/style.md) is bundled locally. For an exception, a worked example, or a review citation, read the relevant heading or line range below, not the entire file. The guide contrasts **Bad** and **Good** examples.

## Choose the task

* **Write or refactor:** Apply the rules in the requested code. Keep the diff focused. Preserve public APIs, error matching, wire formats, nil behavior, and resource lifetimes unless the task calls for changing them. Do not rewrite unrelated files to enforce a preference.
* **Review:** Report findings without editing. Lead with correctness and observable impact, then distinguish style suggestions. Give `file:line`, the guide heading, why it matters here, and the smallest fix. Do not invent locations, report preferences as bugs, or repeat the same issue for every occurrence. Say when no actionable issue remains.
* **Explain:** Show a minimal before/after and name the applicable rule and any exception.

First check the applicable project instructions, Go language version (`go.mod` and file constraints), lint configuration, and nearby code and tests. Follow explicit project requirements. In new code default to Uber; in established packages favor consistency for subjective choices. For an explicit Uber audit, identify conflicts rather than silently ignoring them. Propose package-wide migrations separately unless requested.

## APIs, ownership, and time

[Interfaces through time, lines 112–754](references/style.md#pointers-to-interfaces)

* Pass interfaces as values, not pointers to interfaces. Use a pointer to the concrete type for mutation. Check method sets: `*T` has value and pointer receiver methods; `T` lacks pointer receiver methods. Assert important implementation contracts with the appropriate zero value, e.g. `var _ http.Handler = (*Handler)(nil)`.
* Use a named, zero-value lock field such as `mu sync.Mutex`. Do not embed locks, even privately, or copy a used lock. Use pointer receivers on types containing locks.
* Copy slices and maps when retaining caller-owned data or returning private state that callers must not mutate. Copy under the protecting lock. A shallow copy still aliases nested mutable data. Do not copy blindly when sharing or in-place mutation is the contract.
* Defer release immediately after successful acquisition. Keep the scope short enough to release resources on time; extract a per-iteration helper if necessary. Preserve meaningful close or flush errors.
* Use typed enum constants starting at `iota + 1` unless zero is a useful default. Never renumber persisted values for style.
* Use `time.Time` for instants and `time.Duration` for elapsed time. Compare instants with time methods. Distinguish `t.AddDate(0, 0, 1)` (next calendar day) from `t.Add(24 * time.Hour)` (elapsed time). Prefer these types at boundaries; otherwise name numeric units explicitly and default to RFC 3339 for timestamp strings unless a format is already specified.

## Errors and assertions

[Errors through Don't Panic, lines 755–1246](references/style.md#errors)

| Must callers match the error? | Static message | Dynamic details |
|---|---|---|
| No | `errors.New` | `fmt.Errorf` |
| Yes | Package sentinel `ErrNotFound` or `errNotFound`; match with `errors.Is` | A type such as `ValidationError`; extract with `errors.As` |

* Return `err` unchanged if there is nothing useful to add. Otherwise add a short operation and useful context, e.g. `fmt.Errorf("load order %q: %w", id, err)`. Avoid stacking “failed to” prefixes.
* Use `%w` when callers should be able to inspect the cause. Document and test that contract. Use `%v` when only the text should cross the boundary; it does **not** redact the message. Do not mechanically switch between them.
* Handle an error once: recover or translate it, log it where it is consumed, **or** propagate it. For example, replace `log.Print(err); return err` with a contextual return when the caller owns logging.
* Check `v, ok := x.(T)` and handle `!ok`. Return errors for ordinary failures, not panic/recover. Reserve panic for irrecoverable conditions such as invalid mandatory startup invariants. In tests use `t.Fatal` or `t.FailNow` instead of panic.

## State, startup, and concurrency

[Atomics through goroutine shutdown, lines 1247–2147](references/style.md#use-gouberorgatomic)

* Inject dependencies, including clocks and functions, rather than mutating globals. Prefer explicit construction over `init()`. Keep unavoidable registration or precomputation deterministic, independent of init order, and free of environment reads, I/O, and goroutines.
* Avoid embedding implementation types in public structs. Use named fields and forward only intended methods. If embedding has a real semantic benefit, preserve zero-value usability and the intended method set; put embedded fields first, separated by a blank line.
* Give serialized fields explicit tags for each applicable format. Preserve existing field spelling and omission semantics.
* Put `os.Exit`, `log.Fatal*`, or equivalent exits only in `main`, preferably at one site. Let a testable `run` return an error or exit code so its defers run first.
* Default to unbuffered channels or capacity one. For larger buffers, justify the bound and explain what happens when full. A buffer is not a shutdown strategy.
* For each goroutine identify its owner, how it finishes or is stopped, and how the owner waits. Check blocking sends and receives on cancellation. Use a closed done channel for one worker or a `sync.WaitGroup` for a group. Never start workers in `init()`. Consider `go.uber.org/goleak` where available.
* Uber recommends `go.uber.org/atomic` to prevent mixing atomic and raw access. **Compatibility:** Go 1.19+ also offers typed `sync/atomic` values. Respect existing dependency policy; do not introduce a module just for style.

## Readability and initialization

[Organization and naming, lines 2353–3052](references/style.md#style) · [Variables and literals, lines 3053–3657](references/style.md#local-variable-declarations)

* Prefer short, singular, lowercase package names without underscores. Avoid vague names such as `util`, `common`, `shared`, and `lib`. Use MixedCaps for functions; test names may use underscores for grouping. Do not shadow built-ins.
* Group standard-library imports first, then all others. Alias when the package name differs from the last path element or to resolve a collision; otherwise avoid aliases.
* Group related declarations and adjacent `var` declarations. Put definitions before functions, constructors near their types, exported entry points before helpers, and methods together by receiver in rough call order. Treat 99 columns as a soft target, not a lint failure.
* At package scope use `var` with inferred type when the initializer has the desired type. Prefix unexported package variables and constants with `_` (e.g. `_defaultTimeout`); error sentinels use `err…` instead. Locally prefer `:=` for explicit values and `var` for zero values. Narrow scope without increasing nesting.
* Handle errors and exceptional cases with early returns or `continue`. Remove redundant `else` branches. Choose a default then override it when that simplifies assignment without changing evaluation or side effects.
* Name ambiguous arguments with `/* dryRun */` comments or replace opaque booleans with meaningful types in new APIs. Use raw strings to avoid heavy escaping. Store reusable format strings as constants; use recognized Printf-style names or an `f` suffix such as `Wrapf`.
* Use keyed struct literals, omitting zero fields unless meaningful. Unkeyed test rows are acceptable with at most three fields. Prefer `var cfg Config` for a zero struct and `&Config{}` for a struct pointer.
* Prefer `var items []Item` and return `nil` for empty slices when the contract permits. Test emptiness with `len(items) == 0`; preserve `[]` versus `null` on the wire. Use `make` for empty or programmatically filled maps and literals for fixed entries.

## Tests, options, and performance

[Patterns, lines 3658–4080](references/style.md#patterns) · [Performance, lines 2148–2352](references/style.md#performance)

* When cases share setup and assertions, use `tests`, `tt`, descriptive `t.Run` names, and `give…` / `want…` fields. Split branching tables into smaller tables or separate tests. Avoid per-case flags and callbacks that create different test programs.
* Parallel subtests and closures must capture the intended iteration. **Compatibility:** Under pre-1.22 language semantics, rebind captured loop variables (e.g. `tt := tt`). Go 1.22+ creates per-iteration variables declared by the loop with `:=`; assignment to an existing variable with `=` still reuses it. Check shared mutable fixtures separately.
* For extensible public APIs with optional parameters, keep required arguments explicit and consider `opts ...Option`. Uber favors `type Option interface { apply(*options) }` with private state and concrete options over opaque closures. Do not complicate a simple constructor by default.
* On hot paths prefer `strconv` to `fmt` for primitive conversions, reuse invariant string-to-byte conversions when safe, and supply known capacity. Use `make([]T, 0, n)` before appending, not length `n`; `make(map[K]V, n)` is a hint. Measure performance claims.

## Verify changes

[Linting, lines 4081–4107](references/style.md#linting)

Use the repository's checks. For edits, format only touched Go files with the project formatter (`goimports` or `gofmt`), inspect the diff, and run scoped `go test` and `go vet` when possible. For concurrency changes, run relevant tests with `-race` when supported. Prefer configured lint commands; Uber recommends `errcheck`, `goimports`, `revive`, `govet`, and `staticcheck`, often via `golangci-lint`. Do not install tools or change lint configuration without a request. State what changed, what ran, and any unverified behavior. A clean linter run is not a substitute for checking ownership, errors, and shutdown.

---

Adapted from the [Uber Go Style Guide](https://github.com/uber-go/guide/blob/1d60a91aa5e87d443002e23c21903c49489dbde5/style.md) by its contributors. The local reference is unmodified; this checklist adds agent workflow and Go-version compatibility notes. [Apache License 2.0](LICENSE).
