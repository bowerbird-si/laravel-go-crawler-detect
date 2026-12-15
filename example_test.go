package crawlerdetect_test

import (
	"fmt"

	"github.com/bowerbird-si/laravel-go-crawler-detect"
)

// The quick start: the README shows this example, and CI runs it.
func Example() {
	fmt.Println(crawlerdetect.Version != "")
	// Output: true
}
