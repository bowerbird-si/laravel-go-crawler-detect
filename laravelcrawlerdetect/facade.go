package laravelcrawlerdetect

import (
	"context"
	"errors"
	"net/http"

	"github.com/bowerbird-si/laravel-go-crawler-detect"
	"go.laravel.com/web"
)

var errMissingRequest = errors.New("laravelcrawlerdetect: request is nil or uninitialized")

// ForRequest returns the CrawlerDetect session corresponding to PHP's
// Request::crawler(). With [Middleware], repeated calls for the same detector
// return the same session. Without it, each call initializes a fresh session.
// Synchronize direct session access with any concurrent use on the same request.
func ForRequest(r *web.Request) (*crawlerdetect.CrawlerDetect, error) {
	return forRequest(r, requestDetector(r))
}

func forRequest(r *web.Request, d *crawlerdetect.Detector) (*crawlerdetect.CrawlerDetect, error) {
	if r == nil || r.Request == nil {
		return nil, errMissingRequest
	}
	if state := stateForRequest(r); state != nil {
		s := state.session(d, r.Header)
		return s.session, s.err
	}
	return newSession(d, r.Header)
}

func newSession(d *crawlerdetect.Detector, headers http.Header) (*crawlerdetect.CrawlerDetect, error) {
	session := d.NewSession()
	if err := session.SetHTTPHeader(headers); err != nil {
		return nil, err
	}
	session.SetUserAgent(nil)
	return session, nil
}

func requestDetector(r *web.Request) *crawlerdetect.Detector {
	if state := stateForRequest(r); state != nil {
		return state.detector
	}
	if r != nil && r.Request != nil {
		return appDetector(r.Context())
	}
	return crawlerdetect.Default()
}

// RequestIsCrawler evaluates the request session, like PHP's
// Request::isCrawler(). An optional agent updates the match for the current
// check while preserving the stored agent.
func RequestIsCrawler(r *web.Request, userAgent ...string) bool {
	if state := stateForRequest(r); state != nil {
		return state.session(state.detector, r.Header).isCrawler(userAgent)
	}
	session, err := ForRequest(r)
	return err == nil && session.IsCrawler(userAgent...)
}

func (s *requestSession) isCrawler(userAgent []string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err == nil && s.session.IsCrawler(userAgent...)
}

// IsCrawler corresponds to PHP's Crawler::isCrawler(). For example,
// IsCrawler(r) checks the request and IsCrawler(ctx, "Googlebot") checks an
// explicit agent. In a request scope it also records the latest match.
func IsCrawler(ctx context.Context, userAgent ...string) bool {
	if r, ok := ctx.(*web.Request); ok {
		return RequestIsCrawler(r, userAgent...)
	}
	if state := stateFrom(ctx); state != nil {
		return state.session(state.detector, state.headers).isCrawler(userAgent)
	}
	return len(userAgent) > 0 && appDetector(ctx).IsCrawler(userAgent[0])
}

// Check evaluates an explicit agent like PHP's Crawler::isCrawler($agent) and
// returns its match and any input limit error. It leaves request state intact.
func Check(ctx context.Context, userAgent string) (crawlerdetect.Result, error) {
	if r, ok := ctx.(*web.Request); ok {
		return requestDetector(r).Check(userAgent)
	}
	if state := stateFrom(ctx); state != nil {
		return state.detector.Check(userAgent)
	}
	return appDetector(ctx).Check(userAgent)
}

// CheckRequest evaluates the current headers as PHP's Request::isCrawler()
// does. It returns the match and any input limit error and records the match
// when request middleware is active.
func CheckRequest(r *web.Request) (crawlerdetect.Result, error) {
	return checkRequest(r, requestDetector(r))
}

func checkRequest(r *web.Request, d *crawlerdetect.Detector) (crawlerdetect.Result, error) {
	if r == nil || r.Request == nil {
		return crawlerdetect.Result{}, errMissingRequest
	}
	state := stateForRequest(r)
	if state == nil {
		return d.CheckHeaders(r.Header)
	}

	// Derive from the current headers even when a caller changed the
	// session's stored user agent or middleware replaced the headers.
	headers, err := newSession(d, r.Header)
	if err != nil {
		return crawlerdetect.Result{}, err
	}
	agent := headers.GetUserAgent()
	s := state.session(d, r.Header)
	if s.err != nil {
		return d.Check(agent)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// A blank, nonempty override clears the match for requests with no
	// recognized headers without falling back to the stored user agent.
	override := agent
	if override == "" {
		override = " "
	}
	crawler := s.session.IsCrawler(override)
	return crawlerdetect.Result{Crawler: crawler, Match: s.session.GetMatches(), UserAgent: agent}, s.session.LastError()
}

func sessionFrom(ctx context.Context) *requestSession {
	if r, ok := ctx.(*web.Request); ok {
		if state := stateForRequest(r); state != nil {
			return state.session(state.detector, r.Header)
		}
		return nil
	}
	if state := stateFrom(ctx); state != nil {
		return state.session(state.detector, state.headers)
	}
	return nil
}

// GetMatches returns the latest request match, like PHP's Crawler::getMatches().
// It returns an empty string when the context has no match.
func GetMatches(ctx context.Context) string {
	s := sessionFrom(ctx)
	if s == nil || s.err != nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.session.GetMatches()
}

// GetUserAgent returns the stored request agent, like PHP's
// Crawler::getUserAgent(). It returns an empty string outside a request scope.
func GetUserAgent(ctx context.Context) string {
	s := sessionFrom(ctx)
	if s == nil || s.err != nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.session.GetUserAgent()
}

// GetUAHTTPHeaders returns the active detector's configured SAPI names, like
// PHP's Crawler::getUaHttpHeaders(). It uses the bundled names outside an
// application or request middleware scope.
func GetUAHTTPHeaders(ctx context.Context) []string {
	if r, ok := ctx.(*web.Request); ok {
		return requestDetector(r).UAHeaders()
	}
	if state := stateFrom(ctx); state != nil {
		return state.detector.UAHeaders()
	}
	return appDetector(ctx).UAHeaders()
}
