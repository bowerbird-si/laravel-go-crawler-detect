package crawlerdetect

import (
	"fmt"
	"slices"
	"strings"
)

type config struct {
	maxInputBytes   int
	maxHeaders      int
	maxHeaderValues int
	custom          bool
	crawlers        []string
	exclusions      []string
	headers         []string
}

func defaultConfig() config {
	return config{
		maxInputBytes:   DefaultMaxInputBytes,
		maxHeaders:      DefaultMaxHeaders,
		maxHeaderValues: DefaultMaxHeaderValues,
	}
}

// Option configures a Detector when passed to NewDetector.
type Option func(*config) error

// WithMaxInputBytes sets the maximum byte length of a direct or derived user agent.
func WithMaxInputBytes(n int) Option {
	return positiveLimit(n, "max input bytes", func(c *config) *int { return &c.maxInputBytes })
}

// WithMaxHeaders sets the maximum number of keys accepted in a header map.
func WithMaxHeaders(n int) Option {
	return positiveLimit(n, "max headers", func(c *config) *int { return &c.maxHeaders })
}

// WithMaxHeaderValues sets the maximum number of values per header map key.
func WithMaxHeaderValues(n int) Option {
	return positiveLimit(n, "max header values", func(c *config) *int { return &c.maxHeaderValues })
}

func positiveLimit(n int, name string, field func(*config) *int) Option {
	return func(c *config) error {
		if n <= 0 {
			return fmt.Errorf("%w: %s must be positive", ErrInvalidConfig, name)
		}
		*field(c) = n
		return nil
	}
}

// WithExtraCrawlers appends signatures to the CrawlerDetect crawler fixtures.
func WithExtraCrawlers(patterns ...string) Option {
	return appendEntries(patterns, func(c *config) *[]string { return &c.crawlers }, validatePattern)
}

// WithExtraExclusions appends bounded, non-empty RE2 signatures to the
// CrawlerDetect exclusion fixtures. Each run of exclusions is replaced with one
// space before crawler matching.
func WithExtraExclusions(patterns ...string) Option {
	return appendEntries(patterns, func(c *config) *[]string { return &c.exclusions }, validateExclusion)
}

// WithExtraHeaders appends recognized names to CrawlerDetect::getUaHttpHeaders().
// Names such as "X-App-Agent" or "HTTP_X_APP_AGENT" are accepted.
func WithExtraHeaders(headers ...string) Option {
	return appendEntries(headers, func(c *config) *[]string { return &c.headers }, validateHeader)
}

func (c *config) customCount() int {
	return len(c.crawlers) + len(c.exclusions) + len(c.headers)
}

func appendEntries(entries []string, field func(*config) *[]string, validate func(string) error) Option {
	if err := validateEntries(entries, validate); err != nil {
		return func(*config) error { return err }
	}
	entries = slices.Clone(entries)
	return func(c *config) error {
		if c.customCount()+len(entries) > DefaultMaxCustomPatterns {
			return tooManyCustomEntries()
		}
		target := field(c)
		*target = append(*target, entries...)
		return nil
	}
}

// WithCustomPatterns replaces all three CrawlerDetect fixture lists, including
// entries set by earlier options. Nil slices clear their respective lists.
// Use following WithExtra options to append to the replacement lists.
func WithCustomPatterns(crawlers, exclusions, headers []string) Option {
	if len(crawlers) > DefaultMaxCustomPatterns ||
		len(exclusions) > DefaultMaxCustomPatterns ||
		len(headers) > DefaultMaxCustomPatterns ||
		len(crawlers)+len(exclusions)+len(headers) > DefaultMaxCustomPatterns {
		return func(*config) error { return tooManyCustomEntries() }
	}
	for _, list := range []struct {
		entries  []string
		validate func(string) error
	}{
		{crawlers, validatePattern},
		{exclusions, validateExclusion},
		{headers, validateHeader},
	} {
		if err := validateEntries(list.entries, list.validate); err != nil {
			return func(*config) error { return err }
		}
	}
	crawlers = slices.Clone(crawlers)
	exclusions = slices.Clone(exclusions)
	headers = slices.Clone(headers)
	return func(c *config) error {
		c.custom = true
		c.crawlers = slices.Clone(crawlers)
		c.exclusions = slices.Clone(exclusions)
		c.headers = slices.Clone(headers)
		return nil
	}
}

func validateEntries(entries []string, validate func(string) error) error {
	if len(entries) > DefaultMaxCustomPatterns {
		return tooManyCustomEntries()
	}
	for i, entry := range entries {
		if err := validate(entry); err != nil {
			return fmt.Errorf("%w at custom entry %d", err, i)
		}
	}
	return nil
}

func tooManyCustomEntries() error {
	return fmt.Errorf("%w: too many custom entries", ErrInvalidConfig)
}

func validatePattern(pattern string) error {
	if len(pattern) == 0 || len(pattern) > DefaultMaxPatternLength {
		return ErrInvalidPattern
	}
	_, err := preparePattern(pattern)
	return err
}

func validateExclusion(pattern string) error {
	if err := validatePattern(pattern); err != nil {
		return err
	}
	return validateCustomExclusion(pattern)
}

func validateHeader(header string) error {
	if len(header) == 0 || len(header) > DefaultMaxPatternLength || normaliseHeaderName(header) == "" {
		return fmt.Errorf("%w: invalid header name", ErrInvalidConfig)
	}
	for i := 0; i < len(header); i++ {
		b := header[i]
		if !(lowerByte(b) >= 'a' && lowerByte(b) <= 'z') &&
			!(b >= '0' && b <= '9') && !strings.ContainsRune("!#$%&'*+-.^_`|~", rune(b)) {
			return fmt.Errorf("%w: invalid header name", ErrInvalidConfig)
		}
	}
	return nil
}

// NewDetector constructs an immutable detector with the fixtures used by PHP's
// CrawlerDetect::__construct(). Options can override fixtures and limits. For
// example, NewDetector(WithExtraCrawlers("ExampleClient")) adds one signature.
func NewDetector(opts ...Option) (*Detector, error) {
	if len(opts) == 0 {
		return Default(), nil
	}
	cfg := defaultConfig()
	for _, opt := range opts {
		if opt == nil {
			return nil, fmt.Errorf("%w: nil option", ErrInvalidConfig)
		}
		if err := opt(&cfg); err != nil {
			return nil, err
		}
	}
	if cfg.custom {
		return buildDetector(cfg, nil)
	}
	return buildDetector(cfg, Default())
}

func buildDetector(cfg config, defaults *Detector) (*Detector, error) {
	d := &Detector{
		byteCrawlers:    !cfg.custom && len(cfg.crawlers) == 0,
		byteExclusions:  !cfg.custom && len(cfg.exclusions) == 0,
		maxInputBytes:   cfg.maxInputBytes,
		maxHeaders:      cfg.maxHeaders,
		maxHeaderValues: cfg.maxHeaderValues,
	}
	var err error
	if defaults != nil && len(cfg.crawlers) == 0 {
		d.crawlers = defaults.crawlers
	} else {
		var bundled []string
		if !cfg.custom {
			bundled = upstreamCrawlers[:]
		}
		d.crawlers, err = compileSegments(bundled, cfg.crawlers)
		if err != nil {
			return nil, err
		}
	}
	if defaults != nil && len(cfg.exclusions) == 0 {
		d.exclusions = defaults.exclusions
	} else {
		var bundled []string
		if !cfg.custom {
			bundled = upstreamExclusions[:]
		}
		d.exclusions, err = compileExclusionPattern(bundled, cfg.exclusions)
		if err != nil {
			return nil, err
		}
	}

	d.headerIndices = make(map[string]int)
	if !cfg.custom {
		d.addHeaders(upstreamHeaders[:])
	}
	d.addHeaders(cfg.headers)
	return d, nil
}
