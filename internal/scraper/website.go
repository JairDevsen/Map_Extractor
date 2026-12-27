package scraper

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"b2b-extractor/internal/textnorm"
)

const (
	maxSiteBytes  = 3 << 20
	siteUserAgent = "MapExtractor/2.0 (aplicativo desktop)"
)

var reInstaLink = regexp.MustCompile(`(?i)(?:www\.)?instagram\.com/[a-z0-9_.@%/-]+`)

// FindInstagram procura o perfil do Instagram divulgado no site da empresa.
// Primeiro faz uma leitura HTTP simples, que resolve a maioria dos casos sem
// custo de memória; só abre o site no navegador quando ele monta o conteúdo por
// JavaScript.
func (s *Session) FindInstagram(ctx context.Context, website string) (string, error) {
	if !strings.HasPrefix(website, "http") {
		return "", nil
	}
	body, err := s.fetch(ctx, website)
	if err == nil {
		if found := instagramIn(body); found != "" {
			return found, nil
		}
		if !needsBrowser(body) {
			return "", nil
		}
	}
	if ctx.Err() != nil {
		return "", context.Cause(ctx)
	}
	if !s.opts.SiteBrowserScan {
		return "", err
	}
	defer s.site.close() // não manter sites de terceiros abertos na memória
	if _, err := s.site.gotoURL(ctx, website); err != nil {
		return "", err
	}
	// Dá tempo para o JavaScript montar o rodapé, onde o link costuma estar.
	for i := 0; i < 4; i++ {
		v, err := s.site.eval(ctx, "procurar Instagram no site", `() => Array.from(document.querySelectorAll('a[href*="instagram.com"]')).map(a => a.href).join(" ")`)
		if err != nil {
			return "", err
		}
		if found := instagramIn(stringFromJS(v)); found != "" {
			return found, nil
		}
		if err := sleep(ctx, 700*time.Millisecond); err != nil {
			return "", err
		}
	}
	return "", nil
}

func (s *Session) fetch(ctx context.Context, website string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, website, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", siteUserAgent)
	req.Header.Set("Accept", "text/html")
	req.Header.Set("Accept-Language", "pt-BR,pt;q=0.9")
	resp, err := s.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("o site respondeu HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSiteBytes))
	return string(body), err
}

// instagramIn devolve o perfil mais citado no texto; em empate, o primeiro.
func instagramIn(body string) string {
	body = strings.ReplaceAll(body, `\/`, "/") // links dentro de JSON
	count := map[string]int{}
	best := ""
	for _, link := range reInstaLink.FindAllString(body, -1) {
		user := textnorm.Instagram(strings.TrimRight(link, "."))
		if user == "" {
			continue
		}
		if count[user]++; best == "" || count[user] > count[best] {
			best = user
		}
	}
	return textnorm.InstagramURL(best)
}

// needsBrowser reconhece páginas quase sem links, típicas de aplicações
// montadas por JavaScript.
func needsBrowser(body string) bool {
	return strings.Count(strings.ToLower(body), "<a ") < 3 && strings.Contains(strings.ToLower(body), "<script")
}
