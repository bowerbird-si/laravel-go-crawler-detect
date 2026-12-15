package laravelcrawlerdetect_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/bowerbird-si/laravel-go-crawler-detect"
	"github.com/bowerbird-si/laravel-go-crawler-detect/laravelcrawlerdetect"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

const (
	botAgent   = "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)"
	humanAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/91.0.4472.124 Safari/537.36"
)

func options(env map[string]string, packages ...laravel.Package) laravel.Options {
	values := map[string]string{"APP_ENV": "testing"}
	maps.Copy(values, env)
	return laravel.Options{
		Env:      config.NewEnv(values),
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Packages: packages,
	}
}

func boot(t *testing.T, opts laravel.Options) *laravel.App {
	t.Helper()
	app, err := laravel.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Close(); err != nil {
			t.Error(err)
		}
	})
	return app
}

func get(app *laravel.App, path string, headers http.Header) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.Header = headers
	w := httptest.NewRecorder()
	app.ServeHTTP(w, r)
	return w
}

func TestRegistrationAndConfiguration(t *testing.T) {
	t.Parallel()
	crawlers := []string{"ExampleIndexer"}
	exclusions := []string{"ExampleIndexerUI"}
	headers := []string{"X-Index-Agent"}
	calls := 0
	pkg := laravelcrawlerdetect.New(nil, func(c *laravelcrawlerdetect.Config) {
		calls++
		if c.MaxInputBytes != 128 || c.MaxHeaders != 8 || c.MaxHeaderValues != 2 || c.AttachGlobal {
			t.Fatalf("configuration before callback = %+v", c)
		}
		c.MaxInputBytes++
		c.ExtraCrawlers, c.ExtraExclusions, c.ExtraHeaders = crawlers, exclusions, headers
	})
	opts := options(map[string]string{
		"CRAWLER_DETECT_MAX_INPUT_BYTES":   "128",
		"CRAWLER_DETECT_MAX_HEADERS":       "8",
		"CRAWLER_DETECT_MAX_HEADER_VALUES": "2",
		"CRAWLER_DETECT_ATTACH_GLOBAL":     "off",
	}, pkg, pkg, laravelcrawlerdetect.New())
	opts.Register = pkg.Register
	app := boot(t, opts)
	ctx := app.Context(t.Context())
	service, ok := laravelcrawlerdetect.Lookup(ctx)
	if !ok || service != laravelcrawlerdetect.From(ctx) ||
		service.Detector() != laravelcrawlerdetect.DetectorFrom(ctx) || calls != 1 {
		t.Fatalf("singleton registration failed: service=%v, found=%t, callbacks=%d", service, ok, calls)
	}
	cfg := laravelcrawlerdetect.ConfigFrom(ctx)
	if cfg.MaxInputBytes != 129 || cfg.MaxHeaders != 8 || cfg.MaxHeaderValues != 2 || cfg.AttachGlobal {
		t.Fatalf("registered configuration = %+v", cfg)
	}
	crawlers[0], exclusions[0], headers[0] = "Changed", "Changed", "Changed"
	cfg.ExtraCrawlers[0], cfg.ExtraExclusions[0], cfg.ExtraHeaders[0] = "Other", "Other", "Other"
	if got := service.Config(); got.ExtraCrawlers[0] != "ExampleIndexer" ||
		got.ExtraExclusions[0] != "ExampleIndexerUI" || got.ExtraHeaders[0] != "X-Index-Agent" {
		t.Fatalf("service settings were mutated: %+v", got)
	}
	if !service.IsCrawler("ExampleIndexer") || service.IsCrawler("ExampleIndexerUI") ||
		!slices.Contains(laravelcrawlerdetect.GetUAHTTPHeaders(ctx), "HTTP_X_INDEX_AGENT") {
		t.Fatal("configured crawler, exclusion, or header was not installed")
	}
	second := boot(t, options(nil, &laravelcrawlerdetect.Package{}))
	if got := laravelcrawlerdetect.From(second.Context(t.Context())); got == service {
		t.Fatal("two applications share a service")
	}
}

func TestInvalidConfiguration(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		key, value string
	}{
		{"CRAWLER_DETECT_MAX_INPUT_BYTES", "not-an-int"},
		{"CRAWLER_DETECT_MAX_HEADERS", "0"},
		{"CRAWLER_DETECT_MAX_HEADER_VALUES", "-1"},
		{"CRAWLER_DETECT_ATTACH_GLOBAL", "sometimes"},
	} {
		t.Run(tc.key, func(t *testing.T) {
			app, err := laravel.New(options(map[string]string{tc.key: tc.value}, laravelcrawlerdetect.New()))
			if err == nil {
				_ = app.Close()
				t.Fatal("invalid environment value allowed application to boot")
			}
			if !strings.Contains(err.Error(), tc.key) && !errors.Is(err, crawlerdetect.ErrInvalidConfig) {
				t.Fatalf("unexpected boot failure: %v", err)
			}
		})
	}
	cfg := laravelcrawlerdetect.DefaultConfig()
	cfg.ExtraCrawlers = []string{"["}
	if err := cfg.Validate(); !errors.Is(err, crawlerdetect.ErrInvalidPattern) {
		t.Fatalf("Validate() = %v, want ErrInvalidPattern", err)
	}
	if err := (*laravelcrawlerdetect.Package)(nil).Register(nil); err == nil {
		t.Fatal("nil package registered successfully")
	}
	if err := laravelcrawlerdetect.New().Register(nil); err == nil {
		t.Fatal("nil registrar accepted registration")
	}
}

func TestFacadeAgentsAndFallback(t *testing.T) {
	t.Parallel()
	pkg := laravelcrawlerdetect.New()
	app := boot(t, options(nil, pkg))
	empty := boot(t, options(nil))
	for _, ctx := range []context.Context{t.Context(), empty.Context(t.Context())} {
		if _, ok := laravelcrawlerdetect.Lookup(ctx); ok {
			t.Fatal("unregistered service found")
		}
	}
	for _, ctx := range []context.Context{t.Context(), app.Context(t.Context())} {
		for _, agent := range []string{botAgent, "bingbot/2.0", "YandexBot/3.0"} {
			if !laravelcrawlerdetect.IsCrawler(ctx, agent) {
				t.Errorf("crawler was missed: %q", agent)
			}
		}
		for _, agent := range []string{humanAgent, "Mozilla/5.0 (iPhone; CPU iPhone OS 17_4 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148"} {
			if laravelcrawlerdetect.IsCrawler(ctx, agent) {
				t.Errorf("device was classified as a crawler: %q", agent)
			}
		}
		got, err := laravelcrawlerdetect.Check(ctx, botAgent)
		if err != nil || !got.Crawler || got.Match != "Googlebot" || got.UserAgent != botAgent {
			t.Errorf("Check() = %+v, %v", got, err)
		}
		if laravelcrawlerdetect.IsCrawler(ctx) || laravelcrawlerdetect.GetMatches(ctx) != "" ||
			laravelcrawlerdetect.GetUserAgent(ctx) != "" {
			t.Error("facade outside an HTTP request retained state")
		}
	}
	r := web.NewRequest(httptest.NewRequest(http.MethodGet, "/", nil))
	r.Header.Set("From", botAgent)
	if !laravelcrawlerdetect.IsCrawler(r) {
		t.Fatal("fallback failed for a standalone request")
	}
	defer func() {
		if recover() == nil {
			t.Error("From did not panic for an unregistered context")
		}
	}()
	laravelcrawlerdetect.From(t.Context())
}

func TestRequestMacroHeaders(t *testing.T) {
	t.Parallel()
	opts := options(nil, laravelcrawlerdetect.New())
	opts.Routes.Bare = func(route *routing.Router, _ *config.Config) {
		route.Get("/", func(r *web.Request) *web.Response {
			session, err := laravelcrawlerdetect.ForRequest(r)
			if err != nil {
				return web.Fail(err)
			}
			if !laravelcrawlerdetect.RequestIsCrawler(r) || session.GetMatches() != "Googlebot" ||
				laravelcrawlerdetect.GetMatches(r.Context()) != "Googlebot" {
				return web.Text("missing crawler match").WithStatus(500)
			}
			return web.Text(laravelcrawlerdetect.GetUserAgent(r.Context()))
		})
	}
	app := boot(t, opts)
	for _, name := range []string{"User-Agent", "From", "Sec-CH-UA"} {
		w := get(app, "/", http.Header{name: {botAgent}})
		if w.Code != http.StatusOK || w.Body.String() != botAgent+" " {
			t.Errorf("%s: status=%d, body=%q", name, w.Code, w.Body)
		}
	}
}

func TestRequestMacroIsolation(t *testing.T) {
	t.Parallel()
	opts := options(nil, laravelcrawlerdetect.New())
	var sessions sync.Map
	opts.Routes.Bare = func(route *routing.Router, _ *config.Config) {
		route.Get("/", func(r *web.Request) *web.Response {
			first, err := laravelcrawlerdetect.ForRequest(r)
			if err != nil {
				return web.Fail(err)
			}
			second, err := laravelcrawlerdetect.From(r).ForRequest(r)
			if err != nil {
				return web.Fail(err)
			}
			if _, seen := sessions.LoadOrStore(first, true); seen || first != second || first.GetMatches() != "" {
				return web.Text("session identity leaked or reset").WithStatus(500)
			}
			bot := r.UserAgent() == botAgent
			if laravelcrawlerdetect.RequestIsCrawler(r) != bot {
				return web.Text("incorrect header classification").WithStatus(500)
			}
			if laravelcrawlerdetect.RequestIsCrawler(r, humanAgent) ||
				!laravelcrawlerdetect.RequestIsCrawler(r, botAgent) ||
				first.GetMatches() != "Googlebot" ||
				!laravelcrawlerdetect.IsCrawler(r.Context(), botAgent) ||
				first.GetUserAgent() != r.UserAgent()+" " {
				return web.Text("override did not preserve the request agent and match").WithStatus(500)
			}
			if laravelcrawlerdetect.RequestIsCrawler(r) != bot {
				return web.Text("override persisted").WithStatus(500)
			}
			return web.Text("ok")
		})
	}
	app := boot(t, opts)
	for i := range 12 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			agent := humanAgent
			if i%2 == 0 {
				agent = botAgent
			}
			// A client-supplied request ID must not identify the session.
			w := get(app, "/", http.Header{"User-Agent": {agent}, web.RequestIDHeader: {"shared-id"}})
			if w.Code != http.StatusOK {
				t.Fatalf("status=%d, body=%q", w.Code, w.Body)
			}
			ctx := app.Context(t.Context())
			svc := laravelcrawlerdetect.From(ctx)
			if fresh := svc.Detector().NewSession(); fresh.IsCrawler() || fresh.GetMatches() != "" ||
				laravelcrawlerdetect.IsCrawler(ctx) || laravelcrawlerdetect.GetMatches(ctx) != "" {
				t.Error("request changed shared detector state")
			}
		})
	}
}

func TestMiddlewareDefersHeaderDerivationAndMatching(t *testing.T) {
	t.Parallel()
	r := web.NewRequest(httptest.NewRequest(http.MethodGet, "/", nil))
	r.Header.Set("User-Agent", strings.Repeat("x", crawlerdetect.DefaultMaxInputBytes))
	middleware := laravelcrawlerdetect.Middleware{}
	middleware.Handle(r, func(first *web.Request) *web.Response {
		if _, err := laravelcrawlerdetect.CheckRequest(first); !errors.Is(err, crawlerdetect.ErrInputTooLong) {
			t.Errorf("CheckRequest oversized agent error = %v", err)
		}
		first.Header = http.Header{"User-Agent": {botAgent}}
		s, err := laravelcrawlerdetect.ForRequest(first)
		if err != nil || s.GetUserAgent() != botAgent+" " || s.GetMatches() != "" {
			t.Fatalf("ForRequest did not initialize lazily: %v", err)
		}
		result, err := laravelcrawlerdetect.CheckRequest(first)
		if err != nil || !result.Crawler || s.GetMatches() != "Googlebot" {
			t.Fatalf("CheckRequest did not update the lazy session: %+v, %v", result, err)
		}

		// A new framework request gets a fresh session even if its parent
		// context came from a request that is still in flight.
		raw := httptest.NewRequestWithContext(first.Context(), http.MethodGet, "/", nil)
		middleware.Handle(web.NewRequest(raw), func(second *web.Request) *web.Response {
			fresh, err := laravelcrawlerdetect.ForRequest(second)
			if err != nil || fresh == s || fresh.GetMatches() != "" || fresh.GetUserAgent() != "" {
				t.Errorf("new request inherited a live session: %v", err)
			}
			return web.Text("ok")
		})
		return web.Text("ok")
	})
}

func TestRouteMiddlewarePreservesSessionAcrossDerivedContext(t *testing.T) {
	t.Parallel()
	opts := options(nil, laravelcrawlerdetect.New(func(cfg *laravelcrawlerdetect.Config) {
		cfg.AttachGlobal = false
	}))
	opts.Routes.Bare = func(route *routing.Router, _ *config.Config) {
		route.Get("/derived", func(r *web.Request) *web.Response {
			if !laravelcrawlerdetect.RequestIsCrawler(r, botAgent) {
				return web.Text("initial match failed").WithStatus(500)
			}
			first, err := laravelcrawlerdetect.ForRequest(r)
			if err != nil {
				return web.Fail(err)
			}
			ctx, cancel := context.WithCancel(r.Context())
			defer cancel()
			wrapped := r.WithContext(ctx)
			second, err := laravelcrawlerdetect.ForRequest(wrapped)
			if err != nil || second != first {
				return web.Text("derived context lost session identity").WithStatus(500)
			}
			if laravelcrawlerdetect.GetMatches(wrapped) != "Googlebot" ||
				laravelcrawlerdetect.GetMatches(wrapped.Context()) != "Googlebot" {
				return web.Text("derived context lost match state").WithStatus(500)
			}
			return web.Text("ok")
		}).Middleware(laravelcrawlerdetect.Middleware{})
	}
	app := boot(t, opts)
	rec := get(app, "/derived", http.Header{"User-Agent": {humanAgent}})
	if rec.Code != http.StatusOK || rec.Body.String() != "ok" {
		t.Fatalf("derived context response = %d %q", rec.Code, rec.Body.String())
	}
}

func TestRoutedChildRequestDoesNotInheritParentSession(t *testing.T) {
	t.Parallel()
	// Child app with AttachGlobal=false exercises routed dispatch where child
	// middleware does not overwrite an inherited context value.
	childOpts := options(nil, laravelcrawlerdetect.New(func(cfg *laravelcrawlerdetect.Config) {
		cfg.AttachGlobal = false
	}))
	childOpts.Routes.Bare = func(route *routing.Router, _ *config.Config) {
		route.Get("/child", func(r *web.Request) *web.Response {
			if laravelcrawlerdetect.RequestIsCrawler(r) ||
				laravelcrawlerdetect.IsCrawler(r.Context()) ||
				laravelcrawlerdetect.GetMatches(r) != "" ||
				laravelcrawlerdetect.GetMatches(r.Context()) != "" ||
				laravelcrawlerdetect.GetUserAgent(r.Context()) != "" {
				return web.Text("routed child inherited parent session").WithStatus(500)
			}
			return web.Text("child-ok")
		})
	}
	childApp := boot(t, childOpts)

	parentOpts := options(nil, laravelcrawlerdetect.New())
	parentOpts.Routes.Bare = func(route *routing.Router, _ *config.Config) {
		route.Get("/parent", func(r *web.Request) *web.Response {
			parentSession, err := laravelcrawlerdetect.ForRequest(r)
			if err != nil || !laravelcrawlerdetect.RequestIsCrawler(r) || laravelcrawlerdetect.GetMatches(r) != "Googlebot" {
				return web.Text("parent setup failed").WithStatus(500)
			}
			childReq := httptest.NewRequestWithContext(r.Context(), http.MethodGet, "/child", nil)
			childReq.Header.Set("User-Agent", humanAgent)
			childRec := httptest.NewRecorder()
			childApp.ServeHTTP(childRec, childReq)
			if childRec.Code != http.StatusOK || childRec.Body.String() != "child-ok" {
				return web.Text("child failed: " + childRec.Body.String()).WithStatus(500)
			}
			after, err := laravelcrawlerdetect.ForRequest(r)
			if err != nil || after != parentSession || laravelcrawlerdetect.GetMatches(r) != "Googlebot" {
				return web.Text("parent session changed after child dispatch").WithStatus(500)
			}
			return web.Text("parent-ok")
		})
	}
	parentApp := boot(t, parentOpts)
	rec := get(parentApp, "/parent", http.Header{"User-Agent": {botAgent}})
	if rec.Code != http.StatusOK || rec.Body.String() != "parent-ok" {
		t.Fatalf("parent response = %d %q", rec.Code, rec.Body.String())
	}
}

func TestConcurrentFirstAccessOnOneRequest(t *testing.T) {
	t.Parallel()
	r := web.NewRequest(httptest.NewRequest(http.MethodGet, "/", nil))
	r.Header.Set("User-Agent", botAgent)
	laravelcrawlerdetect.Middleware{}.Handle(r, func(r *web.Request) *web.Response {
		sessions := make(chan *crawlerdetect.CrawlerDetect, 16)
		var workers sync.WaitGroup
		for range cap(sessions) {
			workers.Go(func() {
				s, err := laravelcrawlerdetect.ForRequest(r)
				if err != nil || !laravelcrawlerdetect.RequestIsCrawler(r) ||
					laravelcrawlerdetect.GetMatches(r.Context()) != "Googlebot" {
					t.Errorf("concurrent classification failed: %v", err)
				}
				sessions <- s
			})
		}
		workers.Wait()
		close(sessions)
		first := <-sessions
		for s := range sessions {
			if s != first {
				t.Error("concurrent access returned a different session")
			}
		}
		return web.Text("ok")
	})
}

type middlewareFunc func(*web.Request, web.Next) *web.Response

func (m middlewareFunc) Handle(r *web.Request, next web.Next) *web.Response { return m(r, next) }

func TestMiddlewareReentryAndRouteOverride(t *testing.T) {
	t.Parallel()
	override, err := crawlerdetect.NewDetector(crawlerdetect.WithExtraCrawlers("ExampleIndexer"))
	if err != nil {
		t.Fatal(err)
	}
	type globalSessionKey struct{}
	opts := options(nil, laravelcrawlerdetect.New())
	opts.Middleware = func(m *laravel.Middleware, _ *config.Config) {
		m.Global.Append(middlewareFunc(func(r *web.Request, next web.Next) *web.Response {
			s, err := laravelcrawlerdetect.ForRequest(r)
			if err != nil {
				return web.Fail(err)
			}
			if s.GetMatches() != "" || !laravelcrawlerdetect.RequestIsCrawler(r, botAgent) {
				return web.Text("global middleware evaluated before a query").WithStatus(500)
			}
			return next(r.WithContext(context.WithValue(r.Context(), globalSessionKey{}, s)))
		}))
	}
	opts.Routes.Bare = func(route *routing.Router, _ *config.Config) {
		route.Get("/reentry", func(r *web.Request) *web.Response {
			s, err := laravelcrawlerdetect.ForRequest(r)
			if err != nil || s != r.Value(globalSessionKey{}) || s.GetMatches() != "Googlebot" {
				return web.Text("global session was reset").WithStatus(500)
			}
			return web.Text("ok")
		}).Middleware(laravelcrawlerdetect.Middleware{})
		route.Get("/override", func(r *web.Request) *web.Response {
			s, err := laravelcrawlerdetect.ForRequest(r)
			if err != nil || s == r.Value(globalSessionKey{}) || s.GetMatches() != "" ||
				!laravelcrawlerdetect.RequestIsCrawler(r) ||
				laravelcrawlerdetect.GetMatches(r.Context()) != "ExampleIndexer" ||
				laravelcrawlerdetect.From(r).IsCrawler("ExampleIndexer") {
				return web.Text("override was not isolated to its route").WithStatus(500)
			}
			return web.Text("ok")
		}).Middleware(laravelcrawlerdetect.Middleware{Detector: override}, laravelcrawlerdetect.Middleware{Detector: override})
	}
	app := boot(t, opts)
	for _, path := range []string{"/reentry", "/override"} {
		w := get(app, path, http.Header{"User-Agent": {"ExampleIndexer"}})
		if w.Code != http.StatusOK {
			t.Errorf("%s: status=%d, body=%q", path, w.Code, w.Body)
		}
	}
}

func TestGlobalAttachmentAndViewHelper(t *testing.T) {
	t.Parallel()
	for _, attach := range []bool{false, true} {
		t.Run(fmt.Sprint(attach), func(t *testing.T) {
			opts := options(map[string]string{"CRAWLER_DETECT_ATTACH_GLOBAL": fmt.Sprint(attach)}, laravelcrawlerdetect.New())
			opts.Views = fstest.MapFS{
				"index.html": {Data: []byte(`{{is_crawler}} {{is_crawler "Googlebot"}} {{is_crawler "Mozilla/5.0"}}`)},
			}
			render := func(r *web.Request) *web.Response {
				a, err := laravelcrawlerdetect.ForRequest(r)
				if err != nil {
					return web.Fail(err)
				}
				b, err := laravelcrawlerdetect.ForRequest(r)
				if err != nil {
					return web.Fail(err)
				}
				return web.View("index", nil).WithHeader("Shared-Session", fmt.Sprint(a == b))
			}
			opts.Routes.Bare = func(route *routing.Router, _ *config.Config) {
				route.Get("/", render)
				route.Get("/manual", render).Middleware(laravelcrawlerdetect.Middleware{})
			}
			app := boot(t, opts)
			for _, path := range []string{"/", "/manual"} {
				shared := fmt.Sprint(attach || path == "/manual")
				w := get(app, path, http.Header{"User-Agent": {botAgent}})
				if w.Code != http.StatusOK || w.Body.String() != shared+" true false" ||
					w.Header().Get("Shared-Session") != shared {
					t.Errorf("%s: status=%d, body=%q, headers=%v", path, w.Code, w.Body, w.Header())
				}
			}
		})
	}
}

func TestBlockCrawlers(t *testing.T) {
	t.Parallel()
	strict, err := crawlerdetect.NewDetector(
		crawlerdetect.WithMaxInputBytes(16), crawlerdetect.WithMaxHeaders(1), crawlerdetect.WithMaxHeaderValues(1),
		crawlerdetect.WithExtraCrawlers("ExampleIndexer"),
	)
	if err != nil {
		t.Fatal(err)
	}
	opts := options(nil, laravelcrawlerdetect.New())
	opts.Routes.Bare = func(route *routing.Router, _ *config.Config) {
		route = route.JSON()
		allow := func(*web.Request) *web.Response { return web.Text("allowed") }
		route.Get("/default", allow).Middleware(laravelcrawlerdetect.BlockCrawlers{})
		route.Get("/status", allow).Middleware(laravelcrawlerdetect.BlockCrawlers{Status: http.StatusTooManyRequests, Message: "slow down"})
		route.Get("/override", allow).Middleware(
			middlewareFunc(func(r *web.Request, next web.Next) *web.Response {
				s, err := laravelcrawlerdetect.ForRequest(r)
				if err != nil {
					return web.Fail(err)
				}
				// Changing the stored agent must not bypass header-based blocking.
				if r.UserAgent() == "ExampleIndexer" {
					agent := "browser"
					s.SetUserAgent(&agent)
				}
				return next(r)
			}),
			laravelcrawlerdetect.BlockCrawlers{Detector: strict, OnCrawler: func(r *web.Request, res crawlerdetect.Result) *web.Response {
				if !res.Crawler || res.Match != r.UserAgent() || res.UserAgent != r.UserAgent()+" " ||
					laravelcrawlerdetect.GetMatches(r) != res.Match {
					return web.Text("missing match in callback").WithStatus(500)
				}
				return web.Text("custom: " + res.Match).WithStatus(http.StatusTeapot)
			}},
		)
		route.Get("/stored", allow).Middleware(
			middlewareFunc(func(r *web.Request, next web.Next) *web.Response {
				s, err := laravelcrawlerdetect.ForRequest(r)
				if err != nil {
					return web.Fail(err)
				}
				agent := "browser"
				s.SetUserAgent(&agent)
				return next(r)
			}),
			laravelcrawlerdetect.BlockCrawlers{},
		)
	}
	app := boot(t, opts)
	for _, tc := range []struct {
		name, path string
		headers    http.Header
		status     int
		text       string
	}{
		{"human", "/default", http.Header{"User-Agent": {humanAgent}}, 200, "allowed"},
		{"bot", "/default", http.Header{"User-Agent": {botAgent}}, 403, "Crawler access is not allowed."},
		{"status and message", "/status", http.Header{"From": {botAgent}}, 429, "slow down"},
		{"override and callback", "/override", http.Header{"User-Agent": {"ExampleIndexer"}}, 418, "custom: ExampleIndexer"},
		{"ignore mutable agent", "/stored", http.Header{"User-Agent": {botAgent}}, 403, "Crawler access is not allowed."},
		{"byte limit", "/override", http.Header{"User-Agent": {strings.Repeat("x", 16)}}, 431, "exceed crawler detection limits"},
		{"key limit", "/override", http.Header{"User-Agent": {"Googlebot"}, "X-Extra": {"x"}}, 431, "exceed crawler detection limits"},
		{"value limit", "/override", http.Header{"From": {"Googlebot", "example"}}, 431, "exceed crawler detection limits"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			req.Header = tc.headers
			w := httptest.NewRecorder()
			app.ServeHTTP(w, req)
			if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.text) {
				t.Errorf("status=%d, body=%q, want status %d and %q", w.Code, w.Body, tc.status, tc.text)
			}
		})
	}
}
