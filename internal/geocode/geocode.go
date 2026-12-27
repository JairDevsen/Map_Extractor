// Package geocode transforma texto em coordenadas e vice-versa.
//
// A base de municípios brasileiros é embutida e funciona sem internet.
// Endereços e bairros dependem de um serviço externo gratuito.
package geocode

import (
	"bytes"
	"compress/gzip"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"b2b-extractor/internal/geo"
	"b2b-extractor/internal/textnorm"
)

//go:embed data/municipios.tsv.gz
var rawCities []byte

// Place é um local sugerido.
type Place struct {
	Label   string  `json:"label"`
	City    string  `json:"city"`
	State   string  `json:"state"`
	Country string  `json:"country"`
	Lat     float64 `json:"lat"`
	Lng     float64 `json:"lng"`
	// Source é "municipio" (base local) ou "online".
	Source string `json:"source"`
}

type city struct {
	Place
	name    string // nome normalizado
	full    string // nome + UF + estado normalizados
	capital bool
}

var cities = sync.OnceValue(func() []city {
	zr, err := gzip.NewReader(bytes.NewReader(rawCities))
	if err != nil {
		panic("base de municípios corrompida: " + err.Error())
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		panic("base de municípios corrompida: " + err.Error())
	}
	var out []city
	for line := range strings.Lines(string(raw)) {
		f := strings.Split(strings.TrimSpace(line), "\t")
		lat, _ := strconv.ParseFloat(f[4], 64)
		lng, _ := strconv.ParseFloat(f[5], 64)
		out = append(out, city{
			Place: Place{Label: f[1] + ", " + f[2], City: f[1], State: f[2], Country: "Brasil", Lat: lat, Lng: lng, Source: "municipio"},
			name:  textnorm.Fold(f[1]), full: textnorm.Fold(f[1] + " " + f[2] + " " + f[3]), capital: f[6] == "1",
		})
	}
	return out
})

// SearchCities procura municípios brasileiros por nome, UF ou estado.
func SearchCities(query string, limit int) []Place {
	words := strings.Fields(textnorm.Fold(query))
	if len(words) == 0 {
		return []Place{}
	}
	q := strings.Join(words, " ")
	type hit struct {
		c     *city
		score int
	}
	var hits []hit
	all := cities()
	for i := range all {
		c := &all[i]
		matches := true
		for _, w := range words {
			if !strings.HasPrefix(c.full, w) && !strings.Contains(c.full, " "+w) {
				matches = false
				break
			}
		}
		if !matches {
			continue
		}
		score := 0
		switch {
		case c.name == q || strings.HasPrefix(q, c.name+" "):
			score = 4
		case strings.HasPrefix(c.name, q):
			score = 2
		}
		if c.capital {
			score++
		}
		hits = append(hits, hit{c, score})
	}
	slices.SortStableFunc(hits, func(a, b hit) int { return b.score - a.score })
	out := []Place{}
	for _, h := range hits[:min(limit, len(hits))] {
		out = append(out, h.c.Place)
	}
	return out
}

// NearestCity devolve a sede municipal mais próxima. É uma aproximação: perto
// de divisas, o ponto pode pertencer ao município vizinho.
func NearestCity(p geo.Point) Place {
	best, bestD := Place{}, math.Inf(1)
	for _, c := range cities() {
		if d := geo.DistanceKm(p, geo.Point{Lat: c.Lat, Lng: c.Lng}); d < bestD {
			best, bestD = c.Place, d
		}
	}
	if bestD > 150 {
		return Place{}
	}
	return best
}

// Provedores disponíveis.
const (
	Photon    = "photon"
	Nominatim = "nominatim"
	Offline   = "offline"
)

var defaultURLs = map[string]string{
	Photon:    "https://photon.komoot.io",
	Nominatim: "https://nominatim.openstreetmap.org",
}

// UserAgent identifica o aplicativo, como exigem os serviços do OpenStreetMap.
const UserAgent = "MapExtractor/2.0 (aplicativo desktop)"

// Client consulta o provedor configurado.
type Client struct {
	http *http.Client

	mu       sync.Mutex
	provider string
	baseURL  string
	last     time.Time
	cache    map[string][]Place
}

// New cria um cliente sem provedor externo; use Configure para definir um.
func New() *Client {
	return &Client{http: &http.Client{Timeout: 8 * time.Second}, provider: Offline, cache: map[string][]Place{}}
}

// Configure troca o provedor. baseURL vazio usa o endereço público.
func (c *Client) Configure(provider, baseURL string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if baseURL == "" {
		baseURL = defaultURLs[provider]
	}
	c.provider, c.baseURL = provider, strings.TrimRight(baseURL, "/")
	c.cache = map[string][]Place{}
}

// Suggest responde enquanto o usuário digita. Combina municípios locais com o
// Photon. O Nominatim proíbe autocompletar em suas regras de uso, então com ele
// só a base local responde aqui e os endereços saem de Search.
func (c *Client) Suggest(ctx context.Context, query string) []Place {
	local := SearchCities(query, 5)
	c.mu.Lock()
	provider := c.provider
	c.mu.Unlock()
	if provider != Photon || len([]rune(strings.TrimSpace(query))) < 4 {
		return local
	}
	online, err := c.lookup(ctx, query)
	if err != nil {
		return local // sem internet, a base local continua útil
	}
	return merge(local, online)
}

// Search responde a uma busca explícita e informa falhas do provedor. Se o
// Photon público falhar, tenta o Nominatim; com servidor próprio, não, para não
// enviar a pesquisa a um serviço que o usuário não escolheu.
func (c *Client) Search(ctx context.Context, query string) ([]Place, error) {
	local := SearchCities(query, 5)
	online, err := c.lookup(ctx, query)
	c.mu.Lock()
	public := c.provider == Photon && c.baseURL == defaultURLs[Photon]
	c.mu.Unlock()
	if err != nil && public && ctx.Err() == nil {
		if found, ferr := c.get(ctx, Nominatim, searchURL(Nominatim, defaultURLs[Nominatim], query)); ferr == nil {
			online, err = found, nil
		}
	}
	if err != nil && len(local) == 0 {
		return local, err
	}
	return merge(local, online), nil
}

func merge(local, online []Place) []Place {
	out := slices.Clone(local)
	for _, p := range online {
		repeated := slices.ContainsFunc(out, func(o Place) bool {
			return textnorm.Fold(o.Label) == textnorm.Fold(p.Label) ||
				(o.City != "" && p.Label == p.City+", "+p.State && o.City == p.City && o.State == p.State)
		})
		if !repeated {
			out = append(out, p)
		}
	}
	return out[:min(len(out), 9)]
}

// Reverse descreve um ponto do mapa. Sem provedor, usa o município mais próximo.
func (c *Client) Reverse(ctx context.Context, p geo.Point) Place {
	c.mu.Lock()
	provider, base := c.provider, c.baseURL
	c.mu.Unlock()
	path := "/reverse"
	q := url.Values{"lat": {fmt.Sprintf("%.6f", p.Lat)}, "lon": {fmt.Sprintf("%.6f", p.Lng)}}
	if provider == Nominatim {
		q.Set("format", "jsonv2")
		q.Set("zoom", "14")
		q.Set("accept-language", "pt-BR")
	}
	if provider != Offline {
		if found, err := c.get(ctx, provider, base+path+"?"+q.Encode()); err == nil && len(found) > 0 {
			found[0].Lat, found[0].Lng = p.Lat, p.Lng
			return found[0]
		}
	}
	near := NearestCity(p)
	if near.Label != "" {
		near.Label = "Próximo a " + near.Label
	}
	near.Lat, near.Lng = p.Lat, p.Lng
	return near
}

func (c *Client) lookup(ctx context.Context, query string) ([]Place, error) {
	key := textnorm.Fold(query)
	c.mu.Lock()
	provider, base := c.provider, c.baseURL
	cached, ok := c.cache[key]
	c.mu.Unlock()
	switch {
	case ok:
		return cached, nil
	case provider == Offline:
		return nil, errors.New("a busca de endereços está desativada em Configurações; pesquise por município ou clique no mapa")
	}
	found, err := c.get(ctx, provider, searchURL(provider, base, query))
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if len(c.cache) > 500 {
		c.cache = map[string][]Place{}
	}
	c.cache[key] = found
	c.mu.Unlock()
	return found, nil
}

func searchURL(provider, base, query string) string {
	if provider == Nominatim {
		return base + "/search?" + url.Values{"q": {query}, "limit": {"6"}, "format": {"jsonv2"}, "addressdetails": {"1"}, "accept-language": {"pt-BR"}}.Encode()
	}
	return base + "/api?" + url.Values{"q": {query}, "limit": {"6"}, "lat": {"-14.2"}, "lon": {"-51.9"}, "zoom": {"4"}}.Encode()
}

// throttle garante no máximo uma requisição por segundo, limite do Nominatim
// e uma cortesia razoável com o Photon.
func (c *Client) throttle(ctx context.Context) error {
	c.mu.Lock()
	next := c.last.Add(time.Second)
	if now := time.Now(); next.Before(now) {
		next = now
	}
	c.last = next
	c.mu.Unlock()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(time.Until(next)):
		return nil
	}
}

func (c *Client) get(ctx context.Context, provider, target string) ([]Place, error) {
	if err := c.throttle(ctx); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("o serviço de endereços não respondeu; verifique a internet: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("o serviço de endereços recusou a busca (HTTP %d)", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if provider == Nominatim {
		return parseNominatim(raw)
	}
	return parsePhoton(raw)
}

func parsePhoton(raw []byte) ([]Place, error) {
	var body struct {
		Features []struct {
			Geometry struct {
				Coordinates []float64 `json:"coordinates"`
			} `json:"geometry"`
			Properties struct {
				Name, Street, HouseNumber, District, City, County, State, Country, Type string
			} `json:"properties"`
		} `json:"features"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, fmt.Errorf("resposta inesperada do serviço de endereços: %w", err)
	}
	out := []Place{}
	for _, f := range body.Features {
		p := f.Properties
		if len(f.Geometry.Coordinates) < 2 {
			continue
		}
		if p.City == "" && p.Type == "city" {
			p.City = p.Name
		}
		if p.City == "" {
			p.City = p.County
		}
		street := p.Street
		if street != "" && p.HouseNumber != "" {
			street += ", " + p.HouseNumber
		}
		out = append(out, Place{Label: label(p.Name, street, p.District, p.City, uf(p.State)), City: p.City, State: uf(p.State),
			Country: p.Country, Lng: f.Geometry.Coordinates[0], Lat: f.Geometry.Coordinates[1], Source: "online"})
	}
	return out, nil
}

type nominatimPlace struct {
	Lat, Lon, Name string
	Address        map[string]string
}

func parseNominatim(raw []byte) ([]Place, error) {
	var list []nominatimPlace
	if len(raw) > 0 && raw[0] == '{' {
		var one nominatimPlace
		if err := json.Unmarshal(raw, &one); err != nil {
			return nil, fmt.Errorf("resposta inesperada do serviço de endereços: %w", err)
		}
		list = append(list, one)
	} else if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("resposta inesperada do serviço de endereços: %w", err)
	}
	out := []Place{}
	for _, n := range list {
		lat, err1 := strconv.ParseFloat(n.Lat, 64)
		lng, err2 := strconv.ParseFloat(n.Lon, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		first := func(keys ...string) string {
			for _, k := range keys {
				if v := n.Address[k]; v != "" {
					return v
				}
			}
			return ""
		}
		cityName := first("city", "town", "municipality", "village")
		street := first("road")
		if h := first("house_number"); street != "" && h != "" {
			street += ", " + h
		}
		out = append(out, Place{Label: label(n.Name, street, first("suburb", "neighbourhood"), cityName, uf(first("state"))),
			City: cityName, State: uf(first("state")), Country: first("country"), Lat: lat, Lng: lng, Source: "online"})
	}
	return out, nil
}

// label junta as partes do endereço sem repetir nenhuma.
func label(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p != "" && !slices.ContainsFunc(out, func(o string) bool { return strings.HasPrefix(o, p) }) {
			out = append(out, p)
		}
	}
	return strings.Join(out, ", ")
}

var ufs = sync.OnceValue(func() map[string]string {
	m := map[string]string{}
	for _, c := range cities() {
		m[strings.TrimPrefix(c.full, c.name+" "+strings.ToLower(c.State)+" ")] = c.State
	}
	return m
})

// uf converte "Pernambuco" em "PE"; nomes estrangeiros ficam como estão.
func uf(state string) string {
	if s, ok := ufs()[textnorm.Fold(state)]; ok {
		return s
	}
	return state
}
