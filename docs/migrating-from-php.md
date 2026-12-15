# Migrating from PHP

Map calls from jaybizzle/crawler-detect and jaybizzle/laravel-crawler-detect to Go, and account for header derivation, request scope, and input limits.

## PHP to Go mapping

| PHP | Go |
| --- | --- |
| `new CrawlerDetect($headers, $userAgent)` | `crawlerdetect.NewWithHeaders(headers, userAgent)` with a multivalued map and optional `*string` |
| `isCrawler($agent)` | `crawlerdetect.Check(agent)` for a standalone check, or `session.IsCrawler(agent)` for an override |
| `getMatches()` | `result.Match` from `Check`, or `session.Matched()` for a match and presence flag |
| `setHttpHeaders($headers)` | `SetHTTPHeaders`, `SetHTTPHeader`, or `SetHeaderMap` according to the map type |
| `setUserAgent(null)` and `getUserAgent()` | `SetUserAgent(nil)` and `GetUserAgent()`. Use `HasUserAgent()` to preserve PHP null semantics |
| `getUaHttpHeaders()` | `session.GetUAHTTPHeaders()` or `detector.UAHeaders()` |
| `Crawlers::getAll()` and `Exclusions::getAll()` | `crawlerdetect.Crawlers()` and `crawlerdetect.Exclusions()` |
| `LaravelCrawlerDetectServiceProvider` and the `Crawler` alias | Register `laravelcrawlerdetect.New()` and resolve `laravelcrawlerdetect.From(ctx)` |
| `Crawler::isCrawler()`, `Crawler::getMatches()`, `Crawler::getUserAgent()` | `laravelcrawlerdetect.IsCrawler(r)`, `GetMatches(r)`, and `GetUserAgent(r)` in a request with middleware |
| `$request->isCrawler($agent)` and `$request->crawler()` | `RequestIsCrawler(r, agent)` and `ForRequest(r)`. Omit the agent for a header-derived check |

## Move a stateful check

In PHP, import `Jaybizzle\CrawlerDetect\CrawlerDetect` and initialize the detector from header values.

```php
$session = new CrawlerDetect([
    'Sec-CH-UA' => ['"HeadlessChrome";v="129"'],
]);
var_dump($session->isCrawler(), $session->getMatches());
var_dump($session->isCrawler('Amazon CloudFront'));
var_dump($session->getUserAgent());
```

In Go, the equivalent calls print `true Headless`, `false`, and the quoted stored agent. The second check preserves the original header-derived agent. See the [session example](../example_test.go).

```go
session, err := crawlerdetect.NewWithHeaders(map[string][]string{
	"Sec-CH-UA": {`"HeadlessChrome";v="129"`},
}, nil)
if err != nil {
	panic(err)
}
fmt.Println(session.IsCrawler(), session.GetMatches())
fmt.Println(session.IsCrawler("Amazon CloudFront"))
fmt.Printf("%q\n", session.GetUserAgent())
```

## Move a Laravel route

PHP's provider adds macros to the request. A route can call `isCrawler()` on its request argument.

```php
Route::get('/', function (\Illuminate\Http\Request $request) {
    return 'crawler: '.($request->isCrawler() ? 'true' : 'false');
});
```

In Go, install the package in `laravel.Options.Packages` and call `RequestIsCrawler(r)` in a handler. The [adapter example](../laravelcrawlerdetect/example_test.go) mounts request middleware explicitly.

```go
route.Get("/", func(r *web.Request) *web.Response {
	return web.Text(fmt.Sprintf("crawler: %t", laravelcrawlerdetect.RequestIsCrawler(r)))
}).Middleware(laravelcrawlerdetect.Middleware{})
```

## Differences from PHP

- **Server fallback.** PHP falls back to `$_SERVER` for nil or empty headers. Go leaves the stored headers empty. Pass `r.Header`, or translate a SAPI map explicitly when replaying a PHP request.
- **Header collisions.** PHP resolves keys that normalize to the same header in array insertion order. Because Go map iteration order is randomized, Go sorts candidate keys bytewise and keeps the last key for deterministic results.
- **Pattern compilation.** Go's linear-time RE2 engine omits the PCRE guard `(?<![a-z0-9\-_])` when `CompileRegex` joins patterns. `NewDetector` folds custom patterns on the parsed `regexp/syntax` tree for ASCII case-insensitive matching, returns `ErrInvalidPattern` for unsupported PCRE lookaround, backreferences, or inline `(?i)` / `(?-i)` flags, and requires custom exclusions to be non-empty with a bounded match length of at most 256 runes.
- **Input limits.** Go uses configurable limits in place of PHP's PCRE backtracking limit. Defaults are 16,384 agent bytes, 256 header keys, and 64 values per key. Use a fallible check to handle `ErrInputTooLong` or `ErrTooManyHeaders`. `IsCrawler` returns false on rejected input. See [Configuration](configuration.md#detector-options).
- **Laravel service and facade.** PHP registers a mutable, request-initialized container singleton under `CrawlerDetect::class` and the `LaravelCrawlerDetect` alias, and the `Crawler` facade forwards `setUserAgent` and `setHttpHeaders` to it. Go registers a typed, immutable `*Service` via `laravel.Package` and reads facade getters (`GetMatches`, `GetUserAgent`) from the request-scoped session. Call `ForRequest(r)` when a handler needs per-request mutation. `BlockCrawlers` is a Go extension not present in `jaybizzle/laravel-crawler-detect` v2.1.0.

## Migration traps

- Use `SetUserAgent(nil)` after a successful header setter to refresh the stored agent. Header setters alone preserve the current agent.
- In a session, `IsCrawler("")` and `IsCrawler("0")` fall back to the stored agent, as in PHP. Use the stateless `Check` to check an empty input literally.
- Use `Matched()` and `HasUserAgent()` on the core session when PHP null and an empty string have different meanings. Go facade getters return empty strings when their request state is absent.
- Keep the Laravel singleton for matching configuration and use `ForRequest` for mutable state. Outside request middleware, facade checks with an explicit agent still work and the facade keeps no latest match.
