// Package tiles entrega à interface os blocos do mapa, com cache em disco.
//
// Os servidores do OpenStreetMap exigem que o aplicativo se identifique e
// guarde os blocos já baixados, o que uma página web embutida não faz sozinha.
package tiles

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Prefix é o caminho atendido dentro da interface.
const Prefix = "/tiles/"

const maxAge = 30 * 24 * time.Hour

var rePath = regexp.MustCompile(`^/tiles/(\d{1,2})/(\d{1,7})/(\d{1,7})\.png$`)

// Handler busca blocos no servidor configurado.
type Handler struct {
	dir       string
	userAgent string
	client    *http.Client
	slots     chan struct{}

	mu       sync.RWMutex
	template string
}

// New cria o handler com cache em dir.
func New(dir, userAgent string) *Handler {
	return &Handler{dir: dir, userAgent: userAgent, client: &http.Client{Timeout: 15 * time.Second}, slots: make(chan struct{}, 4)}
}

// SetTemplate define o servidor. {key} é substituído pela variável de ambiente
// MAP_EXTRACTOR_TILES_KEY, para que a chave nunca seja gravada nas configurações.
func (h *Handler) SetTemplate(template string) {
	h.mu.Lock()
	h.template = template
	h.mu.Unlock()
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m := rePath.FindStringSubmatch(r.URL.Path)
	if m == nil {
		http.NotFound(w, r)
		return
	}
	z, _ := strconv.Atoi(m[1])
	x, _ := strconv.Atoi(m[2])
	y, _ := strconv.Atoi(m[3])
	if z > 20 || x >= 1<<z || y >= 1<<z {
		http.NotFound(w, r)
		return
	}
	h.mu.RLock()
	template := h.template
	h.mu.RUnlock()

	sum := sha256.Sum256([]byte(template))
	file := filepath.Join(h.dir, hex.EncodeToString(sum[:6]), m[1], m[2], m[3])
	cached, err := os.ReadFile(file)
	if info, serr := os.Stat(file); err == nil && serr == nil && time.Since(info.ModTime()) < maxAge {
		send(w, cached)
		return
	}
	fresh, ferr := h.download(r, strings.NewReplacer("{s}", "a", "{z}", m[1], "{x}", m[2], "{y}", m[3],
		"{key}", os.Getenv("MAP_EXTRACTOR_TILES_KEY")).Replace(template))
	switch {
	case ferr == nil:
		// Falhar ao guardar o cache não impede exibir o mapa.
		_ = save(file, fresh)
		send(w, fresh)
	case err == nil:
		send(w, cached) // sem internet, um bloco antigo é melhor que nenhum
	default:
		http.Error(w, "mapa indisponível", http.StatusBadGateway)
	}
}

func send(w http.ResponseWriter, tile []byte) {
	w.Header().Set("Content-Type", http.DetectContentType(tile))
	w.Header().Set("Cache-Control", "max-age=86400")
	w.Write(tile)
}

func (h *Handler) download(r *http.Request, target string) ([]byte, error) {
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	case <-r.Context().Done():
		return nil, r.Context().Err()
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", h.userAgent)
	resp, err := h.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(http.DetectContentType(body), "image/") {
		return nil, errors.New("o servidor não devolveu uma imagem")
	}
	return body, nil
}

func save(file string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), "t")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	if err := errors.Join(werr, tmp.Close()); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), file)
}
