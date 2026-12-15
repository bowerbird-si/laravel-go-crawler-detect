package laravelcrawlerdetect_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/bowerbird-si/laravel-go-crawler-detect"
	"github.com/bowerbird-si/laravel-go-crawler-detect/laravelcrawlerdetect"
	"go.laravel.com/web"
)

type laravelFixtureInput struct {
	Fn            string
	Server        map[string]string
	UserAgent     *string           `json:"user_agent"`
	Primary       map[string]string `json:"primary_server"`
	Request1      map[string]string `json:"request_1_server"`
	Request2      map[string]string `json:"request_2_server"`
	OverrideAgent string            `json:"override_user_agent"`
}

type providerOutput struct {
	SingletonSameAsAlias bool   `json:"singleton_same_as_alias"`
	FacadeIsCrawler      bool   `json:"facade_is_crawler"`
	FacadeMatches        string `json:"facade_matches"`
	FacadeUserAgent      string `json:"facade_user_agent"`
	UAHTTPHeadersCount   int    `json:"ua_http_headers_count"`
}

type requestMacrosOutput struct {
	SharedInitial      bool    `json:"shared_initial"`
	SharedAfter        bool    `json:"shared_after"`
	DistinctFromShared bool    `json:"req1_not_same_as_shared"`
	CachedSameInstance bool    `json:"req1_cached_same_instance"`
	DistinctRequests   bool    `json:"req1_not_same_as_req2"`
	Req1Initial        bool    `json:"req1_initial"`
	Req1InitialMatch   *string `json:"req1_initial_matches"`
	Req1Override       bool    `json:"req1_override"`
	Req1OverrideMatch  *string `json:"req1_override_matches"`
	Req1AfterOverride  bool    `json:"req1_after_override"`
	Req1AfterMatch     *string `json:"req1_after_matches"`
	Req2Initial        bool    `json:"req2_initial"`
	Req2InitialMatch   *string `json:"req2_initial_matches"`
}

func TestLaravelFixturesMatchPHP(t *testing.T) {
	data, err := os.ReadFile("../testdata/conformance/laravel.json")
	if err != nil {
		t.Fatal(err)
	}
	var suite struct {
		Cases []struct {
			ID  string
			In  laravelFixtureInput
			Out json.RawMessage
		}
	}
	if err := json.Unmarshal(data, &suite); err != nil {
		t.Fatal(err)
	}
	if len(suite.Cases) != 4 {
		t.Fatalf("laravel.json has %d cases, want 4", len(suite.Cases))
	}
	for _, tc := range suite.Cases {
		t.Run(tc.ID, func(t *testing.T) {
			app := boot(t, options(nil, laravelcrawlerdetect.New()))
			ctx := app.Context(t.Context())
			switch tc.In.Fn {
			case "laravel_provider":
				assertLaravelFixture(t, tc.Out, runProviderFixture(t, ctx, tc.In))
			case "laravel_request_macros":
				assertLaravelFixture(t, tc.Out, runRequestMacrosFixture(t, ctx, tc.In))
			default:
				t.Fatalf("unknown fixture function %q", tc.In.Fn)
			}
		})
	}
}

func assertLaravelFixture[T any](t *testing.T, raw json.RawMessage, got T) {
	t.Helper()
	var want T
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		actual, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		t.Errorf("Go output:\n%s\nPHP output:\n%s", actual, raw)
	}
}

// Translate SAPI server variables to the HTTP names a Go handler receives.
func fixtureHTTPHeaders(server map[string]string) http.Header {
	headers := make(http.Header)
	for name, value := range server {
		if name, ok := strings.CutPrefix(name, "HTTP_"); ok {
			headers.Set(strings.ReplaceAll(name, "_", "-"), value)
		}
	}
	return headers
}

func withFixtureRequest(ctx context.Context, server map[string]string, run func(*web.Request)) {
	raw := httptest.NewRequest(http.MethodGet, "/", nil)
	raw.Header = fixtureHTTPHeaders(server)
	laravelcrawlerdetect.Middleware{}.Handle(web.NewRequest(raw).WithContext(ctx), func(r *web.Request) *web.Response {
		run(r)
		return web.Text("ok")
	})
}

func runProviderFixture(t *testing.T, ctx context.Context, in laravelFixtureInput) providerOutput {
	t.Helper()
	shared, ok := laravelcrawlerdetect.Lookup(ctx)
	if !ok {
		t.Fatal("provider did not register the application singleton")
	}
	var got providerOutput
	withFixtureRequest(ctx, in.Server, func(r *web.Request) {
		var args []string
		if in.UserAgent != nil {
			args = []string{*in.UserAgent}
		}
		got = providerOutput{
			SingletonSameAsAlias: shared == laravelcrawlerdetect.From(ctx) &&
				shared == laravelcrawlerdetect.From(r.Context()) &&
				shared.Detector() == laravelcrawlerdetect.DetectorFrom(r.Context()),
			FacadeIsCrawler:    laravelcrawlerdetect.IsCrawler(r, args...),
			FacadeMatches:      laravelcrawlerdetect.GetMatches(r),
			FacadeUserAgent:    laravelcrawlerdetect.GetUserAgent(r),
			UAHTTPHeadersCount: len(laravelcrawlerdetect.GetUAHTTPHeaders(r)),
		}
	})
	return got
}

func runRequestMacrosFixture(t *testing.T, ctx context.Context, in laravelFixtureInput) requestMacrosOutput {
	t.Helper()
	shared := laravelcrawlerdetect.From(ctx)
	primary, err := shared.Detector().CheckHeaders(fixtureHTTPHeaders(in.Primary))
	if err != nil {
		t.Fatalf("primary server headers: %v", err)
	}
	got := requestMacrosOutput{SharedInitial: shared.IsCrawler(primary.UserAgent)}
	var first *crawlerdetect.CrawlerDetect
	withFixtureRequest(ctx, in.Request1, func(r *web.Request) {
		first, err = laravelcrawlerdetect.ForRequest(r)
		if err != nil {
			t.Fatalf("request 1 session: %v", err)
		}
		again, err := laravelcrawlerdetect.ForRequest(r)
		if err != nil {
			t.Fatalf("request 1 cached session: %v", err)
		}
		got.CachedSameInstance = first == again
		storedAgent := first.GetUserAgent()
		got.Req1Initial, got.Req1InitialMatch = checkRequestMacro(t, r, first)
		got.Req1Override, got.Req1OverrideMatch = checkRequestMacro(t, r, first, in.OverrideAgent)
		got.DistinctFromShared = laravelcrawlerdetect.From(r.Context()) == shared &&
			laravelcrawlerdetect.GetUserAgent(ctx) == "" &&
			laravelcrawlerdetect.GetMatches(ctx) == "" &&
			first.HasUserAgent()
		if first.GetUserAgent() != storedAgent {
			t.Errorf("override changed request 1 stored agent to %q, want %q", first.GetUserAgent(), storedAgent)
		}
		got.Req1AfterOverride, got.Req1AfterMatch = checkRequestMacro(t, r, first)
	})
	withFixtureRequest(ctx, in.Request2, func(r *web.Request) {
		second, err := laravelcrawlerdetect.ForRequest(r)
		if err != nil {
			t.Fatalf("request 2 session: %v", err)
		}
		got.DistinctRequests = first != second
		got.Req2Initial, got.Req2InitialMatch = checkRequestMacro(t, r, second)
		if match := first.GetMatches(); match != matchValue(got.Req1AfterMatch) {
			t.Errorf("request 2 changed request 1 match to %q", match)
		}
	})
	got.SharedAfter = shared.IsCrawler(primary.UserAgent)
	return got
}

func checkRequestMacro(t *testing.T, r *web.Request, s *crawlerdetect.CrawlerDetect, agent ...string) (bool, *string) {
	t.Helper()
	crawler := laravelcrawlerdetect.RequestIsCrawler(r, agent...)
	if err := s.LastError(); err != nil {
		t.Fatalf("RequestIsCrawler: %v", err)
	}
	match, present := s.Matched()
	if facade := laravelcrawlerdetect.GetMatches(r); facade != match {
		t.Errorf("GetMatches = %q, session match = %q", facade, match)
	}
	if !present {
		return crawler, nil
	}
	return crawler, &match
}

func matchValue(match *string) string {
	if match == nil {
		return ""
	}
	return *match
}
