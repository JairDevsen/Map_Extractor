package geocode

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"b2b-extractor/internal/geo"
)

var ctx = context.Background()

func TestSearchCities(t *testing.T) {
	if n := len(cities()); n != 5571 {
		t.Fatalf("%d municípios", n)
	}
	for q, want := range map[string]string{
		"recife": "Recife, PE", "sao paulo": "São Paulo, SP", "São P": "São Paulo, SP",
		"bom jesus pi": "Bom Jesus, PI", "rio de jan": "Rio de Janeiro, RJ", "Olinda Pernambuco": "Olinda, PE",
	} {
		if got := SearchCities(q, 5); len(got) == 0 || got[0].Label != want {
			t.Errorf("%q -> %+v", q, got)
		}
	}
	if got := SearchCities("xyzxyz", 5); got == nil || len(got) != 0 {
		t.Errorf("%v", got)
	}
}

func TestNearestCity(t *testing.T) {
	if got := NearestCity(geo.Point{Lat: -8.06, Lng: -34.89}); got.City != "Recife" {
		t.Errorf("%+v", got)
	}
	if got := NearestCity(geo.Point{Lat: 40, Lng: 0}); got.City != "" {
		t.Errorf("ponto fora do Brasil: %+v", got)
	}
}

func server(t *testing.T, body string, status int) (*httptest.Server, *[]*http.Request) {
	reqs := &[]*http.Request{}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*reqs = append(*reqs, r)
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	t.Cleanup(s.Close)
	return s, reqs
}

func TestPhoton(t *testing.T) {
	s, reqs := server(t, `{"features":[{"geometry":{"coordinates":[-34.9,-8.12]},"properties":{"name":"Boa Viagem","type":"district","city":"Recife","state":"Pernambuco","country":"Brasil"}}]}`, 200)
	c := New()
	c.Configure(Photon, s.URL)
	for range 2 {
		got := c.Suggest(ctx, "Boa Viagem, Recife")
		if last := got[len(got)-1]; last.Label != "Boa Viagem, Recife, PE" || last.Lat != -8.12 || last.Source != "online" {
			t.Errorf("%+v", got)
		}
	}
	if len(*reqs) != 1 || (*reqs)[0].UserAgent() != UserAgent {
		t.Errorf("cache ou identificação: %d requisições", len(*reqs))
	}
}

func TestNominatimNeverAutocompletes(t *testing.T) {
	s, reqs := server(t, `[{"lat":"-8.1","lon":"-34.9","name":"Avenida Boa Viagem","address":{"road":"Avenida Boa Viagem","city":"Recife","state":"Pernambuco","country":"Brasil"}}]`, 200)
	c := New()
	c.Configure(Nominatim, s.URL)
	c.Suggest(ctx, "avenida boa viagem")
	if len(*reqs) != 0 {
		t.Error("o Nominatim proíbe autocompletar")
	}
	got, err := c.Search(ctx, "avenida boa viagem")
	if err != nil || len(got) != 1 || got[0].Label != "Avenida Boa Viagem, Recife, PE" {
		t.Errorf("%+v %v", got, err)
	}
}

func TestFailuresFallBackToLocalData(t *testing.T) {
	s, _ := server(t, "erro", 500)
	c := New()
	c.Configure(Photon, s.URL)
	if got := c.Suggest(ctx, "Recife"); len(got) == 0 || got[0].City != "Recife" {
		t.Errorf("%+v", got)
	}
	if got := c.Reverse(ctx, geo.Point{Lat: -8.06, Lng: -34.89}); got.Label != "Próximo a Recife, PE" || got.Lat != -8.06 {
		t.Errorf("%+v", got)
	}
	if _, err := c.Search(ctx, "rua que não existe 999"); err == nil {
		t.Error("uma busca explícita deveria informar a falha")
	}
}

func TestPublicPhotonFallsBackToNominatim(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.URL.Path != "/search" {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.Write([]byte(`[{"lat":"-8.1","lon":"-34.9","display_name":"Rua dos Navegantes, Recife","address":{"road":"Rua dos Navegantes","city":"Recife","state":"Pernambuco","country":"Brasil"}}]`))
	}))
	defer srv.Close()
	old := defaultURLs
	defaultURLs = map[string]string{Photon: srv.URL, Nominatim: srv.URL}
	defer func() { defaultURLs = old }()

	c := New()
	c.Configure(Photon, "")
	if got, err := c.Search(context.Background(), "rua dos navegantes 100"); err != nil || len(got) != 1 || got[0].City != "Recife" {
		t.Errorf("%+v %v", got, err)
	}
	paths = nil
	c.Configure(Photon, srv.URL+"/proprio")
	if _, err := c.Search(context.Background(), "rua dos navegantes 100"); err == nil || len(paths) != 1 {
		t.Errorf("servidor próprio: %v, acessos %v", err, paths)
	}
}
