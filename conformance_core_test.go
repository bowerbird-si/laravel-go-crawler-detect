package crawlerdetect_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/bowerbird-si/laravel-go-crawler-detect"
)

const fixtureDir = "testdata/conformance"

type fixtureCase[I, O any] struct {
	ID  string
	In  I
	Out O
}

func readFixtureJSON[T any](t *testing.T, name string) T {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(fixtureDir, name))
	if err != nil {
		t.Fatal(err)
	}
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return value
}

func readFixtureCases[I, O any](t *testing.T, name string) []fixtureCase[I, O] {
	t.Helper()
	return readFixtureJSON[struct{ Cases []fixtureCase[I, O] }](t, name).Cases
}

func TestPHPFixtureManifest(t *testing.T) {
	manifest := readFixtureJSON[struct {
		Files map[string]int
		Total int `json:"total_cases"`
	}](t, "manifest.json")
	want := map[string]int{"detection.json": 85, "headers.json": 23, "state.json": 10, "laravel.json": 4}
	if len(manifest.Files) != len(want) || manifest.Total != 122 {
		t.Fatalf("manifest has counts %v and total %d, want %v and 122", manifest.Files, manifest.Total, want)
	}
	total := 0
	seen := make(map[string]bool)
	for _, name := range []string{"detection.json", "headers.json", "state.json", "laravel.json"} {
		t.Run(name, func(t *testing.T) {
			cases := readFixtureCases[struct{ ID string }, json.RawMessage](t, name)
			if len(cases) != want[name] || manifest.Files[name] != len(cases) {
				t.Errorf("file has %d cases and manifest lists %d, want %d", len(cases), manifest.Files[name], want[name])
			}
			total += len(cases)
			for _, tc := range cases {
				t.Run(tc.ID, func(t *testing.T) {
					if tc.ID == "" || seen[tc.ID] || tc.In.ID != tc.ID {
						t.Errorf("empty or duplicate case ID %q, or input ID %q disagrees", tc.ID, tc.In.ID)
					}
					seen[tc.ID] = true
				})
			}
		})
	}
	if total != manifest.Total {
		t.Errorf("fixture files contain %d cases, manifest lists %d", total, manifest.Total)
	}
}

type detectionOutput struct {
	IsCrawler bool `json:"is_crawler"`
	Matches   *string
	UserAgent *string `json:"user_agent"`
}

func assertNullableString(t *testing.T, field string, got string, present bool, want *string) {
	t.Helper()
	switch {
	case want == nil && present:
		t.Errorf("%s = %q, want null", field, got)
	case want != nil && !present:
		t.Errorf("%s = null, want %q", field, *want)
	case want != nil && got != *want:
		t.Errorf("%s = %q, want %q", field, got, *want)
	}
}

func assertSessionAgent(t *testing.T, session *crawlerdetect.CrawlerDetect, want *string) {
	t.Helper()
	assertNullableString(t, "user_agent", session.GetUserAgent(), session.HasUserAgent(), want)
}

func assertDetection(t *testing.T, session *crawlerdetect.CrawlerDetect, want detectionOutput, agent *string) {
	t.Helper()
	var args []string
	if agent != nil {
		args = []string{*agent}
	}
	got := session.IsCrawler(args...)
	if err := session.LastError(); err != nil {
		t.Fatalf("is_crawler: %v", err)
	}
	if got != want.IsCrawler {
		t.Errorf("is_crawler = %t, want %t", got, want.IsCrawler)
	}
	match, present := session.Matched()
	assertNullableString(t, "matches", match, present, want.Matches)
	wantMatch := ""
	if want.Matches != nil {
		wantMatch = *want.Matches
	}
	if gotMatch := session.GetMatches(); gotMatch != wantMatch {
		t.Errorf("GetMatches() = %q, want %q", gotMatch, wantMatch)
	}
	assertSessionAgent(t, session, want.UserAgent)
}

func fixtureAgent(t *testing.T, data json.RawMessage) *string {
	t.Helper()
	if len(data) == 0 {
		return nil
	}
	var literal *string
	if err := json.Unmarshal(data, &literal); err == nil {
		return literal
	}
	var repeated struct {
		Repeat string
		Count  int
		Suffix string
	}
	if err := json.Unmarshal(data, &repeated); err != nil {
		t.Fatalf("invalid user_agent: %v", err)
	}
	if repeated.Repeat == "" || repeated.Count < 1 {
		t.Fatal("invalid repeated user_agent")
	}
	agent := strings.Repeat(repeated.Repeat, repeated.Count) + repeated.Suffix
	return &agent
}

func TestDetectionFixturesMatchPHP(t *testing.T) {
	type input struct {
		Fn        string
		CtorAgent *string         `json:"ctor_user_agent"`
		UserAgent json.RawMessage `json:"user_agent"`
	}
	for _, tc := range readFixtureCases[input, detectionOutput](t, "detection.json") {
		t.Run(tc.ID, func(t *testing.T) {
			if tc.In.Fn != "detect" {
				t.Fatalf("unknown fixture function %q", tc.In.Fn)
			}
			session, err := crawlerdetect.NewWithHeaders(nil, tc.In.CtorAgent)
			if err != nil {
				t.Fatal(err)
			}
			assertDetection(t, session, tc.Out, fixtureAgent(t, tc.In.UserAgent))
		})
	}
}

func setFixtureHeaders(t *testing.T, session *crawlerdetect.CrawlerDetect, h json.RawMessage) {
	t.Helper()
	if len(h) == 0 || string(h) == "null" {
		if err := session.SetHTTPHeaders(nil); err != nil {
			t.Fatal(err)
		}
		return
	}
	var scalars map[string]string
	if err := json.Unmarshal(h, &scalars); err == nil {
		if err := session.SetHeaderMap(scalars); err != nil {
			t.Fatal(err)
		}
		return
	}
	if string(h) == "[]" { // PHP encodes an empty header map as a JSON list.
		if err := session.SetHTTPHeaders(map[string][]string{}); err != nil {
			t.Fatal(err)
		}
		return
	}
	var entries map[string]json.RawMessage
	if err := json.Unmarshal(h, &entries); err != nil {
		t.Fatalf("invalid headers: %v", err)
	}
	values := make(map[string][]string, len(entries))
	for name, raw := range entries {
		var scalar string
		if err := json.Unmarshal(raw, &scalar); err == nil {
			values[name] = []string{scalar}
			continue
		}
		var list []string
		if err := json.Unmarshal(raw, &list); err != nil {
			t.Fatalf("invalid %q header: %v", name, err)
		}
		values[name] = list
	}
	if err := session.SetHTTPHeaders(values); err != nil {
		t.Fatal(err)
	}
}

func TestHeadersFixturesMatchPHP(t *testing.T) {
	type input struct {
		Fn      string
		Headers json.RawMessage
	}
	type output struct {
		detectionOutput
		Headers []string
	}
	for _, tc := range readFixtureCases[input, output](t, "headers.json") {
		t.Run(tc.ID, func(t *testing.T) {
			session := crawlerdetect.Default().NewSession()
			switch tc.In.Fn {
			case "ua_http_headers":
				if got := session.GetUAHTTPHeaders(); !slices.Equal(got, tc.Out.Headers) {
					t.Errorf("ua_http_headers = %q, want %q", got, tc.Out.Headers)
				}
			case "headers":
				setFixtureHeaders(t, session, tc.In.Headers)
				session.SetUserAgent(nil)
				assertDetection(t, session, tc.Out.detectionOutput, nil)
			default:
				t.Fatalf("unknown fixture function %q", tc.In.Fn)
			}
		})
	}
}

func TestStateFixturesMatchPHP(t *testing.T) {
	type stepInput struct {
		Op        string
		Headers   json.RawMessage
		UserAgent *string `json:"user_agent"`
	}
	type stepOutput struct {
		detectionOutput
		Op       string
		Returned *string
	}
	type input struct {
		Fn        string
		Headers   json.RawMessage
		CtorAgent *string `json:"ctor_user_agent"`
		Steps     []stepInput
		Patterns  []string
	}
	type output struct {
		Steps    []stepOutput
		Compiled string
	}
	for _, tc := range readFixtureCases[input, output](t, "state.json") {
		t.Run(tc.ID, func(t *testing.T) {
			switch tc.In.Fn {
			case "sequence":
				session := crawlerdetect.Default().NewSession()
				setFixtureHeaders(t, session, tc.In.Headers)
				session.SetUserAgent(tc.In.CtorAgent)
				if len(tc.In.Steps) != len(tc.Out.Steps) {
					t.Fatalf("%d input steps, %d expected steps", len(tc.In.Steps), len(tc.Out.Steps))
				}
				for i, step := range tc.In.Steps {
					t.Run(step.Op+"/"+strconv.Itoa(i+1), func(t *testing.T) {
						want := tc.Out.Steps[i]
						if step.Op != want.Op {
							t.Fatalf("operation = %q, want %q", step.Op, want.Op)
						}
						switch step.Op {
						case "is_crawler":
							assertDetection(t, session, want.detectionOutput, step.UserAgent)
						case "set_http_headers":
							setFixtureHeaders(t, session, step.Headers)
							assertSessionAgent(t, session, want.UserAgent)
						case "set_user_agent":
							got := session.SetUserAgent(step.UserAgent)
							assertNullableString(t, "returned", got, session.HasUserAgent(), want.Returned)
							assertSessionAgent(t, session, want.UserAgent)
						default:
							t.Fatalf("unknown sequence operation %q", step.Op)
						}
					})
				}
			case "compile_regex":
				assertCompiledRegex(t, tc.ID, tc.In.Patterns, tc.Out.Compiled)
			default:
				t.Fatalf("unknown fixture function %q", tc.In.Fn)
			}
		})
	}
}

func assertCompiledRegex(t *testing.T, id string, patterns []string, want string) {
	t.Helper()
	got := crawlerdetect.CompileRegex(patterns)
	if id != "state-compile-regex-open-prefix" {
		if got != want {
			t.Errorf("compile_regex = %q, want %q", got, want)
		}
		return
	}

	// PHP guards the start of the open prefix to avoid retrying every suffix.
	// RE2 can match the same token from its start without that PCRE lookbehind.
	const guard = `(?<![a-z0-9\-_])`
	withoutGuard, found := strings.CutPrefix(want, "(?:Googlebot|"+guard)
	if !found || got != "(?:Googlebot|"+withoutGuard {
		t.Fatalf("compile_regex = %q, want PHP's %q with only %q removed", got, want, guard)
	}
	re, err := regexp.Compile(got)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ agent, match string }{
		{"Googlebot", "Googlebot"},
		{"Mozilla/5.0 (foo-bar_spider/2.1)", "foo-bar_spider"},
		{"01-bot_spider", "01-bot_spider"},
		{strings.Repeat("x-", 4096) + "bot", strings.Repeat("x-", 4096) + "bot"},
		{"Mozilla/5.0 (ordinary-client)", ""},
	} {
		if match := re.FindString(tc.agent); match != tc.match {
			t.Errorf("open-prefix match for %.48q = %.48q (%d bytes), want %.48q (%d bytes)",
				tc.agent, match, len(match), tc.match, len(tc.match))
		}
	}
}

func TestNoServerSuperglobalFallback(t *testing.T) {
	t.Setenv("HTTP_USER_AGENT", "Googlebot")
	for _, tc := range []struct {
		name    string
		headers map[string][]string
	}{
		{"nil", nil},
		{"empty", map[string][]string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			session, err := crawlerdetect.NewWithHeaders(map[string][]string{"User-Agent": {"Googlebot"}}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := session.SetHTTPHeaders(tc.headers); err != nil {
				t.Fatal(err)
			}
			session.SetUserAgent(nil)
			assertDetection(t, session, detectionOutput{}, nil)
		})
	}
}

func TestCustomPCREPatternsRejected(t *testing.T) {
	for _, pattern := range []string{`(?<![a-z0-9\-_])[a-z0-9\-_]*bot`, `Yandex(?!Search)`, `(bot)\1`} {
		if _, err := crawlerdetect.NewDetector(crawlerdetect.WithExtraCrawlers(pattern)); !errors.Is(err, crawlerdetect.ErrInvalidPattern) {
			t.Errorf("NewDetector with %q returned %v, want ErrInvalidPattern", pattern, err)
		}
	}
}
