package browser

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"b2b-extractor/internal/domain"

	"github.com/mxschmitt/playwright-go"
)

// Options controla a inicialização do navegador.
type Options struct {
	Headless bool
	Path     string // vazio = detectar
}

// Manager compartilha um único processo de navegador entre workers e
// validador. O navegador é fechado quando ninguém mais o usa, para liberar
// memória, e reaberto sob demanda.
type Manager struct {
	driverDir string
	onStatus  func(string)

	mu      sync.Mutex
	pw      *playwright.Playwright
	browser playwright.Browser
	users   int
}

// NewManager prepara o gerenciador. onStatus recebe mensagens de etapas
// demoradas, como a instalação do componente de automação.
func NewManager(cacheDir string, onStatus func(string)) *Manager {
	return &Manager{driverDir: filepath.Join(cacheDir, "driver"), onStatus: onStatus}
}

func (m *Manager) runOptions() *playwright.RunOptions {
	return &playwright.RunOptions{
		DriverDirectory: m.driverDir, SkipInstallBrowsers: true, Stdout: io.Discard, Stderr: io.Discard,
	}
}

func unavailable(format string, args ...any) error {
	return fmt.Errorf("%w: %w", domain.ErrBrowserUnavailable, fmt.Errorf(format, args...))
}

// start inicia o componente de automação, baixando-o no primeiro uso.
func (m *Manager) start() error {
	if m.pw != nil {
		return nil
	}
	pw, err := playwright.Run(m.runOptions())
	if err != nil {
		m.onStatus("Preparando o componente de automação (somente no primeiro uso)…")
		if ierr := playwright.Install(m.runOptions()); ierr != nil {
			return unavailable("não foi possível baixar o componente de automação; verifique a internet: %w", ierr)
		}
		if pw, err = playwright.Run(m.runOptions()); err != nil {
			return unavailable("o componente de automação não iniciou: %w", err)
		}
	}
	m.pw = pw
	return nil
}

func (m *Manager) resolve(custom string) (string, error) {
	if custom == "" {
		custom = os.Getenv("MAP_EXTRACTOR_BROWSER")
	}
	if custom != "" {
		if _, err := os.Stat(custom); err != nil {
			return "", unavailable("não há navegador em %q", custom)
		}
		return custom, nil
	}
	// O Chromium baixado pelo aplicativo é o mais compatível, quando existe.
	if own := m.pw.Chromium.ExecutablePath(); fileExists(own) {
		return own, nil
	}
	if found := Detect(); len(found) > 0 {
		return found[0].Path, nil
	}
	return "", unavailable("nenhum Chrome, Chromium ou Edge encontrado; instale um deles ou baixe o Chromium em Configurações")
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return p != "" && err == nil && !info.IsDir()
}

// Acquire devolve o navegador compartilhado, iniciando-o se necessário. Cada
// Acquire bem-sucedido exige um Release.
func (m *Manager) Acquire(ctx context.Context, opts Options) (playwright.Browser, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if m.browser == nil || !m.browser.IsConnected() {
		m.browser = nil
		if err := m.start(); err != nil {
			return nil, err
		}
		path, err := m.resolve(opts.Path)
		if err != nil {
			return nil, err
		}
		if m.browser, err = m.launch(path, opts.Headless); err != nil {
			m.stop() // o driver pode ter caído junto; a próxima tentativa recomeça
			return nil, unavailable("falha ao abrir %s: %w", path, err)
		}
	}
	m.users++
	return m.browser, nil
}

func (m *Manager) launch(path string, headless bool) (playwright.Browser, error) {
	opts := playwright.BrowserTypeLaunchOptions{
		Headless:       playwright.Bool(headless),
		ExecutablePath: playwright.String(path),
		// O navegador visita sites desconhecidos: a caixa de areia fica ligada.
		// O Chromium recusa a caixa de areia apenas para o usuário root.
		ChromiumSandbox: playwright.Bool(os.Geteuid() != 0),
		Args: []string{
			"--disable-dev-shm-usage",
			"--disable-gpu",
			"--disable-backgrounding-occluded-windows",
			"--disable-renderer-backgrounding",
			"--disable-background-timer-throttling",
			"--no-first-run",
			"--no-default-browser-check",
		},
	}
	b, err := m.pw.Chromium.Launch(opts)
	// Algumas distribuições bloqueiam os namespaces de que a caixa depende.
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "sandbox") {
		opts.ChromiumSandbox = playwright.Bool(false)
		return m.pw.Chromium.Launch(opts)
	}
	return b, err
}

// Release devolve o navegador; o último a sair o fecha.
func (m *Manager) Release() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.users--; m.users <= 0 {
		m.users = 0
		m.closeBrowser()
	}
}

func (m *Manager) closeBrowser() {
	if m.browser != nil {
		_ = m.browser.Close() // já desconectado: não há o que recuperar
		m.browser = nil
	}
}

func (m *Manager) stop() {
	m.closeBrowser()
	if m.pw != nil {
		_ = m.pw.Stop()
		m.pw = nil
	}
}

// Close encerra o navegador e o componente de automação.
func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stop()
}

// Test abre e fecha o navegador para confirmar que a configuração funciona.
func (m *Manager) Test(ctx context.Context, opts Options) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.users > 0 {
		return "", errors.New("há uma extração ou validação usando o navegador; pause-a para testar")
	}
	if err := m.start(); err != nil {
		return "", err
	}
	path, err := m.resolve(opts.Path)
	if err != nil {
		return "", err
	}
	b, err := m.launch(path, opts.Headless)
	if err != nil {
		m.stop()
		return "", unavailable("falha ao abrir %s: %w", path, err)
	}
	version := b.Version()
	return fmt.Sprintf("%s (versão %s)", path, version), b.Close()
}

// InstallChromium baixa um Chromium próprio, para computadores sem navegador
// compatível.
func (m *Manager) InstallChromium() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onStatus("Baixando o Chromium…")
	opts := m.runOptions()
	opts.SkipInstallBrowsers = false
	opts.Browsers = []string{"chromium"}
	opts.NoInstallShell = true
	if err := playwright.Install(opts); err != nil {
		return unavailable("não foi possível baixar o Chromium; verifique a internet: %w", err)
	}
	m.onStatus("Chromium instalado.")
	return nil
}
