# Getting started

Install the module, check a user-agent string in a Go program, then use the same detection rules in a Laravel for Go route.

Use Go 1.27 or later. The core uses the Go standard library. The adapter is tested with Laravel for Go v0.5.0.

## Install

```sh
go get github.com/bowerbird-si/laravel-go-crawler-detect
```

## Check a user agent

Save this program as `main.go` and run `go run .` in your module. It prints `true Googlebot`. The same check runs in the [core example](../example_test.go).

```go
package main

import (
	"fmt"

	"github.com/bowerbird-si/laravel-go-crawler-detect"
)

func main() {
	result, err := crawlerdetect.Check("Mozilla/5.0 (compatible; Googlebot/2.1)")
	if err != nil {
		panic(err)
	}
	fmt.Println(result.Crawler, result.Match)
}
```

Use `CheckHeaders(r.Header)` to classify a standard-library HTTP request and keep any limit error.

## Classify Laravel for Go requests

Register `laravelcrawlerdetect.New()` in `laravel.Options.Packages`. By default it installs request-state middleware globally. This example disables global attachment and mounts middleware where needed. It sends two local test requests and prints `200` and `403`. The [adapter example](../laravelcrawlerdetect/example_test.go) checks the same statuses.

```go
package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"

	"github.com/bowerbird-si/laravel-go-crawler-detect/laravelcrawlerdetect"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

func main() {
	app, err := laravel.New(laravel.Options{
		Env: config.NewEnv(map[string]string{"APP_ENV": "testing"}),
		Packages: []laravel.Package{laravelcrawlerdetect.New(func(cfg *laravelcrawlerdetect.Config) {
			cfg.AttachGlobal = false
		})},
		Routes: laravel.Routes{Bare: func(route *routing.Router, _ *config.Config) {
			route.Get("/", func(r *web.Request) *web.Response {
				return web.Text(fmt.Sprintf("crawler: %t", laravelcrawlerdetect.RequestIsCrawler(r)))
			}).Middleware(laravelcrawlerdetect.Middleware{})
			route.Get("/members", func(*web.Request) *web.Response {
				return web.Text("Welcome")
			}).Middleware(laravelcrawlerdetect.BlockCrawlers{})
		}},
	})
	if err != nil {
		panic(err)
	}
	defer app.Close()

	for _, path := range []string{"/", "/members"} {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Header.Set("User-Agent", "Googlebot")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		fmt.Println(w.Code)
	}
}
```

## Next

- [Configuration](configuration.md) covers limits and middleware placement.
- [Cookbook](cookbook.md) shows how to send a custom response and skip analytics writes.
