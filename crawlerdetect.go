package crawlerdetect

import (
	"regexp"
	"slices"
	"strings"
	"sync"
)

// Version is the version of this module.
const Version = "0.1.0"

const (
	// DefaultMaxInputBytes is the default maximum byte length of a user agent.
	DefaultMaxInputBytes = 16 * 1024
	// DefaultMaxHeaders is the default maximum number of keys in a header map.
	DefaultMaxHeaders = 256
	// DefaultMaxHeaderValues is the default maximum number of values per header key.
	DefaultMaxHeaderValues = 64
	// DefaultMaxCustomPatterns is the maximum total number of custom signatures,
	// exclusions, and header names in a detector.
	DefaultMaxCustomPatterns = 256
	// DefaultMaxPatternLength is the maximum byte length of a custom signature,
	// exclusion, or header name.
	DefaultMaxPatternLength = 1024

	// phpTrim lists the bytes PHP's trim() removes from a user agent.
	phpTrim = " \t\n\r\x00\x0b"
)

// Crawlers returns the bundled signatures, like PHP's Crawlers::getAll().
func Crawlers() []string { return slices.Clone(upstreamCrawlers[:]) }

// Exclusions returns the bundled exclusions, like PHP's Exclusions::getAll().
func Exclusions() []string { return slices.Clone(upstreamExclusions[:]) }

// Headers returns the bundled SAPI header names, like PHP's Headers::getAll().
func Headers() []string { return slices.Clone(upstreamHeaders[:]) }

// CompileRegex joins patterns in a noncapturing group, like PHP's
// CrawlerDetect::compileRegex(). RE2 runs in linear time and needs no
// boundOpenPrefix lookbehind. For example, two literals produce (?:foo|bar).
// This helper composes a string and leaves pattern validation to NewDetector.
func CompileRegex(patterns []string) string {
	return "(?:" + strings.Join(patterns, "|") + ")"
}

// Result describes a CrawlerDetect::isCrawler() check. UserAgent is the original
// input, and Match is the original-case text after exclusions, as returned by
// CrawlerDetect::getMatches(). Crawler reports whether a match was found.
type Result struct {
	// Crawler is the boolean result of PHP's CrawlerDetect::isCrawler().
	Crawler bool
	// Match is the first match, like PHP's CrawlerDetect::getMatches().
	Match string
	// UserAgent is the user agent supplied to the check, before exclusions.
	UserAgent string
}

// Detector is the immutable, concurrency-safe equivalent of the matching
// logic in PHP's CrawlerDetect. Use Default or NewDetector to construct one.
type Detector struct {
	crawlers        []matchSegment
	exclusions      *regexp.Regexp
	byteCrawlers    bool
	byteExclusions  bool
	headers         []string
	headerIndices   map[string]int
	maxHeaderLength int
	maxInputBytes   int
	maxHeaders      int
	maxHeaderValues int
}

var defaultDetector = sync.OnceValue(func() *Detector {
	d, err := buildDetector(defaultConfig(), nil)
	if err != nil {
		panic(err)
	}
	return d
})

// Default returns the shared Detector with the bundled PHP fixtures and
// default limits. Its patterns compile on the first call.
func Default() *Detector { return defaultDetector() }

// Check evaluates a user agent using PHP's CrawlerDetect::isCrawler() matching
// rules: the input is trimmed, each run of exclusions and the whitespace around
// it becomes one space, and a blank result is not a crawler. It returns
// ErrInputTooLong when the input exceeds MaxInputBytes.
func (d *Detector) Check(userAgent string) (Result, error) {
	if len(userAgent) > d.maxInputBytes {
		return Result{}, ErrInputTooLong
	}
	result := Result{UserAgent: userAgent}
	agent := d.stripExclusions(strings.Trim(userAgent, phpTrim))
	if strings.Trim(agent, phpTrim) == "" {
		return result, nil
	}

	folded := foldMatchInput(agent, d.byteCrawlers)
	var best []int
	for _, segment := range d.crawlers {
		match := segment.find(folded)
		if match != nil && (best == nil || match[0] < best[0]) {
			best = match
			if best[0] == 0 {
				break
			}
		}
	}
	if best != nil {
		result.Crawler = true
		result.Match = agent[best[0]:best[1]]
	}
	return result, nil
}

// IsCrawler reports whether a user agent matches, like PHP's
// CrawlerDetect::isCrawler(). It returns false for rejected input.
func (d *Detector) IsCrawler(userAgent string) bool {
	result, _ := d.Check(userAgent)
	return result.Crawler
}

// UAHeaders returns the configured SAPI names in derivation order, like PHP's
// CrawlerDetect::getUaHttpHeaders().
func (d *Detector) UAHeaders() []string { return slices.Clone(d.headers) }

// MaxInputBytes returns the input size limit, including any header separators.
func (d *Detector) MaxInputBytes() int { return d.maxInputBytes }

// IsCrawler checks a user agent with Default, like PHP's CrawlerDetect::isCrawler().
func IsCrawler(userAgent string) bool { return Default().IsCrawler(userAgent) }

// Check evaluates a user agent with Default and returns its PHP-style match.
func Check(userAgent string) (Result, error) { return Default().Check(userAgent) }
