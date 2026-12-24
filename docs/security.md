# Security

Crawler detection interprets client-controlled headers. Use the result for classification and keep request limits and access controls independent of that signal.

## Trust boundaries

A client can claim to be any crawler, send conflicting headers, or omit them. Never use a match as proof of crawler identity or to grant access, waive authentication, or bypass rate limits. Configure detector options at startup from trusted settings. Escape reported matches and user agents for their output context and avoid recording raw headers unless needed.

## Limits

Go's RE2-based regexp engine evaluates a fixed regexp in linear time in input length. The bundled `Yandex(?!Search)` rule uses an O(n) scan with a bounded suffix comparison and retains leftmost-first precedence with the other signatures. Custom patterns are validated and ASCII-folded on Go's `regexp/syntax` tree at startup, and custom exclusions must be non-empty with bounded match length (at most 256 runes) so repeated stripping stays linear.

The default byte limit is 16,384 for a direct or header-derived agent, including join separators. The header parser also limits the map to 256 keys and each key to 64 values. Set network-level header and request limits separately because the detector sees headers after HTTP parsing.

Use fallible checks to distinguish `ErrInputTooLong` and `ErrTooManyHeaders` from a successful browser classification. `BlockCrawlers` fails closed with HTTP 431 for both limit errors. It stops before the downstream handler and custom crawler callback.

## Header names

The detector accepts regular HTTP names and SAPI-style names such as `HTTP_USER_AGENT`. It removes the `HTTP_` prefix before converting hyphens to underscores, so `Http-User-Agent` cannot stand in for `User-Agent` with the bundled header list. If names normalize to the same key, the last key in bytewise sort order wins. Normalize headers at a trusted boundary when merging inputs from multiple sources.

## Request state

The immutable `Detector` can serve multiple requests concurrently. A `CrawlerDetect` session holds the stored agent and latest match for one request; `SetUserAgent` and `NewWithHeaders` retain a caller-supplied string reference until replacement while `IsCrawler` and `Check` enforce `MaxInputBytes` before matching. A header setter rebuilds a user agent that came from headers and keeps an explicit one, and it checks the derived agent against the byte limit before storing anything, so an oversized header set is reported even when a shorter explicit agent is stored. Laravel middleware binds the lazy session to the framework's per-request unit of work so derived contexts within one request share it while routed child requests stay isolated. An explicit override updates the latest match without overwriting the stored agent. Synchronize direct session access and any concurrent mutation of an `http.Header` map.

See the [security policy](../SECURITY.md) for vulnerability reporting and the [threat model](../design/threat-model.md) for implementation details.
