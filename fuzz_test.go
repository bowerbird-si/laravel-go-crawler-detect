package crawlerdetect

import (
	"errors"
	"strings"
	"testing"
)

func FuzzCheck(f *testing.F) {
	f.Fuzz(func(t *testing.T, agent string) {
		d := Default()
		result, err := d.Check(agent)
		if len(agent) > d.MaxInputBytes() {
			if !errors.Is(err, ErrInputTooLong) {
				t.Fatalf("oversized input returned %v", err)
			}
			return
		}
		if err != nil || result.UserAgent != agent || (!result.Crawler && result.Match != "") {
			t.Fatalf("inconsistent result %#v, %v", result, err)
		}
	})
}

func FuzzCheckHeaders(f *testing.F) {
	f.Fuzz(func(t *testing.T, key, values, agent string) {
		d := Default()
		headers := map[string][]string{
			"User-Agent": {agent},
			key:          strings.Split(values, "\x00"),
		}
		result, err := d.CheckHeaderValues(headers)
		if err != nil {
			if !errors.Is(err, ErrTooManyHeaders) && !errors.Is(err, ErrInputTooLong) {
				t.Fatal(err)
			}
			return
		}
		direct, err := d.Check(result.UserAgent)
		if err != nil || direct != result {
			t.Fatalf("direct check %#v, %v differs from header check %#v", direct, err, result)
		}
	})
}

func FuzzNormaliseHeaderName(f *testing.F) {
	f.Fuzz(func(t *testing.T, name string) {
		got := normaliseHeaderName(name)
		if len(got) > len(name) || strings.ContainsAny(got, "abcdefghijklmnopqrstuvwxyz-") {
			t.Fatalf("invalid normalization of %q to %q", name, got)
		}
		if !strings.HasPrefix(got, sapiPrefix) && normaliseHeaderName(got) != got {
			t.Fatalf("unexpected second normalization of %q", got)
		}
	})
}

func FuzzNewDetectorCustomPatterns(f *testing.F) {
	f.Fuzz(func(t *testing.T, crawler, exclusion, agent string) {
		d, err := NewDetector(WithCustomPatterns([]string{crawler}, []string{exclusion}, nil))
		if err != nil {
			if !errors.Is(err, ErrInvalidPattern) {
				t.Fatal(err)
			}
			return
		}
		got, err := d.Check(agent)
		if err != nil {
			if !errors.Is(err, ErrInputTooLong) {
				t.Fatal(err)
			}
			return
		}
		if got.UserAgent != agent || (!got.Crawler && got.Match != "") {
			t.Fatalf("inconsistent result %#v", got)
		}
	})
}
