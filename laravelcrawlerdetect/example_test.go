package laravelcrawlerdetect_test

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

// Example installs the counterpart of PHP's LaravelCrawlerDetectServiceProvider
// and uses PHP's Request::isCrawler() behavior in a route.
func Example() {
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
	// Output:
	// 200
	// 403
}
