# Configuration

Configure detection at application startup. Reuse an immutable detector across requests and adjust its limits and signature lists through Go options or Laravel settings.

## Detector options

Pass options to `crawlerdetect.NewDetector`. For a stateful check, call `NewSession()` on the constructed detector. The package-level helpers use `crawlerdetect.Default()`.

| Option | Default or effect |
| --- | --- |
| `WithMaxInputBytes(n)` | 16,384 bytes of direct or derived agent text, including header join separators |
| `WithMaxHeaders(n)` | 256 header keys, including unrecognized keys |
| `WithMaxHeaderValues(n)` | 64 values per header key, including unrecognized keys |
| `WithExtraCrawlers(patterns...)` | Append crawler signatures to the bundled list |
| `WithExtraExclusions(patterns...)` | Append patterns whose matches are replaced with one space before detection |
| `WithExtraHeaders(names...)` | Append recognized names after the 11 bundled headers |
| `WithCustomPatterns(crawlers, exclusions, headers)` | Replace all three lists. Apply any extra-list options after this option to extend the replacement lists |

Use positive values for all three request limits. Fallible checks report `ErrInputTooLong` when the agent exceeds the byte limit and `ErrTooManyHeaders` for header key or value count limits. Use `errors.Is` to inspect these errors. The boolean helpers return `false` for rejected input. A session's `LastError()` returns the error from its latest `IsCrawler` call.

Custom patterns use Go regexp (RE2) syntax rewritten on the parsed syntax tree for ASCII case-insensitive matching. Inline `(?i)` and `(?-i)` flags, lookaround, and backreferences are rejected with `ErrInvalidPattern`. Custom exclusions must also be non-empty and have a bounded maximum match length of 256 runes (no `*`, `+`, or unbounded `{m,}` quantifiers) so repeated stripping stays linear in input size. Use trusted patterns and header names. The custom lists permit 256 total entries with at most 1,024 bytes per entry. Invalid names, limits, or list counts return `ErrInvalidConfig`.

Exclusions follow PHP's `isCrawler()`. The agent is trimmed, then each run of exclusions and the whitespace around it becomes one space. The result is not trimmed again, so an exclusion at the start leaves a leading space: with `^internal-indexer` as a crawler pattern and `noise` as an exclusion, `internal-indexer/1.0 noise` is a crawler and `noise internal-indexer/1.0` is not.

For the session API, see [Replace headers in a session](migrating-from-php.md#replace-headers-in-a-session).

## Laravel environment and Config

The package reads the environment and then applies callbacks passed to `laravelcrawlerdetect.New`. An invalid environment value or invalid final detector configuration fails app startup. `laravelcrawlerdetect.ConfigFrom(ctx)` returns a copy of the active settings.

| Environment variable | `laravelcrawlerdetect.Config` field | Default |
| --- | --- | --- |
| `CRAWLER_DETECT_MAX_INPUT_BYTES` | `MaxInputBytes` | `16384` |
| `CRAWLER_DETECT_MAX_HEADERS` | `MaxHeaders` | `256` |
| `CRAWLER_DETECT_MAX_HEADER_VALUES` | `MaxHeaderValues` | `64` |
| `CRAWLER_DETECT_ATTACH_GLOBAL` | `AttachGlobal` | `true` |

Set `ExtraCrawlers`, `ExtraExclusions`, and `ExtraHeaders` in a callback. See the [extension recipe](cookbook.md#extend-signatures-and-exclusions).

## Middleware

`Middleware{}` installs lazy request state. Global attachment is enabled by default. When you set `AttachGlobal` to `false`, mount `Middleware{}` on the routes that use `ForRequest` or read back the latest match with `GetMatches`. Without that middleware, `ForRequest` creates a fresh session on each call and facade getters have no request state to read.

Add `BlockCrawlers{}` to enforce a denial on a route. It checks the current headers and works without `Middleware{}`. The default denial is HTTP 403. Set `Status` and `Message`, or supply `OnCrawler` to build the response. A rejected header set produces HTTP 431 before the handler or callback runs. Both middleware types accept an optional `Detector` for route-specific policy.

See [Security](security.md#limits) for how detector limits relate to HTTP server limits.
