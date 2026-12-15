# Cookbook

Add crawler checks to a Laravel for Go application with route middleware, conditional analytics writes, forwarded headers, and application-specific signatures.

Register `laravelcrawlerdetect.New()` as shown in [Getting started](getting-started.md). The recipes use the default global request middleware. The [cookbook tests](../laravelcrawlerdetect/cookbook_test.go) exercise each recipe through the app router.

## Block crawlers with a custom response

Use a route-level denial on a page that crawlers should skip. Assign `registerMembers` to `laravel.Options.Routes.Bare`. Import `net/http`, `go.laravel.com/config`, `go.laravel.com/routing`, `go.laravel.com/web`, and both packages in this module.

```go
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
```

A request from `Googlebot/2.1` receives HTTP 403 and `Crawler access denied: Googlebot`. A browser request receives `Welcome`. Treat the response as plain text because the match can contain client input. Header limit failures produce HTTP 431 before `OnCrawler` runs.

## Skip analytics writes for crawlers

Keep the page available to crawlers while excluding their visits from analytics. Mount `trackedPage(recordVisit, logCrawler)` with `route.Get` on a bare route and pass your own visit writer and log function. The same placement works for optional session writes you control. Import `go.laravel.com/web` and `laravelcrawlerdetect`.

```go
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
```

Both requests receive `Welcome`. A crawler match such as `Googlebot` goes to the logging branch, and only the browser visit calls `recordVisit`. Keep authentication and required session behavior outside this check. Use `CheckRequest` when analytics needs a separate policy for over-limit headers.

## Detect crawler headers behind a proxy

Forward `User-Agent`, `From`, and `Sec-CH-UA` under their original names at your reverse proxy if you want the app to classify all three. Mount `agentReport` with `route.Get("/agent", agentReport)` as a diagnostic route. Import `fmt`, `go.laravel.com/web`, and `laravelcrawlerdetect`.

```go
func agentReport(r *web.Request) *web.Response {
	result, err := laravelcrawlerdetect.CheckRequest(r)
	if err != nil {
		return web.Fail(err)
	}
	return web.Text(fmt.Sprintf("crawler=%t match=%s", result.Crawler, result.Match))
}
```

With a browser User-Agent, `From: bingbot(at)example.test` yields `crawler=true match=bingbot`. A `Sec-CH-UA` value containing `"HeadlessChrome";v="129"` yields `crawler=true match=Headless`. `Http-From` is ignored with the bundled header list. A client can supply these values, so use the result as a classification hint.

## Extend signatures and exclusions

Classify a scheduled indexer using an app-specific header while letting its interactive client through. Replace the default package registration with `laravelcrawlerdetect.New(configureIndexer)` and reuse the previous recipe's route.

```go
func configureIndexer(cfg *laravelcrawlerdetect.Config) {
	cfg.ExtraCrawlers = []string{"ExampleIndexer"}
	cfg.ExtraExclusions = []string{"ExampleIndexerUI"}
	cfg.ExtraHeaders = []string{"X-Index-Agent"}
}
```

`X-Index-Agent: ExampleIndexer/2.0` yields `crawler=true match=ExampleIndexer`. `ExampleIndexerUI/2.0` is excluded before crawler matching. The built-in patterns still recognize `Googlebot/2.1`. Use the [configuration reference](configuration.md) for pattern limits and errors.
