package crawlerdetect_test

import (
	"fmt"
	"net/http"

	"github.com/bowerbird-si/laravel-go-crawler-detect"
)

// The quick start: the README shows this example, and CI runs it.
func Example() {
	fmt.Println(crawlerdetect.Version != "")
	// Output: true
}

func ExampleIsCrawler() {
	fmt.Println(crawlerdetect.IsCrawler("Googlebot/2.1"))
	fmt.Println(crawlerdetect.IsCrawler("Amazon CloudFront"))
	// Output:
	// true
	// false
}

func ExampleCheck() {
	result, err := crawlerdetect.Check("Mozilla/5.0 (compatible; Googlebot/2.1)")
	if err != nil {
		panic(err)
	}
	fmt.Println(result.Crawler, result.Match)
	// Output: true Googlebot
}

func ExampleCheckHeaders() {
	result, err := crawlerdetect.CheckHeaders(http.Header{
		"User-Agent": {"Mozilla/5.0"},
		"From":       {"bingbot"},
	})
	if err != nil {
		panic(err)
	}
	fmt.Printf("%q\n", result.Match)
	// Output: "bingbot"
}

func ExampleCrawlerDetect() {
	session, err := crawlerdetect.NewWithHeaders(map[string][]string{
		"Sec-CH-UA": {`"HeadlessChrome";v="129"`},
	}, nil)
	if err != nil {
		panic(err)
	}
	fmt.Println(session.IsCrawler(), session.GetMatches())
	fmt.Println(session.IsCrawler("Amazon CloudFront"))
	fmt.Printf("%q\n", session.GetUserAgent())
	// Output:
	// true Headless
	// false
	// "\"HeadlessChrome\";v=\"129\" "
}
