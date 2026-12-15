package crawlerdetect

import (
	"net/http"
	"slices"
	"strings"
)

const sapiPrefix = "HTTP_"

func normaliseHeaderName(key string) string {
	name := []byte(key)
	for i, b := range name {
		if b >= 'a' && b <= 'z' {
			name[i] = b - ('a' - 'A')
		}
	}
	if strings.HasPrefix(string(name), sapiPrefix) {
		name = name[len(sapiPrefix):]
	}
	for i, b := range name {
		if b == '-' {
			name[i] = '_'
		}
	}
	return string(name)
}

func (d *Detector) addHeaders(headers []string) {
	for _, header := range headers {
		name := normaliseHeaderName(header)
		if _, exists := d.headerIndices[name]; exists {
			continue
		}
		d.headerIndices[name] = len(d.headers)
		d.headers = append(d.headers, sapiPrefix+name)
		d.maxHeaderLength = max(d.maxHeaderLength, len(name))
	}
}

// CheckHeaders derives a user agent from HTTP headers, as in PHP's
// CrawlerDetect::setUserAgent(null), then checks it with Default.
func CheckHeaders(headers http.Header) (Result, error) { return Default().CheckHeaders(headers) }

// CheckHeaders derives and checks the user agent from an http.Header, like PHP's
// CrawlerDetect::setHttpHeaders() followed by CrawlerDetect::isCrawler().
func (d *Detector) CheckHeaders(headers http.Header) (Result, error) {
	return d.CheckHeaderValues(headers)
}

// IsCrawlerHeaders reports whether a header-derived user agent matches, like
// PHP's CrawlerDetect::isCrawler() after setting headers. Rejected headers
// return false.
func (d *Detector) IsCrawlerHeaders(headers http.Header) bool {
	result, _ := d.CheckHeaders(headers)
	return result.Crawler
}

// CheckHeaderMap accepts scalar header values like PHP's CrawlerDetect::setHttpHeaders().
func (d *Detector) CheckHeaderMap(headers map[string]string) (Result, error) {
	values, err := d.headerMapValues(headers)
	if err != nil {
		return Result{}, err
	}
	return d.CheckHeaderValues(values)
}

// CheckHeaderValues accepts multivalued headers like PHP's
// CrawlerDetect::setHttpHeaders(). If keys normalize to the same header, the
// last key in bytewise sort order wins.
func (d *Detector) CheckHeaderValues(headers map[string][]string) (Result, error) {
	userAgent, err := d.headerUserAgent(headers)
	if err != nil {
		return Result{}, err
	}
	return d.Check(userAgent)
}

func (d *Detector) headerMapValues(headers map[string]string) (map[string][]string, error) {
	if len(headers) > d.maxHeaders {
		return nil, ErrTooManyHeaders
	}
	values := make(map[string][]string)
	maxKeyLen := d.maxHeaderLength + len(sapiPrefix)
	for key, value := range headers {
		if len(key) <= maxKeyLen {
			values[key] = []string{value}
		}
	}
	return values, nil
}

func (d *Detector) headerUserAgent(headers map[string][]string) (string, error) {
	if len(headers) > d.maxHeaders {
		return "", ErrTooManyHeaders
	}

	keys := make([]string, 0, len(headers))
	for key, values := range headers {
		if len(values) > d.maxHeaderValues {
			return "", ErrTooManyHeaders
		}
		if len(key) <= d.maxHeaderLength+len(sapiPrefix) {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	// Keep the winning key for each configured header, in derivation order.
	selected := make([]string, len(d.headers))
	for _, key := range keys {
		if index, ok := d.headerIndices[normaliseHeaderName(key)]; ok {
			selected[index] = key
		}
	}

	remaining := d.maxInputBytes
	for _, key := range selected {
		if key == "" {
			continue
		}
		remaining-- // Trailing space for a present header, even with no values.
		if remaining < 0 {
			return "", ErrInputTooLong
		}
		for i, value := range headers[key] {
			if i != 0 {
				remaining -= len(", ")
			}
			if len(value) > remaining {
				return "", ErrInputTooLong
			}
			remaining -= len(value)
		}
	}

	var userAgent strings.Builder
	userAgent.Grow(d.maxInputBytes - remaining)
	for _, key := range selected {
		if key == "" {
			continue
		}
		for i, value := range headers[key] {
			if i != 0 {
				userAgent.WriteString(", ")
			}
			userAgent.WriteString(value)
		}
		userAgent.WriteByte(' ')
	}
	return userAgent.String(), nil
}
