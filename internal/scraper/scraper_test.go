package scraper

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"b2b-extractor/internal/browser"
	"b2b-extractor/internal/domain"
	"b2b-extractor/internal/geo"
	"b2b-extractor/internal/simulator"
)

func TestSearchURL(t *testing.T) {
	got := SearchURL(DefaultBaseURL, Query{Term: "clínica/estética", Center: geo.Point{Lat: -8.05, Lng: -34.88}, CellKm: 4})
	if got != "https://www.google.com.br/maps/search/cl%C3%ADnica%2Fest%C3%A9tica/@-8.050000,-34.880000,14.0z?hl=pt-BR" {
		t.Error(got)
	}
}

func TestRefFromURL(t *testing.T) {
	r := refFromURL("https://www.google.com/maps/place/X/data=!4m7!3m6!1s0x7AB:0xCd!8m2!3d-8.0501!4d-34.8812!16s?hl=pt", "X")
	if r.PlaceID != "0x7ab:0xcd" || !r.HasGeo || r.Lat != -8.0501 || r.Lng != -34.8812 {
		t.Errorf("%+v", r)
	}
	if r := refFromURL("https://www.google.com/maps/place/X", "X"); r.HasGeo || r.PlaceID != "" {
		t.Errorf("%+v", r)
	}
}

func TestInstagramIn(t *testing.T) {
	for in, want := range map[string]string{
		`<a href="https://www.instagram.com/p/x/"><a href="https://instagram.com/loja.a/?x=1">`: "https://www.instagram.com/loja.a/",
		`{"sameAs":["https:\/\/www.instagram.com\/loja_b\/"]}`:                                  "https://www.instagram.com/loja_b/",
		`instagram.com/agencia instagram.com/loja instagram.com/loja`:                           "https://www.instagram.com/loja/",
		`<a href="https://instagram.com/">`:                                                     "",
		`sem links`:                                                                             "",
	} {
		if got := instagramIn(in); got != want {
			t.Errorf("%q = %q", in, got)
		}
	}
}

func TestAfterLabel(t *testing.T) {
	for in, want := range map[string]string{
		"Endereço: R. A, 1 - Recife - PE": "R. A, 1 - Recife - PE", "R. B, 2: fundos": "R. B, 2: fundos", "": "",
	} {
		if got := afterLabel(in); got != want {
			t.Errorf("%q = %q", in, got)
		}
	}
}

// Os testes abaixo usam um navegador real contra o simulador local. São
// ignorados quando não há navegador ou componente de automação.
func session(t *testing.T) (*Session, *simulator.Server, string, *browser.Manager) {
	t.Helper()
	if testing.Short() {
		t.Skip("teste com navegador")
	}
	t.Parallel()
	cache := os.Getenv("MAP_EXTRACTOR_TEST_CACHE")
	if cache == "" {
		dir, err := os.UserCacheDir()
		if err != nil {
			t.Skip(err)
		}
		cache = filepath.Join(dir, "MapExtractor")
	}
	m := browser.NewManager(cache, func(s string) { t.Log(s) })
	b, err := m.Acquire(context.Background(), browser.Options{Headless: true, Path: os.Getenv("MAP_EXTRACTOR_BROWSER")})
	if err != nil {
		t.Skipf("sem navegador para o teste: %v", err)
	}
	sim := simulator.New()
	srv := httptest.NewServer(sim)
	s := NewSession(b, Options{BaseURL: srv.URL + "/maps", NavTimeout: 10 * time.Second, SiteTimeout: 5 * time.Second, MaxRetries: 2, SiteBrowserScan: true, ScrollPause: 700 * time.Millisecond})
	t.Cleanup(func() { s.Close(); m.Release(); m.Close(); srv.Close() })
	return s, sim, srv.URL, m
}

func TestBrowserExtraction(t *testing.T) {
	s, sim, base, _ := session(t)
	ctx := context.Background()
	q := Query{Term: "Dentista", Center: simulator.Center, CellKm: 4}

	l, err := s.Search(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	// O simulador pausa no meio da lista: parar na primeira contagem repetida
	// perderia empresas.
	if len(l.Places) != sim.PerTerm || l.Saturated {
		t.Errorf("%d empresas, cheia=%v", len(l.Places), l.Saturated)
	}
	q.Max = 25
	if l, err = s.Search(ctx, q); err != nil || len(l.Places) != 25 {
		t.Errorf("limite: %d %v", len(l.Places), err)
	}

	b, err := s.Details(ctx, l.Places[0])
	if err != nil {
		t.Fatal(err)
	}
	if b.Name != "Dentista Modelo 1" || b.Phone == "" || b.Address[:9] != "R. Modelo" || b.Category != "Dentista" || !b.HasGeo || b.PlaceID == "" {
		t.Errorf("%+v", b)
	}
	for site, want := range map[string]string{
		"/site/1-0": "https://www.instagram.com/modelo_1_0/", // no HTML
		"/site/1-1": "https://www.instagram.com/modelo_1_1/", // criado por JavaScript
		"/site/1-2": "",
	} {
		if got, err := s.FindInstagram(ctx, base+site); err != nil || got != want {
			t.Errorf("%s = %q %v", site, got, err)
		}
	}

	q.Max = 0
	q.Term = "nada"
	if l, err = s.Search(ctx, q); err != nil || len(l.Places) != 0 {
		t.Errorf("sem resultados: %+v %v", l, err)
	}
	q.Term = "único"
	if l, err = s.Search(ctx, q); err != nil || len(l.Places) != 1 || !l.Places[0].HasGeo {
		t.Errorf("resultado único: %+v %v", l, err)
	}

	sim.PerTerm = 300
	q.Term = "Lotado"
	if l, err = s.Search(ctx, q); err != nil || len(l.Places) != 120 || !l.Saturated {
		t.Errorf("lista cheia: %d %v %v", len(l.Places), l.Saturated, err)
	}
}

func TestBrowserStopsWhenBlockedAndCancels(t *testing.T) {
	s, sim, _, _ := session(t)
	ctx, cancel := context.WithCancelCause(context.Background())
	pause := errors.New("pausa")
	time.AfterFunc(1500*time.Millisecond, func() { cancel(pause) })
	begin := time.Now()
	if _, err := s.Search(ctx, Query{Term: "quebrado", Center: simulator.Center, CellKm: 4}); !errors.Is(err, pause) {
		t.Errorf("cancelamento: %v", err)
	}
	if time.Since(begin) > 4*time.Second {
		t.Error("o cancelamento demorou")
	}

	sim.Blocked = true
	begin = time.Now()
	_, err := s.Search(context.Background(), Query{Term: "x", Center: simulator.Center, CellKm: 4})
	if !errors.Is(err, domain.ErrBlocked) || sim.Visits["/sorry/index"] != 1 {
		t.Errorf("%v após %d tentativas", err, sim.Visits["/sorry/index"])
	}
}

func TestBrowserProfiles(t *testing.T) {
	_, _, base, m := session(t)
	b, err := m.Acquire(context.Background(), browser.Options{Headless: true})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Release()
	r := NewProfileReader(b, 10*time.Second)
	defer r.Close()
	if d, err := r.Description(context.Background(), base+"/perfil/ok"); err != nil || d != "12,5 mil seguidores, 300 seguindo, 45 posts" {
		t.Errorf("%q %v", d, err)
	}
	for path, want := range map[string]error{"privado": ErrLoginWall, "inexistente": ErrNoProfile, "limite": domain.ErrBlocked} {
		if _, err := r.Description(context.Background(), base+"/perfil/"+path); !errors.Is(err, want) {
			t.Errorf("%s: %v", path, err)
		}
	}

	off := httptest.NewServer(nil)
	off.Close()
	_, err = r.Description(context.Background(), off.URL)
	if !errors.Is(err, ErrConnection) || strings.Contains(err.Error(), "Goto") {
		t.Errorf("sem conexão: %v", err)
	}
}
