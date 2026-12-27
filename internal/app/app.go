// Package app reúne os casos de uso do aplicativo. É a única camada que a
// interface gráfica enxerga: cada método público vira uma função no frontend.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"b2b-extractor/internal/browser"
	"b2b-extractor/internal/config"
	"b2b-extractor/internal/domain"
	"b2b-extractor/internal/exporter"
	"b2b-extractor/internal/geo"
	"b2b-extractor/internal/geocode"
	"b2b-extractor/internal/instagram"
	"b2b-extractor/internal/scraper"
	"b2b-extractor/internal/store"
	"b2b-extractor/internal/tiles"
	"b2b-extractor/internal/worker"
)

// Version é a versão exibida ao usuário.
const Version = "2.0.0"

// Eventos enviados à interface.
const (
	EventProgress   = "progress"      // worker.Progress
	EventLog        = "log"           // domain.LogEntry
	EventFinished   = "extraction"    // domain.Extraction, ao mudar de situação
	EventValidation = "validation"    // domain.ValidationRun
	EventBrowser    = "browserStatus" // string
	EventLeads      = "leads"         // leads alterados fora de uma extração
)

// Desktop são os recursos da janela nativa usados pelos casos de uso.
type Desktop interface {
	Emit(event string, data any)
	PickDirectory(title, initial string) (string, error)
	PickCSV(title string) (string, error)
	OpenURL(url string)
	OpenPath(path string) error
}

// App é a fachada exposta ao frontend.
type App struct {
	desktop   Desktop
	paths     config.Paths
	store     *store.Store
	browsers  *browser.Manager
	manager   *worker.Manager
	validator *instagram.Validator
	geocoder  *geocode.Client
	tiles     *tiles.Handler

	mu       sync.RWMutex
	settings config.Settings
	// valMu impede que duas validações sejam iniciadas ao mesmo tempo.
	valMu   sync.Mutex
	closing bool
}

// Sources permite substituir, em testes, o que depende da internet.
type Sources struct {
	Session worker.SessionFactory
	Profile func(context.Context) (instagram.Reader, error)
}

// New monta o aplicativo. Campos vazios em src usam as fontes reais.
func New(paths config.Paths, desktop Desktop, src Sources) (*App, error) {
	st, err := store.Open(filepath.Join(paths.Data, "map-extractor.db"))
	if err != nil {
		return nil, err
	}
	ctx := context.Background()
	settings, err := st.LoadSettings(ctx)
	if err != nil {
		st.Close()
		return nil, fmt.Errorf("ler configurações: %w", err)
	}
	if err := seed(ctx, st); err != nil {
		st.Close()
		return nil, err
	}
	resumable, err := st.Recover(ctx)
	if err != nil {
		st.Close()
		return nil, err
	}

	a := &App{desktop: desktop, paths: paths, store: st, settings: settings,
		geocoder: geocode.New(), tiles: tiles.New(filepath.Join(paths.Cache, "mapa"), geocode.UserAgent)}
	a.browsers = browser.NewManager(paths.Cache, func(msg string) { desktop.Emit(EventBrowser, msg) })
	if src.Session == nil {
		src.Session = a.openSession
	}
	if src.Profile == nil {
		src.Profile = a.openProfileReader
	}
	a.geocoder.Configure(settings.GeocoderProvider, settings.GeocoderURL)
	a.tiles.SetTemplate(settings.TileURL)
	a.validator = instagram.New(st, src.Profile, a.onValidation)
	a.manager = worker.NewManager(st, src.Session, limits(settings), worker.Events{
		Progress: func(p worker.Progress) { desktop.Emit(EventProgress, p) },
		Log:      func(e domain.LogEntry) { desktop.Emit(EventLog, e) },
		Finished: a.onFinished,
	})
	if settings.ResumeOnStart {
		for _, id := range resumable {
			if err := a.ResumeExtraction(id); err != nil {
				slog.Error("retomar extração", "id", id, "erro", err)
			}
		}
	}
	return a, nil
}

// Close pausa o que estiver em andamento e fecha tudo com segurança.
//
// Close, Busy e TileHandler são funções, e não métodos, para não ficarem
// expostas à interface.
func Close(a *App) {
	a.valMu.Lock()
	a.closing = true
	a.valMu.Unlock()
	a.manager.Shutdown()
	a.validator.Shutdown()
	a.browsers.Close()
	if err := a.store.Close(); err != nil {
		slog.Error("fechar banco de dados", "erro", err)
	}
}

// Busy informa se há extração ou validação em andamento.
func Busy(a *App) bool {
	return len(a.manager.Snapshot().Extractions) > 0 || a.validator.Running() != 0
}

// TileHandler atende os blocos do mapa.
func TileHandler(a *App) http.Handler { return a.tiles }

func (a *App) cfg() config.Settings {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.settings
}

func limits(s config.Settings) worker.Limits {
	return worker.Limits{Workers: s.Workers, MaxActive: s.MaxActiveExtractions, MaxSubdivisions: s.MaxSubdivisions,
		RegionCooldown: time.Duration(s.RegionCooldownSec) * time.Second}
}

func browserOptions(s config.Settings) browser.Options {
	return browser.Options{Headless: s.Headless, Path: s.BrowserPath}
}

// pooledSession devolve o navegador compartilhado ao fechar.
type pooledSession struct {
	*scraper.Session
	release func()
}

func (p *pooledSession) Close() {
	p.Session.Close()
	p.release()
}

func (a *App) openSession(ctx context.Context) (worker.Session, error) {
	s := a.cfg()
	b, err := a.browsers.Acquire(ctx, browserOptions(s))
	if err != nil {
		return nil, err
	}
	return &pooledSession{scraper.NewSession(b, scraper.Options{
		BaseURL:    os.Getenv("MAP_EXTRACTOR_MAPS_URL"), // só para desenvolvimento
		NavTimeout: time.Duration(s.NavTimeoutSec) * time.Second, SiteTimeout: time.Duration(s.SiteTimeoutSec) * time.Second,
		DelayMin: time.Duration(s.DelayMinMs) * time.Millisecond, DelayMax: time.Duration(s.DelayMaxMs) * time.Millisecond,
		MaxRetries: s.MaxRetries, SiteBrowserScan: s.SiteBrowserScan,
	}), a.browsers.Release}, nil
}

type pooledReader struct {
	*scraper.ProfileReader
	release func()
}

func (p *pooledReader) Close() {
	p.ProfileReader.Close()
	p.release()
}

func (a *App) openProfileReader(ctx context.Context) (instagram.Reader, error) {
	s := a.cfg()
	b, err := a.browsers.Acquire(ctx, browserOptions(s))
	if err != nil {
		return nil, err
	}
	return &pooledReader{scraper.NewProfileReader(b, time.Duration(s.NavTimeoutSec)*time.Second), a.browsers.Release}, nil
}

// ─── Inicialização e configurações ───────────────────────────────────────────

// Bootstrap traz o que a interface precisa para a primeira tela.
type Bootstrap struct {
	Version   string            `json:"version"`
	OS        string            `json:"os"`
	DataDir   string            `json:"dataDir"`
	Settings  config.Settings   `json:"settings"`
	Columns   []exporter.Column `json:"columns"`
	Progress  worker.Progress   `json:"progress"`
	Niches    []domain.Niche    `json:"niches"`
	NicheSets []domain.NicheSet `json:"nicheSets"`
}

func (a *App) Bootstrap() (Bootstrap, error) {
	ctx := context.Background()
	b := Bootstrap{Version: Version, OS: runtime.GOOS, DataDir: a.paths.Data, Settings: a.cfg(),
		Columns: exporter.Columns, Progress: a.manager.Snapshot()}
	var err1, err2 error
	b.Niches, err1 = a.store.Niches(ctx)
	b.NicheSets, err2 = a.store.NicheSets(ctx)
	return b, errors.Join(err1, err2)
}

// SaveSettings valida, grava e aplica as preferências.
func (a *App) SaveSettings(s config.Settings) (config.Settings, error) {
	s.BrowserPath, s.ExportDir = strings.TrimSpace(s.BrowserPath), strings.TrimSpace(s.ExportDir)
	s.GeocoderURL, s.TileURL = strings.TrimSpace(s.GeocoderURL), strings.TrimSpace(s.TileURL)
	if err := s.Validate(); err != nil {
		return a.cfg(), err
	}
	if err := a.store.SaveSettings(context.Background(), s); err != nil {
		return a.cfg(), err
	}
	a.mu.Lock()
	a.settings = s
	a.mu.Unlock()
	a.manager.SetLimits(limits(s))
	a.geocoder.Configure(s.GeocoderProvider, s.GeocoderURL)
	a.tiles.SetTemplate(s.TileURL)
	return s, nil
}

// DefaultSettings devolve os valores de fábrica, sem gravá-los.
func (a *App) DefaultSettings() config.Settings { return config.Default() }

// DetectBrowsers lista os navegadores compatíveis instalados.
func (a *App) DetectBrowsers() []browser.Found { return browser.Detect() }

// TestBrowser confirma que o navegador configurado abre.
func (a *App) TestBrowser(path string, headless bool) (string, error) {
	return a.browsers.Test(context.Background(), browser.Options{Headless: headless, Path: strings.TrimSpace(path)})
}

// InstallChromium baixa um Chromium exclusivo do aplicativo.
func (a *App) InstallChromium() error { return a.browsers.InstallChromium() }

// PickDirectory abre o seletor de pastas do sistema.
func (a *App) PickDirectory(initial string) (string, error) {
	return a.desktop.PickDirectory("Escolha a pasta", initial)
}

// OpenURL abre um endereço da web no navegador padrão do usuário.
func (a *App) OpenURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("endereço inválido")
	}
	a.desktop.OpenURL(u.String())
	return nil
}

// OpenDataDir mostra a pasta do banco de dados.
func (a *App) OpenDataDir() error { return a.desktop.OpenPath(a.paths.Data) }

// ClearMapCache apaga os blocos de mapa guardados.
func (a *App) ClearMapCache() error { return os.RemoveAll(filepath.Join(a.paths.Cache, "mapa")) }

// ─── Localização ─────────────────────────────────────────────────────────────

const lookupTimeout = 10 * time.Second

// SuggestPlaces sugere locais durante a digitação.
func (a *App) SuggestPlaces(query string) []geocode.Place {
	ctx, cancel := context.WithTimeout(context.Background(), lookupTimeout)
	defer cancel()
	return a.geocoder.Suggest(ctx, query)
}

// SearchPlaces procura um endereço completo.
func (a *App) SearchPlaces(query string) ([]geocode.Place, error) {
	ctx, cancel := context.WithTimeout(context.Background(), lookupTimeout)
	defer cancel()
	return a.geocoder.Search(ctx, query)
}

// ReversePlace descreve um ponto escolhido no mapa.
func (a *App) ReversePlace(lat, lng float64) (geocode.Place, error) {
	p := geo.Point{Lat: lat, Lng: lng}
	if !p.Valid() {
		return geocode.Place{}, errors.New("coordenadas inválidas")
	}
	ctx, cancel := context.WithTimeout(context.Background(), lookupTimeout)
	defer cancel()
	return a.geocoder.Reverse(ctx, p), nil
}

// ─── Painel ──────────────────────────────────────────────────────────────────

// Dashboard devolve os indicadores; days define o período da evolução.
func (a *App) Dashboard(days int) (domain.Dashboard, error) {
	return a.store.Dashboard(context.Background(), days)
}
