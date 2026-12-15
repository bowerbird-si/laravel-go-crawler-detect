package laravelcrawlerdetect_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/bowerbird-si/laravel-go-crawler-detect"
	"github.com/bowerbird-si/laravel-go-crawler-detect/laravelcrawlerdetect"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

func registerMembers(route *routing.Router, _ *config.Config) {
	route.Get("/members", func(*web.Request) *web.Response {
		return web.Text("Welcome")
	}).Middleware(laravelcrawlerdetect.BlockCrawlers{
		OnCrawler: func(_ *web.Request, res crawlerdetect.Result) *web.Response {
			return web.Text("Crawler access denied: " + res.Match).
				WithStatus(http.StatusForbidden)
		},
	})
}

func TestCookbookBlockCrawlers(t *testing.T) {
	opts := options(nil, laravelcrawlerdetect.New())
	opts.Routes.Bare = registerMembers
	app := boot(t, opts)

	for _, tc := range []struct {
		agent  string
		status int
		body   string
	}{
		{botAgent, http.StatusForbidden, "Crawler access denied: Googlebot"},
		{humanAgent, http.StatusOK, "Welcome"},
	} {
		w := get(app, "/members", http.Header{"User-Agent": {tc.agent}})
		if w.Code != tc.status || w.Body.String() != tc.body {
			t.Errorf("agent %q: HTTP %d %q, want %d %q", tc.agent, w.Code, w.Body, tc.status, tc.body)
		}
	}
}

func trackedPage(recordVisit, logCrawler func(string)) func(*web.Request) *web.Response {
	return func(r *web.Request) *web.Response {
		if laravelcrawlerdetect.RequestIsCrawler(r) {
			logCrawler(laravelcrawlerdetect.GetMatches(r))
		} else {
			recordVisit(r.URL.Path)
		}
		return web.Text("Welcome")
	}
}

func TestCookbookSkipCrawlerWrites(t *testing.T) {
	visits, crawlers := make(chan string, 2), make(chan string, 2)
	opts := options(nil, laravelcrawlerdetect.New())
	opts.Routes.Bare = func(route *routing.Router, _ *config.Config) {
		route.Get("/", trackedPage(
			func(path string) { visits <- path },
			func(match string) { crawlers <- match },
		))
	}
	app := boot(t, opts)
	for _, agent := range []string{botAgent, humanAgent} {
		w := get(app, "/", http.Header{"User-Agent": {agent}})
		if w.Code != http.StatusOK || w.Body.String() != "Welcome" {
			t.Fatalf("agent %q: HTTP %d %q", agent, w.Code, w.Body)
		}
	}
	if len(crawlers) != 1 || len(visits) != 1 {
		t.Fatalf("got %d crawler logs and %d writes, want one each", len(crawlers), len(visits))
	}
	if match, path := <-crawlers, <-visits; match != "Googlebot" || path != "/" {
		t.Errorf("logged match %q and wrote visit to %q, want Googlebot and /", match, path)
	}
}

func agentReport(r *web.Request) *web.Response {
	result, err := laravelcrawlerdetect.CheckRequest(r)
	if err != nil {
		return web.Fail(err)
	}
	return web.Text(fmt.Sprintf("crawler=%t match=%s", result.Crawler, result.Match))
}

func TestCookbookProxyHeaders(t *testing.T) {
	opts := options(nil, laravelcrawlerdetect.New())
	opts.Routes.Bare = func(route *routing.Router, _ *config.Config) {
		route.Get("/agent", agentReport)
	}
	app := boot(t, opts)
	for _, tc := range []struct {
		name, value, body string
	}{
		{"From", "bingbot(at)example.test", "crawler=true match=bingbot"},
		{"Sec-CH-UA", "\"HeadlessChrome\";v=\"129\"", "crawler=true match=Headless"},
		{"Http-From", "bingbot(at)example.test", "crawler=false match="},
	} {
		w := get(app, "/agent", http.Header{"User-Agent": {humanAgent}, tc.name: {tc.value}})
		if w.Code != http.StatusOK || w.Body.String() != tc.body {
			t.Errorf("%s: HTTP %d %q, want 200 %q", tc.name, w.Code, w.Body, tc.body)
		}
	}
}

func configureIndexer(cfg *laravelcrawlerdetect.Config) {
	cfg.ExtraCrawlers = []string{"ExampleIndexer"}
	cfg.ExtraExclusions = []string{"ExampleIndexerUI"}
	cfg.ExtraHeaders = []string{"X-Index-Agent"}
}

func TestCookbookExtendPatterns(t *testing.T) {
	opts := options(nil, laravelcrawlerdetect.New(configureIndexer))
	opts.Routes.Bare = func(route *routing.Router, _ *config.Config) {
		route.Get("/agent", agentReport)
	}
	app := boot(t, opts)
	for _, tc := range []struct{ header, agent, body string }{
		{"X-Index-Agent", "ExampleIndexer/2.0", "crawler=true match=ExampleIndexer"},
		{"X-Index-Agent", "ExampleIndexerUI/2.0", "crawler=false match="},
		{"User-Agent", "Googlebot/2.1", "crawler=true match=Googlebot"},
	} {
		w := get(app, "/agent", http.Header{tc.header: {tc.agent}})
		if w.Code != http.StatusOK || w.Body.String() != tc.body {
			t.Errorf("%s %q: HTTP %d %q, want 200 %q", tc.header, tc.agent, w.Code, w.Body, tc.body)
		}
	}
}
