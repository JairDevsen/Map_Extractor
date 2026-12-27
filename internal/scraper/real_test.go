//go:build real

package scraper

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"b2b-extractor/internal/browser"
	"b2b-extractor/internal/geo"
)

// TestRealSites confere os seletores nos sites de verdade, com poucas páginas.
// Rode só quando as extrações pararem de encontrar dados:
//
//	go test -tags real -run TestRealSites -v ./internal/scraper
func TestRealSites(t *testing.T) {
	dir, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	m := browser.NewManager(filepath.Join(dir, "MapExtractor"), func(s string) { t.Log(s) })
	defer m.Close()
	b, err := m.Acquire(context.Background(), browser.Options{Headless: true})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Release()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()

	s := NewSession(b, Options{BaseURL: "https://www.google.com/maps", NavTimeout: 30 * time.Second, SiteTimeout: 10 * time.Second, MaxRetries: 1,
		DelayMin: 2 * time.Second, DelayMax: 3 * time.Second})
	defer s.Close()
	center := geo.Point{Lat: -8.0476, Lng: -34.8770}
	l, err := s.Search(ctx, Query{Term: "dentista", Center: center, CellKm: 2, Max: 8})
	if err != nil {
		t.Errorf("busca: %v", err)
	}
	t.Logf("%d empresas na lista", len(l.Places))
	for i, p := range l.Places {
		t.Logf("  geo=%v, a %.1f km do centro", p.HasGeo, geo.DistanceKm(center, geo.Point{Lat: p.Lat, Lng: p.Lng}))
		if i >= 2 {
			continue
		}
		d, err := s.Details(ctx, p)
		if err != nil || d.Name == "" || d.Address == "" {
			t.Errorf("detalhes: %v (nome=%v endereço=%v)", err, d.Name != "", d.Address != "")
		}
		t.Logf("  telefone=%v site=%v instagram=%v categoria=%q endereço=%q", d.Phone != "", d.Website != "", d.Instagram != "", d.Category, d.Address)
	}
}
