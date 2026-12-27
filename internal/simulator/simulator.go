// Package simulator imita, com dados inventados, as páginas de que o aplicativo
// depende: Google Maps, sites de empresas, perfis, endereços e blocos de mapa.
// Permite testar e desenvolver sem acessar serviços externos.
package simulator

import (
	"bytes"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"html"
	"image"
	"image/color"
	"image/png"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"b2b-extractor/internal/geo"
)

// Center é o centro da cidade simulada.
var Center = geo.Point{Lat: -8.0476, Lng: -34.8770}

// Server responde a todas as rotas simuladas.
type Server struct {
	mu     sync.Mutex
	Visits map[string]int // acessos por caminho
	// Blocked faz o Maps responder como quando restringe o acesso.
	Blocked bool
	// PerTerm é a quantidade de empresas por termo pesquisado.
	PerTerm int
}

// New cria um simulador com 60 empresas por termo.
func New() *Server { return &Server{Visits: map[string]int{}, PerTerm: 60} }

type company struct {
	n    int
	term string
	at   geo.Point
}

func seedOf(term string) int {
	h := fnv.New32a()
	h.Write([]byte(term))
	return int(h.Sum32() % 9000)
}

// companies espalha as empresas em espiral até 12 km do centro.
func (s *Server) companies(term string) []company {
	out := make([]company, s.PerTerm)
	for i := range out {
		a := float64(i) * 2.39996
		km := 12 * math.Sqrt(float64(i)/float64(s.PerTerm))
		out[i] = company{i, term, geo.Point{
			Lat: Center.Lat + km*math.Sin(a)/111.2,
			Lng: Center.Lng + km*math.Cos(a)/(111.2*math.Cos(Center.Lat*math.Pi/180)),
		}}
	}
	return out
}

func (c company) name() string { return fmt.Sprintf("%s Modelo %d", c.term, c.n+1) }

func (c company) link() string {
	return fmt.Sprintf("/maps/place/%s/data=!4m7!3m6!1s0x%x:0x%x!8m2!3d%.6f!4d%.6f?n=%d&termo=%s",
		url.PathEscape(c.name()), seedOf(c.term)+1, c.n+1, c.at.Lat, c.at.Lng, c.n, url.QueryEscape(c.term))
}

var reAt = regexp.MustCompile(`@(-?[\d.]+),(-?[\d.]+),([\d.]+)z`)

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.Visits[r.URL.Path]++
	blocked := s.Blocked
	s.mu.Unlock()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	path := r.URL.Path
	switch {
	case strings.HasPrefix(path, "/maps") && blocked:
		http.Redirect(w, r, "/sorry/index", http.StatusFound)
	case strings.HasPrefix(path, "/sorry"):
		w.WriteHeader(http.StatusTooManyRequests)
		fmt.Fprint(w, `<form id="captcha-form">Tráfego incomum</form>`)
	case strings.HasPrefix(path, "/maps/search/"):
		s.search(w, r)
	case strings.HasPrefix(path, "/maps/place/"):
		s.place(w, r)
	case strings.HasPrefix(path, "/site/"):
		site(w, path)
	case strings.HasPrefix(path, "/perfil/"):
		profile(w, r)
	case strings.HasPrefix(path, "/accounts/login"):
		fmt.Fprint(w, `<h1>Entrar</h1>`)
	case strings.HasPrefix(path, "/tiles/"):
		tile(w, path)
	case path == "/api" || path == "/reverse":
		geocoder(w)
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/maps/search/")
	term, _, _ := strings.Cut(rest, "/")
	at := Center
	if m := reAt.FindStringSubmatch(rest); m != nil {
		at.Lat, _ = strconv.ParseFloat(m[1], 64)
		at.Lng, _ = strconv.ParseFloat(m[2], 64)
	}
	all := s.companies(term)
	switch strings.ToLower(term) {
	case "nada":
		fmt.Fprint(w, `<div role="main">O Google Maps não encontrou “nada”</div>`)
		return
	case "único":
		http.Redirect(w, r, all[0].link(), http.StatusFound)
		return
	case "quebrado":
		fmt.Fprint(w, `<p>carregando…</p>`)
		return
	}
	slices.SortStableFunc(all, func(a, b company) int {
		return int(1e6*geo.DistanceKm(at, a.at)) - int(1e6*geo.DistanceKm(at, b.at))
	})
	type card struct{ Href, Name string }
	var cards []card
	for _, c := range all[:min(120, len(all))] {
		cards = append(cards, card{c.link(), c.name()})
	}
	raw, _ := json.Marshal(cards)
	// A lista cresce conforme a rolagem, com uma pausa no meio, como na página real.
	fmt.Fprintf(w, `<div role="main"><div role="feed" style="height:500px;overflow:auto"></div></div><script>
		const cards=%s, feed=document.querySelector('[role=feed]'); let shown=0, busy=false;
		function more(){ if(busy)return; busy=true; setTimeout(()=>{ for(const c of cards.slice(shown,shown+20)){
			const d=document.createElement('div'); d.setAttribute('role','article'); d.style.height='120px';
			const a=document.createElement('a'); a.href=c.Href; a.setAttribute('aria-label',c.Name); d.append(a); feed.append(d); }
			shown=Math.min(cards.length,shown+20); if(shown>=cards.length&&!feed.done){feed.done=1;feed.insertAdjacentHTML('beforeend','<p>Você chegou ao final da lista.</p>')}
			busy=false }, shown===20?2500:150) }
		feed.addEventListener('scroll',()=>{ if(shown<cards.length&&feed.scrollTop+feed.clientHeight>=feed.scrollHeight-200) more() }); more();</script>`, raw)
}

func (s *Server) place(w http.ResponseWriter, r *http.Request) {
	n, _ := strconv.Atoi(r.URL.Query().Get("n"))
	term := r.URL.Query().Get("termo")
	c := company{n: n, term: term}
	seed := seedOf(term)
	var extra strings.Builder
	if n%5 != 4 {
		fmt.Fprintf(&extra, `<button data-item-id="phone:tel:081%d%04d"></button>`, 30000+seed, n)
	}
	switch n % 4 {
	case 0, 1:
		fmt.Fprintf(&extra, `<a data-item-id="authority" href="http://%s/site/%d-%d"></a>`, r.Host, seed, n)
	case 2:
		fmt.Fprintf(&extra, `<a data-item-id="authority" href="https://www.instagram.com/modelo_%d_%d"></a>`, seed, n)
	}
	body := fmt.Sprintf(`<h1>%s</h1><button jsaction="pane.category">%s</button><button data-item-id="address" aria-label="Endereço: R. Modelo %d, %d - Boa Vista, Recife - PE, 50050-000"></button>%s`,
		html.EscapeString(c.name()), html.EscapeString(term), seed, n+1, extra.String())
	raw, _ := json.Marshal(body)
	fmt.Fprintf(w, `<div role="main"></div><script>setTimeout(()=>document.querySelector('[role=main]').innerHTML=%s,120)</script>`, raw)
}

// site alterna entre link no HTML, link criado por JavaScript e nenhum link.
func site(w http.ResponseWriter, path string) {
	id := strings.TrimPrefix(path, "/site/")
	_, num, _ := strings.Cut(id, "-")
	n, _ := strconv.Atoi(num)
	user := "modelo_" + strings.ReplaceAll(id, "-", "_")
	switch n % 3 {
	case 0:
		fmt.Fprintf(w, `<a href="/">Início</a><a href="/s">Sobre</a><a href="/c">Contato</a><a href="https://www.instagram.com/p/abc/">Foto</a><a href="https://www.instagram.com/%s/?hl=pt">Instagram</a>`, user)
	case 1:
		fmt.Fprintf(w, `<div id="app"></div><script>setTimeout(()=>{document.getElementById("app").innerHTML='<a href="https://instagram.'+'com/%s">Siga</a>'},300)</script>`, user)
	default:
		fmt.Fprint(w, `<a href="/">Início</a><a href="/s">Sobre</a><a href="/c">Contato</a>`)
	}
}

func profile(w http.ResponseWriter, r *http.Request) {
	switch strings.TrimPrefix(r.URL.Path, "/perfil/") {
	case "privado":
		http.Redirect(w, r, "/accounts/login/", http.StatusFound)
	case "inexistente":
		w.WriteHeader(http.StatusNotFound)
	case "limite":
		w.WriteHeader(http.StatusTooManyRequests)
	default:
		fmt.Fprint(w, `<meta property="og:description" content="12,5 mil seguidores, 300 seguindo, 45 posts">`)
	}
}

func tile(w http.ResponseWriter, path string) {
	img := image.NewRGBA(image.Rect(0, 0, 256, 256))
	h := fnv.New32a()
	h.Write([]byte(path))
	shade := uint8(h.Sum32() % 10)
	for y := range 256 {
		for x := range 256 {
			c := color.RGBA{232 + shade, 236 + shade, 228 + shade, 255}
			if x%64 < 3 || y%64 < 3 {
				c = color.RGBA{255, 255, 255, 255}
			}
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	w.Header().Set("Content-Type", "image/png")
	w.Write(buf.Bytes())
}

func geocoder(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"features":[{"geometry":{"coordinates":[%f,%f]},"properties":{"name":"Boa Vista","type":"district","city":"Recife","state":"Pernambuco","country":"Brasil"}}]}`, Center.Lng, Center.Lat)
}
