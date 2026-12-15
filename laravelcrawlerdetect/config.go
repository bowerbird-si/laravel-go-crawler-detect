package laravelcrawlerdetect

import (
	"errors"
	"slices"
	"strconv"

	"github.com/bowerbird-si/laravel-go-crawler-detect"
	"go.laravel.com/config"
)

// Config configures the CrawlerDetect instance installed by the PHP
// LaravelCrawlerDetectServiceProvider and the Go adapter's request middleware.
// For example, set ExtraHeaders to []string{"X-App-Agent"} in a [New] callback.
type Config struct {
	// MaxInputBytes limits the direct or derived agent, including separators.
	// CRAWLER_DETECT_MAX_INPUT_BYTES defaults to crawlerdetect.DefaultMaxInputBytes.
	MaxInputBytes int
	// MaxHeaders limits the header keys read when deriving an agent.
	// CRAWLER_DETECT_MAX_HEADERS defaults to crawlerdetect.DefaultMaxHeaders.
	MaxHeaders int
	// MaxHeaderValues limits the values per header key.
	// CRAWLER_DETECT_MAX_HEADER_VALUES defaults to crawlerdetect.DefaultMaxHeaderValues.
	MaxHeaderValues int
	// ExtraCrawlers extends the signatures returned by PHP's Crawlers::getAll().
	ExtraCrawlers []string
	// ExtraExclusions extends the exclusions returned by PHP's Exclusions::getAll().
	ExtraExclusions []string
	// ExtraHeaders extends the names returned by PHP's CrawlerDetect::getUaHttpHeaders().
	ExtraHeaders []string
	// AttachGlobal makes PHP's Request::crawler() behavior available through
	// [Middleware] on all routes. CRAWLER_DETECT_ATTACH_GLOBAL defaults to true.
	AttachGlobal bool
}

// DefaultConfig returns the bundled CrawlerDetect settings with Go input limits
// and global request middleware enabled.
func DefaultConfig() Config {
	return Config{
		MaxInputBytes:   crawlerdetect.DefaultMaxInputBytes,
		MaxHeaders:      crawlerdetect.DefaultMaxHeaders,
		MaxHeaderValues: crawlerdetect.DefaultMaxHeaderValues,
		AttachGlobal:    true,
	}
}

// Clone returns an independent copy of the adapter configuration.
func (c Config) Clone() Config {
	c.ExtraCrawlers = slices.Clone(c.ExtraCrawlers)
	c.ExtraExclusions = slices.Clone(c.ExtraExclusions)
	c.ExtraHeaders = slices.Clone(c.ExtraHeaders)
	return c
}

// Validate checks the detector limits, header names and signature patterns used
// to construct the Go counterpart of PHP's CrawlerDetect.
func (c Config) Validate() error {
	_, err := c.detector()
	return err
}

func (c Config) detector() (*crawlerdetect.Detector, error) {
	return crawlerdetect.NewDetector(
		crawlerdetect.WithMaxInputBytes(c.MaxInputBytes),
		crawlerdetect.WithMaxHeaders(c.MaxHeaders),
		crawlerdetect.WithMaxHeaderValues(c.MaxHeaderValues),
		crawlerdetect.WithExtraCrawlers(c.ExtraCrawlers...),
		crawlerdetect.WithExtraExclusions(c.ExtraExclusions...),
		crawlerdetect.WithExtraHeaders(c.ExtraHeaders...),
	)
}

func (c *Config) readFrom(env *config.Env) {
	c.MaxInputBytes = env.Value("CRAWLER_DETECT_MAX_INPUT_BYTES", c.MaxInputBytes, positiveInt)
	c.MaxHeaders = env.Value("CRAWLER_DETECT_MAX_HEADERS", c.MaxHeaders, positiveInt)
	c.MaxHeaderValues = env.Value("CRAWLER_DETECT_MAX_HEADER_VALUES", c.MaxHeaderValues, positiveInt)
	c.AttachGlobal = env.Bool("CRAWLER_DETECT_ATTACH_GLOBAL", c.AttachGlobal)
}

func positiveInt(raw string) (int, error) {
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 0, errors.New("isn't a positive whole number")
	}
	return n, nil
}
