# laravel-go-crawler-detect

<!-- kit:badges -->
[![CI](https://img.shields.io/github/actions/workflow/status/bowerbird-si/laravel-go-crawler-detect/ci.yml?branch=main&style=flat&logo=githubactions&logoColor=white&label=CI)](https://github.com/bowerbird-si/laravel-go-crawler-detect/actions/workflows/ci.yml) [![status: alpha](https://img.shields.io/badge/status-alpha-orange?style=flat)](#status-and-licence) [![Go reference](https://img.shields.io/badge/pkg.go.dev-reference-blue?style=flat&logo=go)](https://pkg.go.dev/github.com/bowerbird-si/laravel-go-crawler-detect) [![docs](https://img.shields.io/badge/docs-guide-blue?style=flat&logo=readthedocs)](https://oss.bowerbird.si/go-crawler-detect/) [![PHP parity: full](https://img.shields.io/badge/parity-full%20%C2%B7%20122%20fixtures-brightgreen?style=flat&logo=php)](#php-parity) [![Go 1.27](https://img.shields.io/badge/Go-1.27-blue?style=flat&logo=go)](#compatibility) [![Licence: MIT](https://img.shields.io/badge/licence-MIT-blue?style=flat)](LICENSE) [![Discord](https://img.shields.io/badge/community-Discord-5865F2?style=flat&logo=discord)](https://bowerbird.si/community)
<!-- /kit:badges -->

Go port of [`jaybizzle/crawler-detect`](https://github.com/JayBizzle/Crawler-Detect): bot, crawler and spider detection from HTTP User-Agent and related headers.

The core uses the Go standard library. The Laravel for Go adapter adds request helpers and optional blocking middleware.

## Quick start

```sh
go get github.com/bowerbird-si/laravel-go-crawler-detect
```

```go
package main

import (
	"fmt"

	"github.com/bowerbird-si/laravel-go-crawler-detect"
)

func main() {
	result, err := crawlerdetect.Check("Mozilla/5.0 (compatible; Googlebot/2.1)")
	if err != nil {
		panic(err)
	}
	fmt.Println(result.Crawler, result.Match)
}
```

This program prints `true Googlebot`. The [core example](example_test.go) checks the same output.
For Laravel for Go, register `laravelcrawlerdetect.New()` in `laravel.Options.Packages` and call
`laravelcrawlerdetect.RequestIsCrawler(r)` in a route. See [Getting started](docs/getting-started.md#classify-laravel-for-go-requests)
for the runnable [adapter example](laravelcrawlerdetect/example_test.go).

## PHP parity

<!-- kit:parity -->
Follows [jaybizzle/crawler-detect](https://github.com/JayBizzle/Crawler-Detect) dev-master (commit `0a5100bf3044`).

| Parity level | Abilities | Covered | Diverged | Planned | PHP fixtures | Last verified |
| --- | --- | --- | --- | --- | --- | --- |
| full | 22 | 17 | 5 | 0 | 122 | 2026-12-24 |

Every ability is listed in [`parity.toml`](https://github.com/bowerbird-si/laravel-go-crawler-detect/blob/main/parity.toml), with the tests that cover it or the reason it differs.
<!-- /kit:parity -->

## Differences from PHP

- **Server fallback.** Passing nil or an empty header map clears stored headers. Go has no `$_SERVER` superglobal, so pass request headers explicitly.
- **Header collisions.** When multiple keys in a header map normalize to the same canonical header name, Go selects the last key in bytewise sort order rather than PHP's array insertion order because Go map iteration is randomized.
- **Pattern compilation.** Go's linear-time RE2 engine needs no `(?<![a-z0-9\-_])` backtracking guard in `CompileRegex`. `NewDetector` rewrites custom patterns through Go's `regexp/syntax` AST for ASCII case-insensitive matching, rejects unsupported custom PCRE syntax and inline `(?i)` / `(?-i)` flags with `ErrInvalidPattern`, and requires custom exclusions to be non-empty with a bounded maximum match length (256 runes).
- **Input limits.** Instead of PCRE backtracking limits, Go bounds agent bytes, header keys, and values per key. Defaults are 16,384 bytes, 256 keys, and 64 values per key. Fallible checks report `ErrInputTooLong` or `ErrTooManyHeaders`. `IsCrawler` returns false for rejected input.
- **Laravel service and facade.** Go registers a typed, immutable `Service` through `laravel.Package` instead of a mutable request-initialized container singleton with string alias and `setUserAgent` / `setHttpHeaders` facade methods. Use `ForRequest(r)` for per-request mutation. `BlockCrawlers` is a Go extension beyond `jaybizzle/laravel-crawler-detect` v2.1.0.

## Installation and configuration

See the [configuration guide](docs/configuration.md) for detector options, Laravel environment settings, and route middleware.

## Compatibility

<!-- kit:compatibility -->
| Module | Framework | Lowest supported | Latest tested | Go |
| --- | --- | --- | --- | --- |
| `github.com/bowerbird-si/laravel-go-crawler-detect` | `go.laravel.com` v0.5.0 | v0.5.0 | v0.5.0 | 1.27 |
<!-- /kit:compatibility -->

<!-- kit:counts -->
48 tests · 122 PHP fixtures · 4 fuzz targets (counted by `kit readme`)
<!-- /kit:counts -->

<!-- kit:related -->
## Related packages

- [`laravel-rust-crawler-detect`](https://github.com/bowerbird-si/laravel-rust-crawler-detect): the Rust version of this package.
<!-- /kit:related -->

## Contributing

Issues and pull requests are welcome, of any size: bug reports, failing test cases, docs fixes, new
features. Contributions written with AI coding agents are welcome too; please say what you checked. Run
`scripts/kit ci` before opening a pull request, and see [CONTRIBUTING.md](CONTRIBUTING.md). If you aren't
sure, open an issue first.

## Credits

This port follows [jaybizzle/crawler-detect](https://github.com/JayBizzle/Crawler-Detect)
master commit `0a5100bf` (after v1.4.3) and [jaybizzle/laravel-crawler-detect](https://github.com/JayBizzle/Laravel-Crawler-Detect)
v2.1.0. See [NOTICE](NOTICE) for the upstream licence notices.

## Status and licence

Maintenance status: active.

<!-- kit:licence -->
Licence: [MIT](LICENSE).
<!-- /kit:licence -->

Community package, not affiliated with Laravel.
