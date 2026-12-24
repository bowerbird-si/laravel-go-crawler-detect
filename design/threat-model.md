# Crawler detection threat model

## Trust boundaries

The detector receives User-Agent strings and request headers from callers. A client
can supply arbitrary values, omit headers, or claim to be a known crawler. Results
are classification hints. They provide no authentication or proof of a crawler's
identity and should never grant access or bypass request limits.

Callers control the configured limits and custom signatures. Configure detectors
at application startup using trusted configuration. The runtime package uses the
standard library and performs no network, filesystem, or logging operations.
The maintainer-only sync script reads data at a pinned upstream commit, records
SHA-256 digests, and generates Go string literals. Review changes in the upstream
pin, digests, signatures, and test results together before updating the data.

## CPU and memory

The Go regexp engine evaluates a fixed program in linear time in the size of the
input. Both crawler matching and exclusion stripping use that engine. Neither
uses the upstream PCRE guard for the open-ended catch-all prefix. The upstream
literal negative lookahead uses a bounded suffix comparison for each occurrence
of its literal prefix. Matches from the ordered regexp segments and the
lookahead compete by earliest byte offset and original alternation order.
Custom exclusions are validated on the parsed `regexp/syntax` tree to be
non-empty with a bounded maximum match length (256 runes), preventing quadratic
restart behavior across repeated `FindAllStringIndex` calls.

Before matching, the agent is trimmed with PHP's trim set and each run of
exclusions, together with the whitespace around it, is replaced by one space.
One `FindAllStringIndex` pass over the folded input finds every run, and the
whitespace a run absorbs is part of the bounded input, so replacement stays
linear in the input length. The result is not trimmed again, as in PHP: the
space keeps neighbouring tokens apart and leaves anchors in place, and a blank
result ends the check without matching.

The detector checks direct inputs against a 16 KiB default limit before
lowercasing, stripping exclusions, or running any regexp. Header processing
checks the number of keys and the number of values per key before joining any
values, and filters scalar map keys by length before copying them. The input
budget includes comma-space separators and each trailing
space added to the derived user agent. Only configured header values count
toward that budget. Unrecognized keys are discarded, and key lengths are
checked before normalizing them. Callers remain responsible for the network
server's header-read limits and for bounding the number of requests in flight.

Custom lists have count and per-entry length limits. Configuration parses
custom expressions with `regexp/syntax` during construction, rewrites the AST
for ASCII-only case-insensitive matching (preserving mixed character-class
ranges and negation semantics without Unicode lookalike folding), and rejects
unsupported lookaround, backreferences, and inline `(?i)` / `(?-i)` flags.
Large regular expressions can increase the cost of construction
and the constant factor of matching, so callers should reuse detectors and avoid
constructing them from request parameters. Rejected requests and patterns return
errors without echoing input or pattern contents. The convenience predicates
return false when the detector rejects input.

## Header classification

The detector uppercases ASCII and strips the SAPI prefix `HTTP_` before converting
hyphens to underscores. A real header named `Http-User-Agent` or `Http-From` therefore
cannot stand in for the User-Agent or From header. Only configured header names
contribute to detection. Keys such as `REQUEST_URI` and `QUERY_STRING` are ignored
with the bundled header list. When multiple map keys normalize to the same
header, the last key in bytewise sort order wins. Applications that merge
headers from several sources should control which sources may supply these keys.

ASCII case folding keeps Unicode lookalikes distinct from ASCII signatures.
Bundled pattern groups use byte-wise wildcard matching as in PHP. Pattern
groups with custom expressions use Go regexp rune semantics. Exclusion replacement retains the original case of the remaining bytes. The
reported match and user agent contain caller-supplied text. Apply ordinary
output escaping and avoid including raw headers in logs unless needed.

## Request isolation

A constructed Detector is immutable and safe to share across requests. Its
accessors return copies of signature or header slices. CrawlerDetect stores
headers, a user agent, and the most recent result for one request. Create a fresh
session per request and synchronize access if a session is shared across
goroutines. Each detection replaces the previous match and error, including on
rejected inputs. A header setter rebuilds a user agent derived from headers and
keeps an explicit one, and it checks the derived agent against the input limit
before storing anything. A failed header setter leaves the previous
configuration in place, and callers must handle its error before continuing.

## Laravel adapter

The Laravel adapter validates CRAWLER_DETECT_* environment settings and custom
detector options at application boot. The immutable detector is shared across
requests. Middleware creates a request-local holder keyed to the framework's
per-request `laravel.Once` unit-of-work token and initializes the mutable
session only when queried. Derived contexts within the same request (such as
route timeouts and `context.WithCancel`) preserve the session, whereas routed
child requests receive a fresh framework unit of work and cannot inherit a
parent request's session or match state. The adapter synchronizes its use of a
session, and callers who use the session or mutate `http.Header` directly must
coordinate concurrent access. Explicit user agent checks update only the
current request's match.

BlockCrawlers evaluates the current request headers and fails closed with
HTTP 431 when the derived agent exceeds the byte limit or the header key or
value count exceeds its configured limit. An oversized header cannot bypass
the blocking middleware by triggering a detection error.
