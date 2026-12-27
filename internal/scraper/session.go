// Package scraper lê dados públicos de empresas no Google Maps e procura o
// perfil do Instagram divulgado no site de cada uma.
//
// O navegador se apresenta como ele mesmo: não há disfarce de automação, troca
// de identidade ou contorno de bloqueios. Quando a fonte restringe o acesso, as
// funções devolvem domain.ErrBlocked e cabe a quem chamou parar.
package scraper

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/mxschmitt/playwright-go"
)

const (
	timeoutNewContext = 12 * time.Second
	timeoutNewPage    = 8 * time.Second
	timeoutClose      = 5 * time.Second
	timeoutEvaluate   = 5 * time.Second
)

type actionTimeoutError struct {
	op    string
	after time.Duration
}

func (e *actionTimeoutError) Error() string {
	return fmt.Sprintf("tempo esgotado após %s: %s", e.after, e.op)
}

type actionResult[T any] struct {
	value T
	err   error
}

// hardCall limita o tempo de uma chamada ao navegador, que pode nunca retornar
// se a aba travar, e a abandona se ctx for cancelado. Em ambos os casos a
// sessão precisa ser descartada: fechá-la libera a goroutine pendente.
func hardCall[T any](ctx context.Context, op string, timeout time.Duration, fn func() (T, error)) (T, error) {
	var zero T
	if err := ctx.Err(); err != nil {
		return zero, context.Cause(ctx)
	}
	done := make(chan actionResult[T], 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				done <- actionResult[T]{err: fmt.Errorf("%s: falha interna: %v", op, r)}
			}
		}()
		value, err := fn()
		done <- actionResult[T]{value: value, err: err}
	}()

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case result := <-done:
		return result.value, result.err
	case <-ctx.Done():
		return zero, context.Cause(ctx)
	case <-timer.C:
		return zero, &actionTimeoutError{op: op, after: timeout}
	}
}

func hardDo(ctx context.Context, op string, timeout time.Duration, fn func() error) error {
	_, err := hardCall(ctx, op, timeout, func() (struct{}, error) { return struct{}{}, fn() })
	return err
}

// IsRecoverable informa se o erro indica uma aba ou navegador perdido, caso em
// que vale a pena recriar a sessão.
func IsRecoverable(err error) bool {
	if err == nil {
		return false
	}
	var timeoutErr *actionTimeoutError
	if errors.As(err, &timeoutErr) || errors.Is(err, playwright.ErrTargetClosed) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{
		"target closed", "has been closed", "page crashed", "browser closed",
		"connection closed", "pipe closed", "eof",
	} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

// ErrConnection indica que não foi possível chegar ao servidor.
var ErrConnection = errors.New("sem conexão")

// pageError troca a mensagem técnica do navegador por uma que o usuário entende.
type pageError struct {
	msg    string
	causes []error
}

func (e *pageError) Error() string   { return e.msg }
func (e *pageError) Unwrap() []error { return e.causes }

var (
	reNetError   = regexp.MustCompile(`net::(ERR_[A-Z_]+)`)
	reConnection = regexp.MustCompile(`^ERR_(INTERNET|NAME|CONNECTION|ADDRESS_UNREACHABLE|TIMED_OUT|NETWORK|PROXY|TUNNEL)`)
)

func explain(err error, target string, timeout time.Duration) error {
	if err == nil {
		return nil
	}
	host := target
	if u, perr := url.Parse(target); perr == nil && u.Host != "" {
		host = u.Host
	}
	if errors.Is(err, playwright.ErrTimeout) {
		return &pageError{fmt.Sprintf("%s demorou mais de %s para responder", host, timeout), []error{err}}
	}
	if m := reNetError.FindStringSubmatch(err.Error()); m != nil {
		if reConnection.MatchString(m[1]) {
			return &pageError{fmt.Sprintf("não foi possível conectar a %s (%s)", host, m[1]), []error{ErrConnection, err}}
		}
		return &pageError{fmt.Sprintf("%s não pôde ser aberto (%s)", host, m[1]), []error{err}}
	}
	return err
}

// resilientSession mantém uma única aba reaproveitada entre páginas e a recria
// quando ela trava ou fecha.
type resilientSession struct {
	browser    playwright.Browser
	navTimeout time.Duration
	browserCtx playwright.BrowserContext
	page       playwright.Page
	poisoned   atomic.Bool
	lastStatus atomic.Int32 // código HTTP da última navegação da aba
}

func newResilientSession(browser playwright.Browser, navTimeout time.Duration) *resilientSession {
	return &resilientSession{browser: browser, navTimeout: navTimeout}
}

func (s *resilientSession) open(ctx context.Context) error {
	if !s.browser.IsConnected() {
		return errors.New("browser closed: o navegador foi fechado")
	}
	bctx, err := hardCall(ctx, "abrir contexto", timeoutNewContext, func() (playwright.BrowserContext, error) {
		return s.browser.NewContext(playwright.BrowserNewContextOptions{
			Viewport: &playwright.Size{Width: viewportWidth, Height: viewportHeight},
			Locale:   playwright.String("pt-BR"),
		})
	})
	if err != nil {
		return err
	}
	bctx.SetDefaultTimeout(float64(s.navTimeout / time.Millisecond))
	bctx.OnDialog(func(dialog playwright.Dialog) { _ = dialog.Dismiss() })

	page, err := hardCall(ctx, "abrir aba", timeoutNewPage, func() (playwright.Page, error) { return bctx.NewPage() })
	if err != nil {
		closeContext(bctx)
		return err
	}
	page.OnCrash(func(playwright.Page) { s.poisoned.Store(true) })
	page.OnResponse(func(r playwright.Response) {
		if r.Request().IsNavigationRequest() && r.Frame() == page.MainFrame() {
			s.lastStatus.Store(int32(r.Status()))
		}
	})

	s.browserCtx, s.page = bctx, page
	s.poisoned.Store(false)
	return nil
}

func (s *resilientSession) ensure(ctx context.Context) error {
	if s.page != nil && !s.poisoned.Load() && !s.page.IsClosed() {
		return nil
	}
	s.close()
	return s.open(ctx)
}

func (s *resilientSession) close() {
	if s.browserCtx != nil {
		closeContext(s.browserCtx)
	}
	s.browserCtx, s.page = nil, nil
}

func closeContext(bctx playwright.BrowserContext) {
	// Uma falha aqui significa que o contexto já morreu; não há o que recuperar.
	_ = hardDo(context.Background(), "fechar contexto", timeoutClose, func() error { return bctx.Close() })
}

// call executa fn na aba atual e descarta a sessão se ela deixou de ser
// confiável, inclusive após um cancelamento com uma ação ainda pendente.
func call[T any](ctx context.Context, s *resilientSession, op string, timeout time.Duration, fn func(playwright.Page) (T, error)) (T, error) {
	var zero T
	if err := s.ensure(ctx); err != nil {
		return zero, err
	}
	page := s.page
	value, err := hardCall(ctx, op, timeout, func() (T, error) { return fn(page) })
	if err != nil && (ctx.Err() != nil || IsRecoverable(err)) {
		s.close()
	}
	return value, err
}

func (s *resilientSession) eval(ctx context.Context, op, script string, args ...any) (any, error) {
	return call(ctx, s, op, timeoutEvaluate, func(page playwright.Page) (any, error) {
		v, err := page.Evaluate(script, args...)
		// A página pode trocar de documento durante a leitura (redirecionamento).
		for i := 0; i < 5 && err != nil && strings.Contains(err.Error(), "context was destroyed"); i++ {
			time.Sleep(100 * time.Millisecond)
			v, err = page.Evaluate(script, args...)
		}
		return v, err
	})
}

// gotoURL navega e devolve o código HTTP da resposta (0 se desconhecido).
func (s *resilientSession) gotoURL(ctx context.Context, target string) (int, error) {
	return call(ctx, s, "abrir a página", s.navTimeout+2*time.Second, func(page playwright.Page) (int, error) {
		var resp playwright.Response
		var err error
		interrupted := false
		// A navegação pode ser atropelada por um resto da página anterior (como a
		// página de erro do Chromium) ou por um redirecionamento da própria
		// página. Repetir uma vez distingue os dois casos.
		for i := 0; i < 2; i++ {
			s.lastStatus.Store(0)
			resp, err = page.Goto(target, playwright.PageGotoOptions{
				Timeout:   playwright.Float(float64(s.navTimeout / time.Millisecond)),
				WaitUntil: playwright.WaitUntilStateDomcontentloaded,
			})
			interrupted = err != nil && strings.Contains(err.Error(), "interrupted by another navigation")
			if !interrupted {
				break
			}
		}
		if interrupted {
			// A página redireciona sozinha: vale o destino.
			err = page.WaitForLoadState(playwright.PageWaitForLoadStateOptions{State: playwright.LoadStateDomcontentloaded})
			return int(s.lastStatus.Load()), err
		}
		// O Chromium trata respostas de erro sem conteúdo como falha de navegação,
		// mas o código (429, 404…) é justamente o que importa aqui.
		if err != nil && strings.Contains(err.Error(), "ERR_HTTP_RESPONSE_CODE_FAILURE") {
			for i := 0; i < 20; i++ {
				if status := s.lastStatus.Load(); status != 0 {
					return int(status), nil
				}
				time.Sleep(25 * time.Millisecond)
			}
		}
		if err != nil || resp == nil {
			return 0, explain(err, target, s.navTimeout)
		}
		return resp.Status(), nil
	})
}

func (s *resilientSession) url() string {
	if s.page == nil {
		return ""
	}
	return s.page.URL()
}

// sleep espera respeitando o cancelamento.
func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return context.Cause(ctx)
	case <-timer.C:
		return nil
	}
}

// between sorteia uma espera, para distribuir as requisições no tempo.
func between(lo, hi time.Duration) time.Duration {
	if hi <= lo {
		return lo
	}
	return lo + time.Duration(rand.Int63n(int64(hi-lo)))
}
