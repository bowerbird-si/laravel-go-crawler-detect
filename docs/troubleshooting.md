# Troubleshooting

Find the cause of an input limit error, a missing request match, or an unexpected classification, then check the corresponding detector or middleware setting.

| Symptom | Cause | Fix |
| --- | --- | --- |
| `ErrInputTooLong` or HTTP 431 from `BlockCrawlers` | A direct or derived agent exceeds the byte budget. Joining header values adds separators to the length. | Inspect the recognized header lengths and strip unnecessary proxy copies. Adjust `WithMaxInputBytes` or `CRAWLER_DETECT_MAX_INPUT_BYTES` if the larger input is expected. |
| `ErrTooManyHeaders` | The request has too many header keys or too many values for one key. Unrecognized headers count toward these limits. | Check for repeated values at the proxy. Use `CheckRequest` to identify this error separately from `ErrInputTooLong`, then adjust the [header limits](configuration.md#detector-options) if needed. |
| `ErrInvalidPattern` at startup | A custom signature is malformed, too long, or uses unsupported syntax such as PCRE lookaround or backreferences. | Validate the configured pattern with `NewDetector` or `Config.Validate()`. Translate it to Go regexp syntax or put the additional condition in application code. |
| `Amazon CloudFront` produces `false` | The bundled rules preserve the upstream regression behavior for this agent. | Keep CDN identification at your proxy or edge if your application needs it. |
| `YandexSearch` produces `false` and `YandexBot` produces `true` | The bundled Yandex rule skips the `Search` suffix. Other matches elsewhere in the input still count. | Inspect the exact match with `Check` to tell which token caused a positive result. |
| An agent next to an excluded token is no longer a crawler, such as `Mozilla/5.0 git/2.0` or `boLinuxt` | Exclusions are replaced with one space and the result is not trimmed, as in PHP (upstream #666). The space keeps tokens apart and stops an anchored pattern from matching after an excluded token. | No fix: this is upstream behaviour. Add an app-specific agent with `WithExtraCrawlers`. |
| An agent that the word `cron` used to catch, such as `MyCron/1.0`, is no longer a crawler | The upstream catch-all rule no longer lists `cron`. | Add the agent with `WithExtraCrawlers` if your application needs it. |
| `GetUserAgent` changes after `SetHTTPHeaders` | A user agent built from headers is rebuilt by every header setter, as in PHP (upstream #678). An agent set with `SetUserAgent` is kept. | Call `SetUserAgent(nil)` to follow the headers again. See [Replace headers in a session](migrating-from-php.md#replace-headers-in-a-session). |
| `ForRequest` returns different sessions or `GetMatches` stays empty after `AttachGlobal = false` | The handler lacks crawler request middleware. | Mount `Middleware{}` before the handler, or enable global attachment. |
| A proxy header is present and classification still misses it | The proxy may have renamed or filtered a recognized header, or two names normalize to the same key. | Inspect the actual request headers and keep one trusted mapping for each name. See [Security](security.md#header-names). |

Use `errors.Is(err, crawlerdetect.ErrInputTooLong)` or the corresponding sentinel when branching on a fallible API's error.
