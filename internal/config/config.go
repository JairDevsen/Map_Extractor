// Package config define as preferências do usuário, seus valores padrão e os
// diretórios usados pelo aplicativo em cada sistema operacional.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"b2b-extractor/internal/geo"
)

const appDir = "MapExtractor"

// Settings são todas as preferências persistidas.
type Settings struct {
	// Interface
	Theme    string `json:"theme"`    // escuro, claro, sistema
	PageSize int    `json:"pageSize"` // linhas por página na tabela de leads

	// Desempenho
	Workers              int `json:"workers"`
	MaxActiveExtractions int `json:"maxActiveExtractions"`

	// Navegador
	Headless    bool   `json:"headless"`
	BrowserPath string `json:"browserPath"`

	// Mecanismo de extração
	DelayMinMs         int    `json:"delayMinMs"`
	DelayMaxMs         int    `json:"delayMaxMs"`
	RegionCooldownSec  int    `json:"regionCooldownSec"`
	NavTimeoutSec      int    `json:"navTimeoutSec"`
	SiteTimeoutSec     int    `json:"siteTimeoutSec"`
	MaxRetries         int    `json:"maxRetries"`
	MaxSubdivisions    int    `json:"maxSubdivisions"`
	SiteBrowserScan    bool   `json:"siteBrowserScan"`
	ResumeOnStart      bool   `json:"resumeOnStart"`
	DefaultDensity     string `json:"defaultDensity"`
	DefaultRadiusKm    int    `json:"defaultRadiusKm"`
	DefaultMaxPerQuery int    `json:"defaultMaxPerQuery"`

	// Validador de Instagram
	ValidatorEnabled  bool `json:"validatorEnabled"`
	MinFollowers      int  `json:"minFollowers"`
	ValidatorDelaySec int  `json:"validatorDelaySec"`
	ReuseDays         int  `json:"reuseDays"`

	// Exportação
	ExportDir    string   `json:"exportDir"`
	ExportFormat string   `json:"exportFormat"` // csv, xlsx, json
	CSVDelimiter string   `json:"csvDelimiter"` // "," ou ";"
	CSVBom       bool     `json:"csvBom"`
	ExportCols   []string `json:"exportCols"`

	// Localização e mapas
	GeocoderProvider string `json:"geocoderProvider"` // photon, nominatim, offline
	GeocoderURL      string `json:"geocoderUrl"`      // vazio = endereço público do provedor
	TileURL          string `json:"tileUrl"`
	TileAttribution  string `json:"tileAttribution"`
}

// DefaultTileURL é o servidor público do OpenStreetMap.
const DefaultTileURL = "https://tile.openstreetmap.org/{z}/{x}/{y}.png"

// Default devolve valores conservadores, adequados a computadores modestos.
func Default() Settings {
	return Settings{
		Theme: "escuro", PageSize: 50,
		Workers: 1, MaxActiveExtractions: 1,
		Headless:   defaultHeadless(),
		DelayMinMs: 2000, DelayMaxMs: 5000, RegionCooldownSec: 45,
		NavTimeoutSec: 30, SiteTimeoutSec: 15, MaxRetries: 3, MaxSubdivisions: 1,
		SiteBrowserScan: true, DefaultDensity: geo.DensityMedium, DefaultRadiusKm: 5,
		ValidatorEnabled: true, MinFollowers: 10000, ValidatorDelaySec: 5, ReuseDays: 30,
		ExportDir: DefaultExportDir(), ExportFormat: "csv", CSVDelimiter: ",",
		ExportCols:       []string{"name", "phone", "address", "website", "instagram", "city", "niche"},
		GeocoderProvider: "photon", TileURL: DefaultTileURL,
		TileAttribution: "© colaboradores do OpenStreetMap",
	}
}

// O modo sem janela travava em sessões Wayland no Fedora; nesses ambientes o
// padrão continua sendo mostrar o navegador.
func defaultHeadless() bool {
	return !(runtime.GOOS == "linux" && os.Getenv("WAYLAND_DISPLAY") != "")
}

// Validate confere os limites e devolve todas as inconsistências encontradas.
func (s Settings) Validate() error {
	var errs []error
	between := func(name string, v, lo, hi int) {
		if v < lo || v > hi {
			errs = append(errs, fmt.Errorf("%s deve ficar entre %d e %d", name, lo, hi))
		}
	}
	oneOf := func(name, v string, options ...string) {
		for _, o := range options {
			if v == o {
				return
			}
		}
		errs = append(errs, fmt.Errorf("%s: opção %q desconhecida", name, v))
	}
	oneOf("Tema", s.Theme, "escuro", "claro", "sistema")
	between("Linhas por página", s.PageSize, 10, 500)
	between("Workers", s.Workers, 1, 6)
	between("Extrações simultâneas", s.MaxActiveExtractions, 1, 6)
	between("Intervalo mínimo", s.DelayMinMs, 1000, 120000)
	between("Intervalo máximo", s.DelayMaxMs, 1000, 120000)
	if s.DelayMaxMs < s.DelayMinMs {
		errs = append(errs, errors.New("o intervalo máximo não pode ser menor que o mínimo"))
	}
	between("Pausa entre regiões", s.RegionCooldownSec, 0, 600)
	between("Tempo limite de navegação", s.NavTimeoutSec, 5, 180)
	between("Tempo limite de sites", s.SiteTimeoutSec, 3, 120)
	between("Tentativas", s.MaxRetries, 1, 10)
	between("Subdivisões", s.MaxSubdivisions, 0, 3)
	oneOf("Densidade", s.DefaultDensity, geo.DensityLow, geo.DensityMedium, geo.DensityHigh)
	between("Raio padrão", s.DefaultRadiusKm, 1, geo.MaxRadiusKm)
	between("Máximo por pesquisa", s.DefaultMaxPerQuery, 0, 500)
	between("Seguidores mínimos", s.MinFollowers, 0, 1_000_000_000)
	between("Intervalo do validador", s.ValidatorDelaySec, 3, 600)
	between("Reaproveitamento de seguidores", s.ReuseDays, 0, 365)
	oneOf("Formato de exportação", s.ExportFormat, "csv", "xlsx", "json")
	oneOf("Separador do CSV", s.CSVDelimiter, ",", ";")
	if len(s.ExportCols) == 0 {
		errs = append(errs, errors.New("selecione ao menos uma coluna para exportar"))
	}
	if strings.TrimSpace(s.ExportDir) == "" {
		errs = append(errs, errors.New("informe o diretório padrão dos resultados"))
	}
	oneOf("Provedor de localização", s.GeocoderProvider, "photon", "nominatim", "offline")
	if s.GeocoderURL != "" && !httpURL(s.GeocoderURL) {
		errs = append(errs, errors.New("o endereço do provedor de localização deve começar com http:// ou https://"))
	}
	if !httpURL(s.TileURL) || !strings.Contains(s.TileURL, "{z}") ||
		!strings.Contains(s.TileURL, "{x}") || !strings.Contains(s.TileURL, "{y}") {
		errs = append(errs, errors.New("o endereço do mapa deve ser uma URL com {z}, {x} e {y}"))
	}
	if s.BrowserPath != "" {
		if info, err := os.Stat(s.BrowserPath); err != nil || info.IsDir() {
			errs = append(errs, fmt.Errorf("navegador não encontrado em %q", s.BrowserPath))
		}
	}
	return errors.Join(errs...)
}

func httpURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// Paths são os locais de dados do aplicativo.
type Paths struct {
	Data  string // banco de dados e registros
	Cache string // blocos do mapa e driver do navegador
}

// ResolvePaths usa MAP_EXTRACTOR_HOME quando definida (modo portátil) ou os
// diretórios padrão do sistema operacional.
func ResolvePaths() (Paths, error) {
	if home := os.Getenv("MAP_EXTRACTOR_HOME"); home != "" {
		return ensure(Paths{Data: filepath.Join(home, "data"), Cache: filepath.Join(home, "cache")})
	}
	data, err := dataHome()
	if err != nil {
		return Paths{}, err
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return Paths{}, err
	}
	return ensure(Paths{Data: filepath.Join(data, appDir), Cache: filepath.Join(cache, appDir)})
}

func dataHome() (string, error) {
	if runtime.GOOS != "linux" {
		return os.UserConfigDir()
	}
	if x := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(x) {
		return x, nil
	}
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".local", "share"), err
}

// O diretório de dados guarda contatos; só o próprio usuário deve lê-lo.
func ensure(p Paths) (Paths, error) {
	return p, errors.Join(os.MkdirAll(p.Data, 0o700), os.MkdirAll(p.Cache, 0o700))
}

// DefaultExportDir é a pasta "Map Extractor" dentro dos documentos do usuário.
func DefaultExportDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	for _, d := range []string{"Documentos", "Documents"} {
		if info, err := os.Stat(filepath.Join(home, d)); err == nil && info.IsDir() {
			return filepath.Join(home, d, "Map Extractor")
		}
	}
	return filepath.Join(home, "Map Extractor")
}
