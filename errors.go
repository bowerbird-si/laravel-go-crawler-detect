package crawlerdetect

type detectorError string

func (e detectorError) Error() string { return string(e) }

const (
	// ErrInputTooLong reports that a direct or header-derived user agent exceeds the byte limit.
	ErrInputTooLong detectorError = "crawlerdetect: user agent exceeds input limit"
	// ErrTooManyHeaders reports that the header map or one of its value lists exceeds its limit.
	ErrTooManyHeaders detectorError = "crawlerdetect: header count or value count exceeds limit"
	// ErrInvalidPattern reports an invalid, unsupported, or oversized custom regular expression.
	ErrInvalidPattern detectorError = "crawlerdetect: invalid pattern"
	// ErrInvalidConfig reports invalid detector limits, header names, or list sizes.
	ErrInvalidConfig detectorError = "crawlerdetect: invalid configuration"
)
