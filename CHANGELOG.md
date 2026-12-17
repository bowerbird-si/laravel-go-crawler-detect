# Changelog

All notable changes to this package are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/). See `STANDARDS.md` section 15 for the
versioning rules: while the version is `0.x`, a minor release may break, a patch release may not.

## [Unreleased]

## [0.2.0] - 2026-12-17

Requires `go.laravel.com` v0.4.0 (was v0.3.0).

### Changed

- **Breaking:** requires `go.laravel.com` v0.4.0 (was v0.3.0).

### Migration from 0.1

Before, your application's `go.mod` listed:

```go
require (
    github.com/bowerbird-si/laravel-go-crawler-detect v0.1.0
    go.laravel.com v0.3.0
)
```

Update both dependencies:

```sh
go get go.laravel.com@v0.4.0 github.com/bowerbird-si/laravel-go-crawler-detect@v0.2.0
go mod tidy
```

After, your `go.mod` should list:

```go
require (
    github.com/bowerbird-si/laravel-go-crawler-detect v0.2.0
    go.laravel.com v0.4.0
)
```

No package API changes are needed.

## [0.1.0] - 2026-12-15

### Added

- Framework-free, standard-library-only `crawlerdetect` core package porting `jaybizzle/crawler-detect` v1.4.3 (MIT):
  - Immutable, concurrency-safe `Detector` (`Default`, `NewDetector`, `Check`, `IsCrawler`, `CheckHeaders`, `CheckHeaderMap`, `CheckHeaderValues`) and stateful per-request `CrawlerDetect` session (`New`, `NewWithHeaders`, `SetHTTPHeaders`, `SetUserAgent`, `IsCrawler`, `GetMatches`, `Matched`, `GetUserAgent`, `HasUserAgent`, `GetUAHTTPHeaders`).
  - Linear-time RE2 matching with exact leftmost-first handling of `Yandex(?!Search)`, ASCII-only case folding via `regexp/syntax` AST rewriting, and PHP 6-character trim semantics.
  - Upstream data sync script (`scripts/sync-upstream.py`) and generated `data_gen.go` carrying the pinned crawler (1,489), exclusion (53), and header (11) lists with SHA-256 provenance.
  - Configurable security bounds (`DefaultMaxInputBytes = 16384`, `DefaultMaxHeaders = 256`, `DefaultMaxHeaderValues = 64`), bounded non-empty custom exclusions (max 256 runes), typed sentinel errors (`ErrInputTooLong`, `ErrTooManyHeaders`, `ErrInvalidPattern`, `ErrInvalidConfig`), threat model (`design/threat-model.md`), and four fuzz targets with seed corpus.
- Laravel for Go adapter package (`laravelcrawlerdetect`) porting `jaybizzle/laravel-crawler-detect` v2.1.0 (MIT) on `go.laravel.com` v0.3.0:
  - `Package` and `New` reading `CRAWLER_DETECT_*` environment variables, registering the immutable `Service`, attaching lazy per-request `Middleware` by default, and exposing the `is_crawler` template helper.
  - Request-scoped helpers (`ForRequest`, `RequestIsCrawler`, `CheckRequest`) and facade functions (`IsCrawler`, `Check`, `GetMatches`, `GetUserAgent`, `GetUAHTTPHeaders`) keyed to the framework's per-request `laravel.Once` unit of work.
  - `BlockCrawlers` route middleware with configurable denial status, message, and custom hook, failing closed with HTTP 431 on `ErrInputTooLong` and `ErrTooManyHeaders`.
- Full PHP parity conformance suite synced from `bowerbird-si/laravel-rust-crawler-detect` (101 PHP 8.5.12 fixtures; 20 abilities: 15 covered, 5 diverged, 0 planned) and complete package documentation under `docs/` and `README.md`.

### Notes on differences from PHP

- Passing nil or an empty header map clears stored headers instead of reading a `$_SERVER` superglobal.
- Colliding header keys that normalize to the same canonical header resolve deterministically in bytewise sort order rather than PHP array insertion order.
- `CompileRegex` omits PHP's PCRE `(?<![a-z0-9\-_])` backtracking guard; custom patterns reject unsupported PCRE lookaround, backreferences, and inline `(?i)` / `(?-i)` flags, and custom exclusions must be non-empty with bounded match length.
- Input and header limits (`ErrInputTooLong`, `ErrTooManyHeaders`) replace PHP's `pcre.backtrack_limit`.
- The Laravel adapter registers an immutable `Service` and reads facade state from the per-request session instead of a mutable container singleton with `setUserAgent` / `setHttpHeaders`; use `ForRequest(r)` for per-request mutation.
