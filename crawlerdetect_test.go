package crawlerdetect

import (
	"errors"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCheck(t *testing.T) {
	long := strings.Repeat("a", 8000)
	for _, tt := range []struct {
		name, agent, match string
	}{
		{"monitoring", "Mozilla/5.0 (iPhone; CPU iPhone OS 7_1 like Mac OS X) AppleWebKit (KHTML, like Gecko) Mobile (compatible; Yahoo Ad monitoring; https://help.yahoo.com/kb/yahoo-ad-monitoring-SLN24857.html)", "monitoring"},
		{"whole token", "somenaughtybot", "somenaughtybot"},
		{"punctuated token", "Mozilla/5.0 (compatible; some-naughty_bot2/1.0)", "some-naughty_bot"},
		{"original case", "Mozilla/5.0 (compatible; Googlebot/2.1)", "Googlebot"},
		{"browser", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36", ""},
		{"empty", "", ""},
		{"whitespace", " \t\r\n\x00\x0b", ""},
		{"excluded", "iPod", ""},
		{"long bot", long + "bot", long + "bot"},
		{"Yandex", "Yandex/1.0", "Yandex"},
		{"YandexBot tie", "YandexBot/3.0", "Yandex"},
		{"YandexSearch", "YandexSearch/1.0", ""},
		{"Yandex after YandexSearch", "YandexSearch/1.0 Yandex/2.0", "Yandex"},
		{"Googlebot after YandexSearch", "YandexSearch/1.0 Googlebot", "Googlebot"},
		{"Googlebot after Yandex", "Yandex/1.0 Googlebot", "Yandex"},
		{"Yandex after Googlebot", "Googlebot Yandex/1.0", "Googlebot"},
		{"case-insensitive lookahead", "YAndexsEARCH YANDEX", "YANDEX"},
		{"Yandex quoted exclusion", `"Yandex"`, ""},
		{"Yandex module exclusion", "YandexModule2", ""},
		{"CloudFront issue 594", "Amazon CloudFront", ""},
		{"no cron catch-all", "Mozilla/5.0 (compatible; MyCron/1.0)", ""},
		{"exclusion leaves signature", "Mozilla/5.0 FirefoxBot Name Intelligence", "FirefoxBot"},
		{"range", "Y!J-AbC", "Y!J-AbC"},
		{"two exclusion bytes", "x86_éGooglebot", "Googlebot"},
		{"partial UTF-8 exclusion", "x86_KGooglebot", "Googlebot"},
		{"wildcard spans a two-byte character", "Javaéoutbrain", "Javaéoutbrain"},
		{"quoted backslash", `Zend\Http\Client`, `Zend\Http\Client`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Check(tt.agent)
			if err != nil || got != (Result{Crawler: tt.match != "", Match: tt.match, UserAgent: tt.agent}) {
				t.Fatalf("Check returned %#v, %v, want match %q", got, err, tt.match)
			}
			if IsCrawler(tt.agent) != got.Crawler {
				t.Fatal("IsCrawler disagrees with Check")
			}
		})
	}

	// RE2 keeps this long token without a keyword linear. Under -race on a loaded
	// runner the check takes a second or more, so the ceiling that guards against
	// quadratic blowup is generous, as in TestCustomExclusionBoundsAndLinearScaling.
	start := time.Now()
	if IsCrawler(long) || time.Since(start) > 5*time.Second {
		t.Fatal("8,000 byte non-crawler token matched or did not complete within five seconds")
	}
}

func TestFixtureData(t *testing.T) {
	for _, tt := range []struct {
		get  func() []string
		size int
	}{
		{Crawlers, 1741},
		{Exclusions, 72},
		{Headers, 11},
		{Default().UAHeaders, 11},
	} {
		list := tt.get()
		if len(list) != tt.size {
			t.Fatalf("got %d entries, want %d", len(list), tt.size)
		}
		set := make(map[string]bool)
		for _, entry := range list {
			if set[entry] {
				t.Fatalf("duplicate entry %q", entry)
			}
			set[entry] = true
		}
		first := list[0]
		list[0] = "changed"
		if tt.get()[0] != first {
			t.Fatal("fixture getter leaked its backing array")
		}
	}
	if !slices.Equal(Default().UAHeaders(), Headers()) {
		t.Fatal("detector header order differs from upstream")
	}
	if got := CompileRegex([]string{"foo", "bar"}); got != "(?:foo|bar)" {
		t.Fatalf("CompileRegex() = %s", got)
	}
}

func TestExclusionsPreserveLiteralSignatures(t *testing.T) {
	metacharacters := regexp.MustCompile(`[\^$\[\]()|?*+{}]`)
	escaped := regexp.MustCompile(`\\(.)`)
	const browser = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36 "
	for _, pattern := range Crawlers() {
		if metacharacters.MatchString(pattern) {
			continue
		}
		literal := escaped.ReplaceAllString(pattern, "$1")
		stripped := Default().stripExclusions(browser + literal + " (+https://example.test/info)")
		folded, err := preparePattern(pattern)
		if err != nil {
			t.Fatalf("invalid bundled pattern: %v", err)
		}
		if !regexp.MustCompile(folded).MatchString(lowerASCII(stripped)) {
			t.Errorf("exclusions damaged %q", pattern)
		}
	}
}

func TestCheckHeaders(t *testing.T) {
	d := Default()
	for _, name := range []string{"HTTP_USER_AGENT", "User-Agent", "user-agent", "Http_User_Agent", "HTTP_FROM", "From", "Sec-CH-UA"} {
		t.Run(name, func(t *testing.T) {
			headers := http.Header{name: {"Googlebot"}}
			want := Result{Crawler: true, Match: "Googlebot", UserAgent: "Googlebot "}
			if got, err := CheckHeaders(headers); got != want || err != nil || !d.IsCrawlerHeaders(headers) {
				t.Fatalf("CheckHeaders(%s) = %#v, %v", name, got, err)
			}
		})
	}
	for _, name := range []string{"Http-User-Agent", "Http-From", "REQUEST_URI", "QUERY_STRING"} {
		t.Run(name, func(t *testing.T) {
			got, err := d.CheckHeaderMap(map[string]string{name: "Googlebot"})
			if err != nil || got != (Result{}) {
				t.Fatalf("CheckHeaderMap(%s) = %#v, %v", name, got, err)
			}
		})
	}
	got, err := d.CheckHeaderValues(map[string][]string{
		"From":          {"Googlebot"},
		"User-Agent":    {"browser", "Mozilla/5.0"},
		"Sec-CH-UA":     {`"HeadlessChrome";v="129", "Chromium";v="129"`},
		"Host":          {"bingbot"},
		"HTTP_X_UNUSED": {"bingbot"},
	})
	if err != nil || got.Match != "Googlebot" || got.UserAgent != `browser, Mozilla/5.0 Googlebot "HeadlessChrome";v="129", "Chromium";v="129" ` {
		t.Fatalf("multi-header check = %#v, %v", got, err)
	}
	got, err = d.CheckHeaderValues(map[string][]string{
		"HTTP_USER_AGENT": {"bingbot"},
		"user-agent":      {"browser"},
		"From":            nil,
	})
	if err != nil || got.Crawler || got.UserAgent != "browser  " {
		t.Fatalf("colliding headers = %#v, %v", got, err)
	}
}

func TestHeaderNameNormalisation(t *testing.T) {
	for in, want := range map[string]string{
		"HTTP_USER_AGENT": "USER_AGENT",
		"Http_User_Agent": "USER_AGENT",
		"http_user-agent": "USER_AGENT",
		"User-Agent":      "USER_AGENT",
		"Http-User-Agent": "HTTP_USER_AGENT",
		"Http-From":       "HTTP_FROM",
		"Sec-CH-UA":       "SEC_CH_UA",
		"ſec-ch-ua":       "ſEC_CH_UA",
		"HTTP_HTTP_FROM":  "HTTP_FROM",
		"":                "",
	} {
		if got := normaliseHeaderName(in); got != want {
			t.Errorf("normaliseHeaderName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLimits(t *testing.T) {
	d := mustDetector(t, WithMaxInputBytes(8), WithMaxHeaders(2), WithMaxHeaderValues(2))
	if d.MaxInputBytes() != 8 || Default().MaxInputBytes() != DefaultMaxInputBytes {
		t.Fatal("unexpected MaxInputBytes")
	}
	if got, err := d.Check("12345bot"); err != nil || !got.Crawler {
		t.Fatalf("input at limit = %#v, %v", got, err)
	}
	if _, err := d.Check("123456bot"); !errors.Is(err, ErrInputTooLong) || d.IsCrawler("123456bot") {
		t.Fatalf("oversized direct input = %v", err)
	}
	for _, tt := range []struct {
		headers map[string][]string
		want    error
	}{
		{map[string][]string{"User-Agent": {"Go", "bot"}}, nil},
		{map[string][]string{"User-Agent": {"Go", "bot"}, "From": nil}, ErrInputTooLong},
		{map[string][]string{"User-Agent": {"12345", "bot"}}, ErrInputTooLong},
		{map[string][]string{"User-Agent": {"12345bot"}}, ErrInputTooLong},
		{map[string][]string{"x": {}, "y": {}, "z": {}}, ErrTooManyHeaders},
		{map[string][]string{"x": {"1", "2", "3"}}, ErrTooManyHeaders},
		{map[string][]string{"x": {strings.Repeat("a", 16384)}}, nil},
	} {
		if got, err := d.CheckHeaderValues(tt.headers); !errors.Is(err, tt.want) || (tt.want != nil && got != (Result{})) {
			t.Errorf("header check = %#v, %v, want %v", got, err, tt.want)
		}
	}
	if _, err := d.CheckHeaderMap(map[string]string{"x": "", "y": "", "z": ""}); !errors.Is(err, ErrTooManyHeaders) {
		t.Fatalf("oversized scalar header map = %v", err)
	}
}

func TestOptions(t *testing.T) {
	tooMany := make([]string, DefaultMaxCustomPatterns+1)
	for _, tt := range []struct {
		opts []Option
		want error
	}{
		{[]Option{nil}, ErrInvalidConfig},
		{[]Option{WithMaxHeaders(0)}, ErrInvalidConfig},
		{[]Option{WithMaxHeaderValues(-1)}, ErrInvalidConfig},
		{[]Option{WithMaxInputBytes(0)}, ErrInvalidConfig},
		{[]Option{WithExtraHeaders("HTTP_")}, ErrInvalidConfig},
		{[]Option{WithExtraHeaders("bad header")}, ErrInvalidConfig},
		{[]Option{WithExtraCrawlers(tooMany...)}, ErrInvalidConfig},
		{[]Option{WithCustomPatterns(nil, tooMany, nil)}, ErrInvalidConfig},
		{[]Option{WithExtraCrawlers(strings.Repeat("a", DefaultMaxPatternLength+1))}, ErrInvalidPattern},
		{[]Option{WithExtraCrawlers("")}, ErrInvalidPattern},
		{[]Option{WithExtraExclusions("(")}, ErrInvalidPattern},
		{[]Option{WithExtraCrawlers("x(?!y)")}, ErrInvalidPattern},
		{[]Option{WithExtraCrawlers("x(?=y)")}, ErrInvalidPattern},
		{[]Option{WithExtraCrawlers("(?<=x)y")}, ErrInvalidPattern},
		{[]Option{WithExtraCrawlers(`(x)\1`)}, ErrInvalidPattern},
		{[]Option{WithExtraCrawlers("(?i:k)")}, ErrInvalidPattern},
	} {
		if d, err := NewDetector(tt.opts...); d != nil || !errors.Is(err, tt.want) {
			t.Errorf("NewDetector() = %v, %v, want %v", d, err, tt.want)
		}
	}

	d := mustDetector(t, WithExtraCrawlers("AppWorker"), WithExtraExclusions("skipAppWorker"), WithExtraHeaders("X-App-Agent"))
	if !d.IsCrawler("Googlebot") || !d.IsCrawler("APPWORKER") || d.IsCrawler("skipAppWorker") {
		t.Fatal("additional fixtures did not affect detection as expected")
	}
	if result, err := d.CheckHeaderMap(map[string]string{"X-App-Agent": "AppWorker"}); err != nil || result.Match != "AppWorker" {
		t.Fatalf("extra header = %#v, %v", result, err)
	}

	crawlers := []string{"Worker"}
	headers := []string{"X-App-Agent"}
	options := WithCustomPatterns(crawlers, nil, headers)
	crawlers[0], headers[0] = "Changed", "Changed"
	d = mustDetector(t, WithExtraCrawlers("OldWorker"), options, WithExtraCrawlers("Extra"))
	if got := d.UAHeaders(); !reflect.DeepEqual(got, []string{"HTTP_X_APP_AGENT"}) {
		t.Fatalf("custom headers = %v", got)
	}
	if d.IsCrawler("Googlebot") || !d.IsCrawler("Worker") || !d.IsCrawler("Extra") {
		t.Fatal("replacement fixtures did not affect detection as expected")
	}
	if result, err := d.CheckHeaderMap(map[string]string{"User-Agent": "Worker"}); err != nil || result.Crawler {
		t.Fatalf("replaced header = %#v, %v", result, err)
	}
}

func TestASCIIFoldingAndPHPTrim(t *testing.T) {
	d := mustDetector(t, WithCustomPatterns([]string{
		`^(?P<Keeper>[A-Z])ey$`, `^Scan$`, `^\D\W\S\B!`, `^\A\p{Lu}\P{Z}\x41\z`,
		`^\QQuoted [Literal]\E$`, `^\x4B$`, `^\123$`,
	}, []string{"REMOVE"}, nil))
	for _, tt := range []struct{ in, match string }{
		{"Key", "Key"},
		{"Key", ""},
		{"ſcan", ""},
		{"\x00\t\n\r\x0b ScAn \x0b ", "ScAn"},
		{"\u00a0Scan", ""},
		{"Scan\u00a0", ""},
		{"\fScan\f", ""},
		{"A.!?", ""},
		{"A.?!", "A.?!"},
		{"É-A", "É-A"},
		{"quoted [literal]", "quoted [literal]"},
		{"K", "K"},
		{"S", "S"},
		{"KeREMOVEy", ""},
	} {
		if got, err := d.Check(tt.in); err != nil || got.Match != tt.match || got.UserAgent != tt.in {
			t.Errorf("Check(%q) = %#v, %v, want match %q", tt.in, got, err, tt.match)
		}
	}
}

func TestSession(t *testing.T) {
	ua := "browser"
	s, err := NewWithHeaders(map[string][]string{"FROM": {"bingbot"}}, &ua)
	if err != nil {
		t.Fatal(err)
	}
	if !s.HasUserAgent() || s.GetUserAgent() != "browser" || s.IsCrawler() {
		t.Fatal("explicit constructor user agent was not used")
	}
	if !s.IsCrawler("Googlebot") || s.GetMatches() != "Googlebot" || s.GetUserAgent() != "browser" {
		t.Fatal("explicit check failed or changed the stored agent")
	}
	for _, input := range []string{"browser", "", "iPod", strings.Repeat("a", DefaultMaxInputBytes+1)} {
		s.IsCrawler("Googlebot")
		match, found := s.Matched()
		if !found || match != "Googlebot" {
			t.Fatalf("Matched() = %q, %v", match, found)
		}
		if s.IsCrawler(input) {
			t.Fatalf("unexpected match for input of length %d", len(input))
		}
		if match, found := s.Matched(); found || match != "" || s.GetMatches() != "" {
			t.Fatalf("stale match %q after no match", match)
		}
		if errors.Is(s.LastError(), ErrInputTooLong) != (len(input) > DefaultMaxInputBytes) {
			t.Fatalf("unexpected LastError = %v for input of length %d", s.LastError(), len(input))
		}
	}
	if s.SetUserAgent(nil) != "bingbot " || !s.IsCrawler("") || !s.IsCrawler("0") || s.LastError() != nil {
		t.Fatal("PHP fallback semantics or error reset failed")
	}
	if err := s.SetHTTPHeader(http.Header{"User-Agent": {"Googlebot"}}); err != nil {
		t.Fatal(err)
	}
	if s.GetUserAgent() != "Googlebot " || !s.IsCrawler() {
		t.Fatal("updating headers did not rebuild the derived user agent")
	}
	if err := s.SetHeaderMap(map[string]string{"From": "bingbot"}); err != nil || s.GetUserAgent() != "bingbot " || !s.IsCrawler() {
		t.Fatalf("SetHeaderMap = %v, stored agent %q", err, s.GetUserAgent())
	}
	if err := s.SetHTTPHeaders(map[string][]string{"User-Agent": {strings.Repeat("a", DefaultMaxInputBytes)}}); !errors.Is(err, ErrInputTooLong) ||
		s.SetUserAgent(nil) != "bingbot " {
		t.Fatalf("failed header update was applied: %v", err)
	}
	if err := s.SetHTTPHeaders(nil); err != nil || s.SetUserAgent(nil) != "" || s.HasUserAgent() {
		t.Fatal("session did not clear the derived user agent")
	}
	empty := ""
	if s.SetUserAgent(&empty) != "" || !s.HasUserAgent() {
		t.Fatal("explicit empty agent must remain set")
	}
	if !slices.Equal(s.GetUAHTTPHeaders(), Headers()) {
		t.Fatal("session header list differs from upstream")
	}
}

// Upstream #666: replacing an exclusion cannot join its neighbours into a new
// token or move one to an end of the string where an anchored pattern matches.
func TestExclusionReplacementKeepsTokensApart(t *testing.T) {
	t.Parallel()
	for _, agent := range []string{
		"boLinuxt", "crLinuxawl", "Mozilla/5.0 git/2.0", "Mozilla/5.0",
		"   \t\n\r\x00\x0b  ", "Mozilla/5.0 Safari/537.36 Linux x64",
	} {
		if got, err := Check(agent); err != nil || got.Crawler || got.Match != "" {
			t.Errorf("Check(%q) = %#v, %v, want no crawler", agent, got, err)
		}
	}
	for _, agent := range []string{"git/2.0", "  git/2.0", "\tgit/2.0\x00"} {
		if got, err := Check(agent); err != nil || !got.Crawler || got.Match != "git/" {
			t.Errorf("Check(%q) = %#v, %v, want match %q", agent, got, err, "git/")
		}
	}

	// Custom exclusions get the same replacement.
	custom := mustDetector(t, WithCustomPatterns([]string{"^internal-indexer"}, []string{"noise"}, nil))
	for _, tt := range []struct{ agent, match string }{
		{"internal-indexer/1.0 noise", "internal-indexer"},
		{"noise internal-indexer/1.0", ""},
	} {
		if got, err := custom.Check(tt.agent); err != nil || got.Match != tt.match || got.Crawler != (tt.match != "") {
			t.Errorf("custom Check(%q) = %#v, %v, want match %q", tt.agent, got, err, tt.match)
		}
	}
}

// The whitespace around a run is what PCRE's \s matches: the bytes trim removes
// plus form feed, and nothing else.
func TestExclusionRunWhitespace(t *testing.T) {
	t.Parallel()
	for _, join := range []string{" ", "\t", "\n", "\x0b", "\f", "\r"} {
		if got := Default().stripExclusions("Mozilla/5.0" + join + "Linux x"); got != " x" {
			t.Errorf("run joined by %q left %q, want %q", join, got, " x")
		}
	}
	if got := Default().stripExclusions("Mozilla/5.0\x00Linux x"); got != " \x00 x" {
		t.Errorf("run joined by NUL left %q, want %q", got, " \x00 x")
	}
}

// Upstream #678: setting headers rebuilds a user agent that came from headers,
// and keeps one that was set explicitly until SetUserAgent(nil).
func TestSetHTTPHeadersRebuildsDerivedUserAgent(t *testing.T) {
	t.Parallel()
	const firefox = "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:130.0) Gecko/20100101 Firefox/130.0"
	derived, err := NewWithHeaders(map[string][]string{"User-Agent": {"Googlebot/2.1"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !derived.IsCrawler() || derived.GetMatches() != "Googlebot" {
		t.Fatalf("initial check matched %q", derived.GetMatches())
	}
	if err := derived.SetHTTPHeaders(map[string][]string{"User-Agent": {firefox}}); err != nil {
		t.Fatal(err)
	}
	if derived.IsCrawler() || derived.GetUserAgent() != firefox+" " {
		t.Fatalf("derived user agent after SetHTTPHeaders = %q, want the new headers", derived.GetUserAgent())
	}
	if err := derived.SetHTTPHeaders(nil); err != nil || derived.HasUserAgent() || derived.IsCrawler() {
		t.Fatalf("clearing headers left user agent %q", derived.GetUserAgent())
	}

	curl := "curl/8.4.0"
	fixed, err := NewWithHeaders(map[string][]string{"User-Agent": {"Googlebot/2.1"}}, &curl)
	if err != nil {
		t.Fatal(err)
	}
	if err := fixed.SetHTTPHeaders(map[string][]string{"User-Agent": {firefox}}); err != nil {
		t.Fatal(err)
	}
	if !fixed.IsCrawler() || fixed.GetMatches() != "curl" || fixed.GetUserAgent() != curl {
		t.Fatalf("explicit user agent was replaced by %q", fixed.GetUserAgent())
	}
	if fixed.SetUserAgent(nil) != firefox+" " || fixed.IsCrawler() {
		t.Fatalf("SetUserAgent(nil) = %q, want it to follow the headers", fixed.GetUserAgent())
	}
	if err := fixed.SetHTTPHeaders(map[string][]string{"User-Agent": {"bingbot/2.0"}}); err != nil {
		t.Fatal(err)
	}
	if !fixed.IsCrawler() || fixed.GetMatches() != "bingbot" || fixed.GetUserAgent() != "bingbot/2.0 " {
		t.Fatalf("user agent after following headers = %q, matched %q", fixed.GetUserAgent(), fixed.GetMatches())
	}
}

// A header set the detector rejects changes neither the headers nor the user agent.
func TestSetHTTPHeadersKeepsStateOnLimitError(t *testing.T) {
	t.Parallel()
	curl := "curl/8.4.0"
	for name, agent := range map[string]*string{"derived": nil, "explicit": &curl} {
		s, err := NewWithHeaders(map[string][]string{"User-Agent": {"Googlebot"}}, agent, WithMaxInputBytes(16))
		if err != nil {
			t.Fatal(err)
		}
		// Each header fits the 16-byte limit with its trailing space; together they are 21 bytes.
		long := map[string][]string{"User-Agent": {"Mozilla/5.0"}, "From": {"googlebot"}}
		if err := s.SetHTTPHeaders(long); !errors.Is(err, ErrInputTooLong) {
			t.Fatalf("%s: oversized headers returned %v, want ErrInputTooLong", name, err)
		}
		if s.SetUserAgent(nil) != "Googlebot " || !s.IsCrawler() || s.GetMatches() != "Googlebot" {
			t.Fatalf("%s: rejected headers replaced the stored state: %q", name, s.GetUserAgent())
		}
	}
}

func TestConcurrentChecksAndSessions(t *testing.T) {
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Go(func() {
			d := Default()
			s := d.NewSession()
			for j := 0; j < 20; j++ {
				if !d.IsCrawler("YandexBot") || !d.IsCrawlerHeaders(http.Header{"User-Agent": {"Googlebot"}}) ||
					!s.IsCrawler("Googlebot") || s.GetMatches() != "Googlebot" || s.IsCrawler("Amazon CloudFront") {
					t.Error("concurrent check produced an unexpected match")
					return
				}
			}
		})
	}
	wg.Wait()
}

func TestCustomPatternASTFolding(t *testing.T) {
	t.Parallel()

	az := mustDetector(t, WithCustomPatterns([]string{"^[A-z]$"}, nil, nil))
	for _, wantMatch := range []string{"a", "A", "z", "Z", "_", "[", "`", "^"} {
		if !az.IsCrawler(wantMatch) {
			t.Errorf("^[A-z]$ did not match %q", wantMatch)
		}
	}
	for _, wantMiss := range []string{"@", "{", "K", "ſ"} {
		if az.IsCrawler(wantMiss) {
			t.Errorf("^[A-z]$ unexpectedly matched %q", wantMiss)
		}
	}

	atZ := mustDetector(t, WithCustomPatterns([]string{"^[@-Z]$"}, nil, nil))
	for _, wantMatch := range []string{"@", "a", "A", "z", "Z"} {
		if !atZ.IsCrawler(wantMatch) {
			t.Errorf("^[@-Z]$ did not match %q", wantMatch)
		}
	}
	for _, wantMiss := range []string{"[", "_", "?", "K"} {
		if atZ.IsCrawler(wantMiss) {
			t.Errorf("^[@-Z]$ unexpectedly matched %q", wantMiss)
		}
	}

	notA := mustDetector(t, WithCustomPatterns([]string{"^[^A]$"}, nil, nil))
	for _, wantMatch := range []string{"b", "B", "K", "ſ", "@"} {
		if !notA.IsCrawler(wantMatch) {
			t.Errorf("^[^A]$ did not match %q", wantMatch)
		}
	}
	for _, wantMiss := range []string{"a", "A"} {
		if notA.IsCrawler(wantMiss) {
			t.Errorf("^[^A]$ unexpectedly matched %q", wantMiss)
		}
	}

	km := mustDetector(t, WithCustomPatterns([]string{"^[k-m]$"}, nil, nil))
	if !km.IsCrawler("k") || !km.IsCrawler("K") || km.IsCrawler("K") {
		t.Fatal("^[k-m]$ ASCII-only folding failed")
	}
	notKM := mustDetector(t, WithCustomPatterns([]string{"^[^k-m]$"}, nil, nil))
	if !notKM.IsCrawler("K") || notKM.IsCrawler("k") || notKM.IsCrawler("K") {
		t.Fatal("^[^k-m]$ ASCII-only negation failed")
	}

	// Non-ASCII literals and explicit class members must stay verbatim.
	eAcute := mustDetector(t, WithCustomPatterns([]string{"^é$"}, nil, nil))
	if !eAcute.IsCrawler("é") || eAcute.IsCrawler("É") {
		t.Fatal("^é$ did not preserve non-ASCII literal")
	}
	kelvin := mustDetector(t, WithCustomPatterns([]string{"^K$"}, nil, nil))
	if !kelvin.IsCrawler("K") || kelvin.IsCrawler("K") || kelvin.IsCrawler("k") {
		t.Fatal("^K$ did not preserve non-ASCII literal")
	}
	explicitKelvinClass := mustDetector(t, WithCustomPatterns([]string{"^[KkK]$"}, nil, nil))
	if !explicitKelvinClass.IsCrawler("k") || !explicitKelvinClass.IsCrawler("K") || !explicitKelvinClass.IsCrawler("K") || explicitKelvinClass.IsCrawler("a") {
		t.Fatal("^[KkK]$ did not preserve explicit non-ASCII class member")
	}
	notKelvin := mustDetector(t, WithCustomPatterns([]string{"^[^K]$"}, nil, nil))
	if notKelvin.IsCrawler("K") || !notKelvin.IsCrawler("k") || !notKelvin.IsCrawler("K") {
		t.Fatal("^[^K]$ did not preserve ASCII letters when excluding Kelvin sign")
	}
	eAcuteExcl := mustDetector(t, WithCustomPatterns([]string{"^[éÉ]$"}, []string{"é"}, nil))
	if eAcuteExcl.IsCrawler("é") || !eAcuteExcl.IsCrawler("É") {
		t.Fatal("custom non-ASCII exclusion é must strip é without stripping É")
	}

	// Valid simple classes that Go's parser may simplify into OpLiteral.
	aa := mustDetector(t, WithCustomPatterns([]string{"^[Aa]$"}, nil, nil))
	if !aa.IsCrawler("a") || !aa.IsCrawler("A") || aa.IsCrawler("b") {
		t.Fatal("^[Aa]$ was not accepted cleanly")
	}
	digitOne := mustDetector(t, WithCustomPatterns([]string{"^[1]$"}, nil, nil))
	if !digitOne.IsCrawler("1") || digitOne.IsCrawler("2") {
		t.Fatal("^[1]$ was not accepted cleanly")
	}

	for _, tricky := range []string{`[a-[:upper:]]`, `\QBot[A-Z](?i)\E`, `(?P<id>ExampleBot)`} {
		_, err := NewDetector(WithCustomPatterns([]string{tricky}, nil, nil))
		if err != nil && !errors.Is(err, ErrInvalidPattern) {
			t.Fatalf("unexpected error for %q: %v", tricky, err)
		}
	}

	for _, bad := range []string{"(?i:k)", "(?i:[k-m])", "(?-i:Foo)", "(?-i:[A-Z0-9])", "(?i:.)", "(?-i:.)", "^(?-i:.)$", "(?im:bot)"} {
		if _, err := NewDetector(WithCustomPatterns([]string{bad}, nil, nil)); !errors.Is(err, ErrInvalidPattern) {
			t.Errorf("pattern %q error = %v, want ErrInvalidPattern", bad, err)
		}
	}
}

func TestCustomExclusionBoundsAndLinearScaling(t *testing.T) {
	t.Parallel()

	for _, bad := range []string{"a*", "^", "$", "(foo)?", "a|", `\b`, "a.*z", "a|a.*z", "a+", "a{1,}", "a{1,300}"} {
		if _, err := NewDetector(WithExtraExclusions(bad)); !errors.Is(err, ErrInvalidPattern) {
			t.Errorf("WithExtraExclusions(%q) error = %v, want ErrInvalidPattern", bad, err)
		}
		if _, err := NewDetector(WithCustomPatterns([]string{"bot"}, []string{bad}, nil)); !errors.Is(err, ErrInvalidPattern) {
			t.Errorf("WithCustomPatterns exclusion %q error = %v, want ErrInvalidPattern", bad, err)
		}
	}

	d := mustDetector(t, WithExtraExclusions("skip[0-9]{1,8}", "noise"))
	if d.IsCrawler("skip12345 noise") {
		t.Fatal("bounded custom exclusions did not strip tokens")
	}
	if !d.IsCrawler("skip12345 Googlebot noise") {
		t.Fatal("bounded custom exclusions stripped crawler token")
	}

	// Adversarial inputs near the 16 KiB limit must strip exclusions quickly and
	// complete full Check without quadratic blowup (even under -race on CI).
	for _, input := range []string{
		"CPU iPhone OS " + strings.Repeat("0", DefaultMaxInputBytes-20),
		strings.Repeat("noise ", DefaultMaxInputBytes/len("noise ")),
	} {
		stripStart := time.Now()
		_ = d.stripExclusions(input)
		if elapsed := time.Since(stripStart); elapsed > 2*time.Second {
			t.Fatalf("stripExclusions took %v on %d-byte input", elapsed, len(input))
		}
		checkStart := time.Now()
		if _, err := d.Check(input); err != nil {
			t.Fatalf("Check failed: %v", err)
		}
		if elapsed := time.Since(checkStart); elapsed > 10*time.Second {
			t.Fatalf("Check took %v on %d-byte input", elapsed, len(input))
		}
	}
}

func TestHeaderMapFiltersLongKeys(t *testing.T) {
	t.Parallel()
	longKey := strings.Repeat("X", DefaultMaxInputBytes*2)
	res, err := Default().CheckHeaderMap(map[string]string{
		longKey:      "Googlebot",
		"User-Agent": "Mozilla/5.0",
	})
	if err != nil || res.Crawler {
		t.Fatalf("CheckHeaderMap with long unrecognized key = %+v, %v", res, err)
	}
}

func mustDetector(t *testing.T, opts ...Option) *Detector {
	t.Helper()
	d, err := NewDetector(opts...)
	if err != nil {
		t.Fatal(err)
	}
	return d
}
