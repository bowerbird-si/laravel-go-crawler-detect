package crawlerdetect

import "net/http"

// CrawlerDetect mirrors PHP's stateful CrawlerDetect class. It holds mutable
// state for one request. Synchronize access if sharing a session across
// goroutines, or use Detector for concurrent checks.
type CrawlerDetect struct {
	detector      *Detector
	headerAgent   string
	userAgent     string
	explicitAgent bool
	hasAgent      bool
	match         string
	matched       bool
	lastError     error
}

// New creates a session like PHP's CrawlerDetect::__construct(), with an unset
// user agent. Use NewWithHeaders to initialize the request state.
func New(opts ...Option) (*CrawlerDetect, error) {
	d, err := NewDetector(opts...)
	if err != nil {
		return nil, err
	}
	return d.NewSession(), nil
}

// NewWithHeaders sets headers and an optional explicit user agent as PHP's
// CrawlerDetect::__construct($headers, $userAgent) does. Nil derives the user
// agent from headers. The headers must pass the detector's limits even when
// userAgent is not nil; an explicit user agent is size-checked when evaluated.
func NewWithHeaders(headers map[string][]string, userAgent *string, opts ...Option) (*CrawlerDetect, error) {
	session, err := New(opts...)
	if err != nil {
		return nil, err
	}
	if err := session.SetHTTPHeaders(headers); err != nil {
		return nil, err
	}
	session.SetUserAgent(userAgent)
	return session, nil
}

// NewSession creates new per-request CrawlerDetect state using the receiver's
// shared matching configuration.
func (d *Detector) NewSession() *CrawlerDetect { return &CrawlerDetect{detector: d} }

// SetHTTPHeaders sets the request headers, like PHP's CrawlerDetect::setHttpHeaders().
// A user agent derived from headers is rebuilt from the new headers. One set
// explicitly with NewWithHeaders or SetUserAgent is kept until SetUserAgent(nil).
// If validation fails, the previously stored headers and user agent are retained.
func (c *CrawlerDetect) SetHTTPHeaders(headers map[string][]string) error {
	userAgent, err := c.detector.headerUserAgent(headers)
	if err != nil {
		return err
	}
	c.headerAgent = userAgent
	if !c.explicitAgent {
		c.userAgent, c.hasAgent = userAgent, userAgent != ""
	}
	return nil
}

// SetHTTPHeader accepts an http.Header for PHP's CrawlerDetect::setHttpHeaders() operation.
func (c *CrawlerDetect) SetHTTPHeader(headers http.Header) error {
	return c.SetHTTPHeaders(headers)
}

// SetHeaderMap accepts scalar values for PHP's CrawlerDetect::setHttpHeaders() operation.
func (c *CrawlerDetect) SetHeaderMap(headers map[string]string) error {
	values, err := c.detector.headerMapValues(headers)
	if err != nil {
		return err
	}
	return c.SetHTTPHeaders(values)
}

// SetUserAgent stores an explicit user agent, or with nil derives one from the
// stored headers, like PHP's CrawlerDetect::setUserAgent(). A derived agent
// follows later SetHTTPHeaders calls; an explicit one does not, until it is
// cleared with nil. With nil and no matching header names, the user agent is
// left unset.
func (c *CrawlerDetect) SetUserAgent(userAgent *string) string {
	c.explicitAgent = userAgent != nil
	if userAgent == nil {
		c.userAgent = c.headerAgent
		c.hasAgent = c.headerAgent != ""
	} else {
		c.userAgent = *userAgent
		c.hasAgent = true
	}
	return c.userAgent
}

// GetUserAgent returns the stored user agent, like PHP's CrawlerDetect::getUserAgent().
func (c *CrawlerDetect) GetUserAgent() string { return c.userAgent }

// HasUserAgent reports whether PHP's CrawlerDetect::getUserAgent() would return
// a string, including an explicitly set empty string.
func (c *CrawlerDetect) HasUserAgent() bool { return c.hasAgent }

// GetUAHTTPHeaders returns the configured SAPI names, like PHP's
// CrawlerDetect::getUaHttpHeaders().
func (c *CrawlerDetect) GetUAHTTPHeaders() []string { return c.detector.UAHeaders() }

// IsCrawler evaluates an optional user agent, like PHP's CrawlerDetect::isCrawler().
// An omitted, empty, or "0" argument falls back to the stored agent. The stored
// agent is unchanged, and each call replaces the previous match and LastError.
func (c *CrawlerDetect) IsCrawler(userAgent ...string) bool {
	agent := c.userAgent
	if len(userAgent) > 0 && userAgent[0] != "" && userAgent[0] != "0" {
		agent = userAgent[0]
	}
	if agent == "0" {
		agent = ""
	}
	result, err := c.detector.Check(agent)
	c.match, c.matched, c.lastError = result.Match, result.Crawler, err
	return c.matched
}

// GetMatches returns the latest match, like PHP's CrawlerDetect::getMatches().
// Use Matched to distinguish an empty match from an absent match.
func (c *CrawlerDetect) GetMatches() string { return c.match }

// Matched returns the latest match and whether it exists, mirroring the
// nullable return of PHP's CrawlerDetect::getMatches().
func (c *CrawlerDetect) Matched() (string, bool) { return c.match, c.matched }

// LastError returns the error from the last IsCrawler call, if any.
func (c *CrawlerDetect) LastError() error { return c.lastError }
