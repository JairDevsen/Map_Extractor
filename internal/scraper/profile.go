package scraper

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"b2b-extractor/internal/domain"

	"github.com/mxschmitt/playwright-go"
)

// Resultados esperados ao abrir um perfil público.
var (
	ErrLoginWall = errors.New("o Instagram pediu login para exibir este perfil")
	ErrNoProfile = errors.New("perfil inexistente ou removido")
)

// ProfileReader lê a descrição pública de perfis do Instagram, a mesma exibida
// em prévias de links. Não faz login.
type ProfileReader struct{ tab *resilientSession }

// NewProfileReader cria um leitor sobre um navegador já aberto.
func NewProfileReader(browser playwright.Browser, navTimeout time.Duration) *ProfileReader {
	return &ProfileReader{tab: newResilientSession(browser, navTimeout)}
}

// Close fecha a aba do leitor.
func (r *ProfileReader) Close() { r.tab.close() }

// Description devolve o conteúdo de og:description do perfil.
func (r *ProfileReader) Description(ctx context.Context, profileURL string) (string, error) {
	status, err := r.tab.gotoURL(ctx, profileURL)
	switch {
	case err != nil:
		return "", err
	case status == http.StatusTooManyRequests:
		return "", fmt.Errorf("%w (Instagram, HTTP 429)", domain.ErrBlocked)
	case status == http.StatusNotFound:
		return "", ErrNoProfile
	}
	for i := 0; i < 8; i++ {
		v, err := r.tab.eval(ctx, "ler perfil", `() => ({
			login: location.pathname.startsWith("/accounts/login"),
			challenge: location.pathname.startsWith("/challenge"),
			description: document.querySelector('meta[property="og:description"]')?.content || "",
		})`)
		if err != nil {
			return "", err
		}
		state := mapFromJS(v)
		if challenge, _ := state["challenge"].(bool); challenge {
			return "", fmt.Errorf("%w: o Instagram pediu uma verificação", domain.ErrBlocked)
		}
		if login, _ := state["login"].(bool); login {
			return "", ErrLoginWall
		}
		if d := stringFromJS(state["description"]); d != "" {
			return d, nil
		}
		if err := sleep(ctx, 400*time.Millisecond); err != nil {
			return "", err
		}
	}
	return "", ErrLoginWall
}
