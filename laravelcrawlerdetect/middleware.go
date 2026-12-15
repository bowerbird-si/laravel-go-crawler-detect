package laravelcrawlerdetect

import (
	"context"
	"errors"
	"net/http"
	"sync"

	"github.com/bowerbird-si/laravel-go-crawler-detect"
	laravel "go.laravel.com"
	"go.laravel.com/web"
)

// Middleware adds lazy per-request state for PHP's Request::crawler() and
// Request::isCrawler() macros. The zero value uses the application detector.
type Middleware struct {
	// Detector overrides the CrawlerDetect matcher for this middleware's stack.
	Detector *crawlerdetect.Detector
}

type requestKey struct{}

// unitToken identifies one Laravel unit of work (each incoming HTTP request
// created by go.laravel.com/web). Every Kernel.request attaches a fresh scope
// unit, while derived contexts within the same request (including timed route
// pipelines and handler context.WithCancel wrappers) share the same token.
type unitToken struct{ _ byte }

var unitTokenOnce = laravel.Once(func(context.Context) (*unitToken, error) {
	return new(unitToken), nil
})

func currentUnitToken(ctx context.Context) (tok *unitToken) {
	if ctx == nil {
		return nil
	}
	defer func() {
		if recover() != nil {
			tok = nil
		}
	}()
	tok, _ = unitTokenOnce(context.WithoutCancel(ctx))
	return tok
}

type requestScope struct {
	token *unitToken
	done  <-chan struct{}

	sessions sync.Map // *crawlerdetect.Detector -> func() *requestSession
}

type requestState struct {
	scope    *requestScope
	detector *crawlerdetect.Detector
	headers  http.Header
}

type requestSession struct {
	mu      sync.Mutex
	session *crawlerdetect.CrawlerDetect
	err     error
}

func (s *requestState) session(d *crawlerdetect.Detector, headers http.Header) *requestSession {
	load, ok := s.scope.sessions.Load(d)
	if !ok {
		// Publish one initializer even when several goroutines first query the
		// request together. No header processing is done on middleware entry.
		load, _ = s.scope.sessions.LoadOrStore(d, sync.OnceValue(func() *requestSession {
			session, err := newSession(d, headers)
			return &requestSession{session: session, err: err}
		}))
	}
	return load.(func() *requestSession)()
}

func stateFrom(ctx context.Context) *requestState {
	if ctx == nil {
		return nil
	}
	state, _ := ctx.Value(requestKey{}).(*requestState)
	if state == nil {
		return nil
	}
	tok := currentUnitToken(ctx)
	if state.scope.token != nil || tok != nil {
		if state.scope.token != tok {
			return nil
		}
		return state
	}
	if state.scope.done != nil && state.scope.done == ctx.Done() {
		return state
	}
	return nil
}

func stateForRequest(r *web.Request) *requestState {
	if r == nil || r.Request == nil {
		return nil
	}
	return stateFrom(r.Context())
}

func (s *requestState) withDetector(r *web.Request, d *crawlerdetect.Detector) *web.Request {
	if s.detector == d {
		return r
	}
	state := &requestState{scope: s.scope, detector: d, headers: r.Header}
	return r.WithContext(context.WithValue(r.Context(), requestKey{}, state))
}

// Handle installs request-local state for PHP's Request::crawler() macro. It
// reuses the session when the same detector appears again in the request stack.
func (m Middleware) Handle(r *web.Request, next web.Next) *web.Response {
	state := stateForRequest(r)
	d := m.Detector
	if d == nil {
		d = appDetector(r.Context())
	}
	if state != nil {
		return next(state.withDetector(r, d))
	}
	state = &requestState{
		scope:    &requestScope{token: currentUnitToken(r.Context()), done: r.Done()},
		detector: d,
		headers:  r.Header,
	}
	return next(r.WithContext(context.WithValue(r.Context(), requestKey{}, state)))
}

// BlockCrawlers denies requests classified by PHP's Request::isCrawler()
// matching rules. The zero value returns HTTP 403 for crawlers.
type BlockCrawlers struct {
	// Status is the denial status. Zero selects http.StatusForbidden.
	Status int
	// Message is the denial message. Empty selects "Crawler access is not allowed."
	Message string
	// Detector overrides the CrawlerDetect matcher for this middleware's stack.
	Detector *crawlerdetect.Detector
	// OnCrawler returns a custom denial after a successful crawler match.
	OnCrawler func(r *web.Request, res crawlerdetect.Result) *web.Response
}

// Handle checks the request headers as PHP's Request::isCrawler() does.
// Rejected header limits return HTTP 431 before the handler or callback runs.
func (m BlockCrawlers) Handle(r *web.Request, next web.Next) *web.Response {
	d := m.Detector
	if d == nil {
		d = requestDetector(r)
	} else if state := stateForRequest(r); state != nil {
		r = state.withDetector(r, d)
	}

	result, err := checkRequest(r, d)
	switch {
	case errors.Is(err, crawlerdetect.ErrInputTooLong), errors.Is(err, crawlerdetect.ErrTooManyHeaders):
		return web.Abortf(http.StatusRequestHeaderFieldsTooLarge, "Request headers exceed crawler detection limits.")
	case err != nil:
		return web.Fail(err)
	case !result.Crawler:
		return next(r)
	case m.OnCrawler != nil:
		return m.OnCrawler(r, result)
	default:
		status, message := m.Status, m.Message
		if status == 0 {
			status = http.StatusForbidden
		}
		if message == "" {
			message = "Crawler access is not allowed."
		}
		return web.Abortf(status, "%s", message)
	}
}
