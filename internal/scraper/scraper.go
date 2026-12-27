package scraper

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"b2b-extractor/internal/domain"
	"b2b-extractor/internal/geo"

	"github.com/mxschmitt/playwright-go"
)

// ─── Seletores do Google Maps ─────────────────────────────────────────────────

const (
	selFeed          = `div[role="feed"]`
	selFeedAnchors   = `div[role="feed"] a[href*="/maps/place/"]`
	selDetailH1      = `div[role="main"] h1`
	selDetailAddress = `[data-item-id="address"]`
	selDetailPhone   = `[data-item-id^="phone:tel:"]`
	selDetailWebsite = `a[data-item-id="authority"]`
	selDetailCat     = `button[jsaction*="category"]`
)

const (
	viewportWidth  = 1366
	viewportHeight = 900
	// Lado menor da área de mapa visível, usado para escolher o zoom.
	mapViewportPx = 860

	maxScrolls     = 80
	stableScrolls  = 4 // rolagens sem novidade até considerar o fim da lista
	timeoutListing = 20 * time.Second
	timeoutH1      = 12 * time.Second
	// SaturationCount é a quantidade a partir da qual a lista é considerada
	// cheia: o Google Maps interrompe cada busca por volta de 120 resultados.
	SaturationCount = 100
)

// DefaultBaseURL é o endereço das buscas.
const DefaultBaseURL = "https://www.google.com.br/maps"

// Options ajusta o ritmo e os limites da extração.
type Options struct {
	BaseURL            string
	NavTimeout         time.Duration
	SiteTimeout        time.Duration
	DelayMin, DelayMax time.Duration
	MaxRetries         int
	SiteBrowserScan    bool
	// ScrollPause é a espera entre rolagens da lista (padrão: 1,8 s).
	ScrollPause time.Duration
}

// Query é um termo pesquisado ao redor de um ponto.
type Query struct {
	Term   string
	Center geo.Point
	CellKm float64
	Max    int // 0 = sem limite
}

// Listing é o resultado de uma busca.
type Listing struct {
	Places []domain.PlaceRef
	// Saturated indica que a lista provavelmente foi truncada pela fonte.
	Saturated bool
}

// Session executa buscas em uma aba própria. Não é segura para uso simultâneo:
// cada worker tem a sua.
type Session struct {
	opts Options
	maps *resilientSession
	site *resilientSession
	http *http.Client
}

// NewSession cria uma sessão sobre um navegador já aberto.
func NewSession(browser playwright.Browser, opts Options) *Session {
	if opts.BaseURL == "" {
		opts.BaseURL = DefaultBaseURL
	}
	if opts.ScrollPause <= 0 {
		opts.ScrollPause = 1800 * time.Millisecond
	}
	opts.MaxRetries = max(1, opts.MaxRetries)
	return &Session{
		opts: opts,
		maps: newResilientSession(browser, opts.NavTimeout),
		site: newResilientSession(browser, opts.SiteTimeout),
		http: &http.Client{Timeout: opts.SiteTimeout},
	}
}

// Close fecha as abas da sessão.
func (s *Session) Close() {
	s.maps.close()
	s.site.close()
	s.http.CloseIdleConnections()
}

// SearchURL monta o endereço de uma busca centrada em um ponto, com o zoom em
// que a célula inteira aparece na tela.
func SearchURL(base string, q Query) string {
	return fmt.Sprintf("%s/search/%s/@%.6f,%.6f,%.1fz?hl=pt-BR", strings.TrimRight(base, "/"),
		url.PathEscape(q.Term), q.Center.Lat, q.Center.Lng, geo.ZoomFor(q.Center.Lat, q.CellKm, mapViewportPx))
}

// retry repete fn após falhas passageiras. Bloqueio, cancelamento e navegador
// fechado encerram na hora.
func (s *Session) retry(ctx context.Context, fn func() error) error {
	var err error
	for attempt := 1; attempt <= s.opts.MaxRetries; attempt++ {
		if err = fn(); err == nil || errors.Is(err, domain.ErrBlocked) || ctx.Err() != nil || !s.maps.browser.IsConnected() {
			return err
		}
		if attempt < s.opts.MaxRetries {
			s.maps.close()
			if werr := sleep(ctx, time.Duration(attempt)*2*time.Second); werr != nil {
				return werr
			}
		}
	}
	return err
}

// Search lista os estabelecimentos de um termo ao redor de um ponto.
func (s *Session) Search(ctx context.Context, q Query) (Listing, error) {
	var out Listing
	err := s.retry(ctx, func() error {
		if err := sleep(ctx, between(s.opts.DelayMin, s.opts.DelayMax)); err != nil {
			return err
		}
		if err := s.navigate(ctx, SearchURL(s.opts.BaseURL, q)); err != nil {
			return err
		}
		kind, err := s.waitListing(ctx)
		if err != nil {
			return err
		}
		switch kind {
		case "vazio":
			out = Listing{}
			return nil
		case "local":
			// Resultado único: o Maps abre o estabelecimento diretamente.
			name, err := s.maps.eval(ctx, "ler nome", `sel => document.querySelector(sel)?.innerText || ""`, selDetailH1)
			if err != nil {
				return err
			}
			out = Listing{Places: []domain.PlaceRef{refFromURL(s.maps.url(), stringFromJS(name))}}
			return nil
		}
		reachedEnd, err := s.scrollFeed(ctx, q.Max)
		if err != nil {
			return err
		}
		places, err := s.readFeed(ctx)
		if err != nil {
			return err
		}
		if len(places) == 0 {
			return errors.New("a lista de resultados veio vazia")
		}
		if q.Max > 0 && len(places) > q.Max {
			places = places[:q.Max]
			reachedEnd = false
		}
		out = Listing{Places: places, Saturated: len(places) >= SaturationCount && (q.Max == 0 || reachedEnd)}
		return nil
	})
	return out, err
}

// navigate abre uma página do Maps e confere se a fonte pediu para parar.
func (s *Session) navigate(ctx context.Context, target string) error {
	status, err := s.maps.gotoURL(ctx, target)
	if err != nil {
		return err
	}
	if status == http.StatusTooManyRequests || status == http.StatusForbidden {
		return fmt.Errorf("%w (HTTP %d)", domain.ErrBlocked, status)
	}
	return s.checkBlocked(ctx)
}

func (s *Session) checkBlocked(ctx context.Context) error {
	v, err := s.maps.eval(ctx, "verificar bloqueio", `() => {
		if (location.pathname.startsWith("/sorry") ||
			document.querySelector('#captcha-form, iframe[src*="recaptcha"], iframe[title*="CAPTCHA"]')) return "captcha";
		if (location.hostname.startsWith("consent.")) {
			// Tela de cookies: escolhe a opção que menos compartilha dados.
			const reject = Array.from(document.querySelectorAll("button, input[type=submit]"))
				.find(b => /rejeitar tudo|recusar tudo|reject all/i.test(b.innerText || b.value || b.ariaLabel || ""));
			if (reject) { reject.click(); return "consentimento"; }
			return "captcha";
		}
		return "";
	}`)
	if err != nil {
		return err
	}
	switch stringFromJS(v) {
	case "captcha":
		return fmt.Errorf("%w: foi pedida uma verificação humana", domain.ErrBlocked)
	case "consentimento":
		return sleep(ctx, 3*time.Second)
	}
	return nil
}

// waitListing espera a página definir se há lista, um único local ou nada.
func (s *Session) waitListing(ctx context.Context) (string, error) {
	deadline := time.Now().Add(timeoutListing)
	for time.Now().Before(deadline) {
		v, err := s.maps.eval(ctx, "aguardar resultados", `([feed, anchors, h1]) => {
			if (document.querySelector(anchors)) return "lista";
			const title = document.querySelector(h1);
			if (title && title.innerText.trim() && location.pathname.includes("/maps/place/")) return "local";
			const main = document.querySelector('[role="main"]') || document.body;
			if (/não (?:conseguiu |foi possível )?encontr|nenhum resultado|can't find|no results/i.test(main?.innerText || "")) return "vazio";
			return "";
		}`, []any{selFeed, selFeedAnchors, selDetailH1})
		if err != nil {
			return "", err
		}
		if kind := stringFromJS(v); kind != "" {
			return kind, nil
		}
		if err := sleep(ctx, 350*time.Millisecond); err != nil {
			return "", err
		}
	}
	if err := s.checkBlocked(ctx); err != nil {
		return "", err
	}
	return "", errors.New("os resultados não carregaram a tempo")
}

// scrollFeed rola a lista até a mensagem de fim, até max itens ou até várias
// rolagens seguidas não trazerem novidade. Uma única contagem repetida não
// basta: em conexões lentas ela ocorre no meio da lista.
func (s *Session) scrollFeed(ctx context.Context, limit int) (bool, error) {
	last, stable := -1, 0
	for i := 0; i < maxScrolls && stable < stableScrolls; i++ {
		v, err := s.maps.eval(ctx, "rolar resultados", `([feedSel, anchorSel]) => {
			const feed = document.querySelector(feedSel);
			if (!feed) return { count: 0, end: true };
			feed.scrollTo({ top: feed.scrollHeight, behavior: "smooth" });
			return {
				count: document.querySelectorAll(anchorSel).length,
				end: /final da lista|fim da lista|end of the list/i.test(feed.innerText),
			};
		}`, []any{selFeed, selFeedAnchors})
		if err != nil {
			return false, err
		}
		state := mapFromJS(v)
		count := intFromJS(state["count"])
		if end, _ := state["end"].(bool); end {
			return true, nil
		}
		if limit > 0 && count >= limit {
			return false, nil
		}
		if count == last {
			stable++
		} else {
			last, stable = count, 0
		}
		if err := sleep(ctx, between(s.opts.ScrollPause, s.opts.ScrollPause*7/5)); err != nil {
			return false, err
		}
	}
	return false, nil
}

func (s *Session) readFeed(ctx context.Context) ([]domain.PlaceRef, error) {
	v, err := s.maps.eval(ctx, "ler resultados", `sel => Array.from(document.querySelectorAll(sel))
		.map(a => ({ href: a.href, name: a.getAttribute("aria-label") || "" }))`, selFeedAnchors)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []domain.PlaceRef
	for _, item := range mapsFromJS(v) {
		ref := refFromURL(stringFromJS(item["href"]), stringFromJS(item["name"]))
		key := ref.PlaceID
		if key == "" {
			key = ref.URL
		}
		if ref.URL != "" && !seen[key] {
			seen[key] = true
			out = append(out, ref)
		}
	}
	return out, nil
}

var (
	rePlaceID = regexp.MustCompile(`!1s(0x[0-9a-fA-F]+:0x[0-9a-fA-F]+)`)
	reLatLng  = regexp.MustCompile(`!3d(-?\d+(?:\.\d+)?)!4d(-?\d+(?:\.\d+)?)`)
)

// refFromURL lê o identificador e as coordenadas que o Maps inclui no endereço
// de cada estabelecimento.
func refFromURL(raw, name string) domain.PlaceRef {
	ref := domain.PlaceRef{URL: raw, Name: name}
	decoded, err := url.PathUnescape(raw)
	if err != nil {
		decoded = raw
	}
	if m := rePlaceID.FindStringSubmatch(decoded); m != nil {
		ref.PlaceID = strings.ToLower(m[1])
	}
	if m := reLatLng.FindStringSubmatch(decoded); m != nil {
		lat, err1 := strconv.ParseFloat(m[1], 64)
		lng, err2 := strconv.ParseFloat(m[2], 64)
		if p := (geo.Point{Lat: lat, Lng: lng}); err1 == nil && err2 == nil && p.Valid() {
			ref.Lat, ref.Lng, ref.HasGeo = lat, lng, true
		}
	}
	return ref
}

// Details abre um estabelecimento e lê seus dados públicos.
func (s *Session) Details(ctx context.Context, ref domain.PlaceRef) (domain.Business, error) {
	var out domain.Business
	err := s.retry(ctx, func() error {
		if err := sleep(ctx, between(s.opts.DelayMin, s.opts.DelayMax)); err != nil {
			return err
		}
		if err := s.navigate(ctx, ref.URL); err != nil {
			return err
		}
		snap, err := s.waitDetails(ctx)
		if err != nil {
			return err
		}
		get := func(k string) string { return stringFromJS(snap[k]) }
		out = domain.Business{
			Name:      get("name"),
			Address:   afterLabel(get("address")),
			Phone:     strings.TrimPrefix(get("phone"), "phone:tel:"),
			Website:   get("website"),
			Instagram: get("instagram"),
			Category:  get("category"),
			PlaceID:   ref.PlaceID, MapsURL: ref.URL, Lat: ref.Lat, Lng: ref.Lng, HasGeo: ref.HasGeo,
		}
		if !out.HasGeo {
			now := refFromURL(s.maps.url(), "")
			out.Lat, out.Lng, out.HasGeo = now.Lat, now.Lng, now.HasGeo
			if out.PlaceID == "" {
				out.PlaceID = now.PlaceID
			}
		}
		return nil
	})
	return out, err
}

// afterLabel remove o rótulo de acessibilidade ("Endereço: ").
func afterLabel(s string) string {
	if label, rest, ok := strings.Cut(s, ": "); ok && !strings.ContainsAny(label, ",0123456789") {
		return strings.TrimSpace(rest)
	}
	return s
}

func (s *Session) waitDetails(ctx context.Context) (map[string]any, error) {
	deadline := time.Now().Add(timeoutH1)
	for {
		v, err := s.maps.eval(ctx, "ler estabelecimento", `([h1, address, phone, website, category]) => {
			const attr = (sel, name) => document.querySelector(sel)?.getAttribute(name) || "";
			const text = sel => (document.querySelector(sel)?.innerText || "").trim();
			return {
				name: text(h1),
				address: attr(address, "aria-label"),
				phone: attr(phone, "data-item-id"),
				website: attr(website, "href"),
				category: text(category),
				instagram: document.querySelector('[role="main"] a[href*="instagram.com"]')?.href || "",
			};
		}`, []any{selDetailH1, selDetailAddress, selDetailPhone, selDetailWebsite, selDetailCat})
		if err != nil {
			return nil, err
		}
		snap := mapFromJS(v)
		if stringFromJS(snap["name"]) != "" {
			// Endereço e telefone podem surgir logo após o título.
			if stringFromJS(snap["address"]) != "" || time.Now().After(deadline.Add(-timeoutH1+2*time.Second)) {
				return snap, nil
			}
		} else if time.Now().After(deadline) {
			if err := s.checkBlocked(ctx); err != nil {
				return nil, err
			}
			return nil, errors.New("a página do estabelecimento não carregou a tempo")
		}
		if err := sleep(ctx, 350*time.Millisecond); err != nil {
			return nil, err
		}
	}
}

// Alive informa se o navegador da sessão continua aberto.
func (s *Session) Alive() bool { return s.maps.browser.IsConnected() }
