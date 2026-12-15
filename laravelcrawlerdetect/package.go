package laravelcrawlerdetect

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"runtime"
	"slices"
	"sync"
	"weak"

	"github.com/bowerbird-si/laravel-go-crawler-detect"
	laravel "go.laravel.com"
	"go.laravel.com/web"
)

// Package is the Go counterpart of PHP's LaravelCrawlerDetectServiceProvider.
// Its zero value installs the defaults.
type Package struct {
	configure []func(cfg *Config)
}

// New creates a [Package], the counterpart of PHP's
// LaravelCrawlerDetectServiceProvider. Install New() in laravel.Options.Packages.
// Configure callbacks run in order after the environment is read.
func New(configure ...func(cfg *Config)) *Package {
	return &Package{configure: slices.Clone(configure)}
}

// Laravel registers packages sequentially. Track each successful registration
// for the registrar's lifetime without retaining the registrar or application.
var registered sync.Map // weak.Pointer[laravel.Registrar] -> struct{}

// Register installs the application singleton as PHP's
// LaravelCrawlerDetectServiceProvider::register() does. It also installs the
// is_crawler template helper and optionally the request middleware. The first
// successful registration on a registrar takes precedence.
func (p *Package) Register(app *laravel.Registrar) error {
	if p == nil {
		return errors.New("laravelcrawlerdetect: package is nil")
	}
	if app == nil || app.Env() == nil {
		return errors.New("laravelcrawlerdetect: registrar is uninitialized")
	}
	key := weak.Make(app)
	if _, ok := registered.Load(key); ok {
		return nil
	}

	cfg := DefaultConfig()
	cfg.readFrom(app.Env())
	if err := app.Env().Err(); err != nil {
		return fmt.Errorf("laravelcrawlerdetect: %w", err)
	}
	for _, configure := range p.configure {
		if configure != nil {
			configure(&cfg)
		}
	}
	detector, err := cfg.detector()
	if err != nil {
		return fmt.Errorf("laravelcrawlerdetect: %w", err)
	}
	app.Services(&Service{detector: detector, config: cfg.Clone()})
	if cfg.AttachGlobal {
		app.Middleware(func(m *laravel.Middleware) {
			m.Global.Prepend(Middleware{})
		})
	}
	app.ViewFuncs(func(ctx context.Context) template.FuncMap {
		return template.FuncMap{
			"is_crawler": func(args ...string) bool { return IsCrawler(ctx, args...) },
		}
	})
	registered.Store(key, struct{}{})
	runtime.AddCleanup(app, func(key weak.Pointer[laravel.Registrar]) {
		registered.Delete(key)
	}, key)
	return nil
}

// Service holds the immutable application singleton corresponding to the
// CrawlerDetect binding and LaravelCrawlerDetect alias in PHP.
type Service struct {
	detector *crawlerdetect.Detector
	config   Config
}

// Detector returns the immutable matcher behind PHP's CrawlerDetect binding.
func (s *Service) Detector() *crawlerdetect.Detector { return s.detector }

// Config returns a copy of the settings used to build the CrawlerDetect binding.
func (s *Service) Config() Config { return s.config.Clone() }

// IsCrawler classifies an explicit agent as PHP's Crawler::isCrawler($agent) does.
func (s *Service) IsCrawler(userAgent string) bool { return s.detector.IsCrawler(userAgent) }

// Check evaluates an explicit agent like PHP's Crawler::isCrawler($agent) and
// returns its match and any input limit error.
func (s *Service) Check(userAgent string) (crawlerdetect.Result, error) {
	return s.detector.Check(userAgent)
}

// CheckRequest evaluates the headers using this service's detector, as in PHP's
// Request::isCrawler(). It records the match when request middleware is active.
func (s *Service) CheckRequest(r *web.Request) (crawlerdetect.Result, error) {
	return checkRequest(r, s.detector)
}

// ForRequest resolves PHP's Request::crawler() using this service's detector.
func (s *Service) ForRequest(r *web.Request) (*crawlerdetect.CrawlerDetect, error) {
	return forRequest(r, s.detector)
}

// From returns the CrawlerDetect singleton, like resolving CrawlerDetect::class
// from the PHP container. It panics when ctx lacks the registered service.
func From(ctx context.Context) *Service { return laravel.ServicesOf[*Service](ctx) }

// Lookup checks whether ctx carries the CrawlerDetect binding and returns it
// when available, like checking the PHP container before resolving the binding.
func Lookup(ctx context.Context) (svc *Service, ok bool) {
	// ServicesOf panics when the application scope or service is absent.
	defer func() {
		if recover() != nil {
			svc, ok = nil, false
		}
	}()
	svc = From(ctx)
	return svc, svc != nil
}

// DetectorFrom returns the immutable matcher behind PHP's CrawlerDetect binding.
// Like [From], it requires a registered service.
func DetectorFrom(ctx context.Context) *crawlerdetect.Detector { return From(ctx).Detector() }

// ConfigFrom returns a copy of the settings used to build the CrawlerDetect
// binding. Like [From], it requires a registered service.
func ConfigFrom(ctx context.Context) Config { return From(ctx).Config() }

func appDetector(ctx context.Context) *crawlerdetect.Detector {
	if svc, ok := Lookup(ctx); ok {
		return svc.detector
	}
	return crawlerdetect.Default()
}
