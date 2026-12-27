// Map Extractor: prospecção de empresas em aplicativo desktop.
package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"sync/atomic"

	"b2b-extractor/internal/app"
	"b2b-extractor/internal/config"
	"b2b-extractor/internal/store"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/appicon.png
var icon []byte

// desktop liga os casos de uso à janela nativa.
type desktop struct {
	ctx   context.Context
	ready atomic.Bool
}

// start é chamado pelo Wails quando a janela existe.
func (d *desktop) start(ctx context.Context) {
	d.ctx = ctx
	d.ready.Store(true)
}

func (d *desktop) Emit(event string, data any) {
	if d.ready.Load() { // antes de a janela existir não há quem ouça
		runtime.EventsEmit(d.ctx, event, data)
	}
}

func (d *desktop) PickDirectory(title, initial string) (string, error) {
	if info, err := os.Stat(initial); err != nil || !info.IsDir() {
		initial = "" // o seletor falha se a pasta inicial não existir
	}
	return runtime.OpenDirectoryDialog(d.ctx, runtime.OpenDialogOptions{Title: title, DefaultDirectory: initial, CanCreateDirectories: true})
}

func (d *desktop) PickCSV(title string) (string, error) {
	return runtime.OpenFileDialog(d.ctx, runtime.OpenDialogOptions{Title: title,
		Filters: []runtime.FileFilter{{DisplayName: "Planilhas CSV (*.csv)", Pattern: "*.csv"}}})
}

func (d *desktop) OpenURL(url string) { runtime.BrowserOpenURL(d.ctx, url) }

func (d *desktop) OpenPath(path string) error {
	name := map[string]string{"windows": "explorer", "darwin": "open"}[goruntime.GOOS]
	if name == "" {
		name = "xdg-open"
	}
	cmd := exec.Command(name, path)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("não foi possível abrir a pasta: %w", err)
	}
	go cmd.Wait() // recolhe o processo; o explorer devolve código 1 mesmo em sucesso
	return nil
}

func openLog(dir string) io.Closer {
	path := filepath.Join(dir, "map-extractor.log")
	if info, err := os.Stat(path); err == nil && info.Size() > 5<<20 {
		_ = os.Rename(path, path+".1")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return io.NopCloser(nil)
	}
	log.SetOutput(io.MultiWriter(os.Stderr, f))
	return f
}

func main() {
	if err := run(); err != nil {
		slog.Error("o aplicativo não pôde ser iniciado", "erro", err)
		os.Exit(1)
	}
}

func run() error {
	paths, err := config.ResolvePaths()
	if err != nil {
		return err
	}
	if generating { // não toca nos dados nem disputa o bloqueio com um aplicativo aberto
		dir, err := os.MkdirTemp("", "map-extractor")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		paths = config.Paths{Data: dir, Cache: dir}
	}
	defer openLog(paths.Data).Close()

	win := &desktop{}
	instance := &options.SingleInstanceLock{
		UniqueId: "b2b-map-extractor",
		OnSecondInstanceLaunch: func(options.SecondInstanceData) {
			if win.ready.Load() {
				runtime.WindowUnminimise(win.ctx)
				runtime.Show(win.ctx)
			}
		},
	}
	lock, err := store.Lock(filepath.Join(paths.Data, "em-uso.lock"))
	if errors.Is(err, store.ErrLocked) {
		// O Wails avisa a janela existente e encerra este processo.
		return wails.Run(&options.App{Title: "Map Extractor", Width: 420, Height: 160, SingleInstanceLock: instance,
			AssetServer: &assetserver.Options{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				io.WriteString(w, `<!doctype html><meta charset="utf-8"><body style="font:16px sans-serif;padding:24px">O Map Extractor já está aberto em outra janela.`)
			})}})
	}
	if err != nil {
		return err
	}
	defer lock.Close()

	core, err := app.New(paths, win, app.Sources{})
	if err != nil {
		return err
	}

	return wails.Run(&options.App{
		Title: "Map Extractor", Width: 1320, Height: 860, MinWidth: 880, MinHeight: 600,
		BackgroundColour:   options.NewRGB(14, 25, 32),
		AssetServer:        &assetserver.Options{Assets: assets, Handler: app.TileHandler(core)},
		SingleInstanceLock: instance,
		OnStartup:          win.start,
		OnBeforeClose:      func(ctx context.Context) bool { return !confirmClose(ctx, core) },
		OnShutdown:         func(context.Context) { app.Close(core) },
		Bind:               []any{core},
		Linux:              &linux.Options{Icon: icon, ProgramName: "map-extractor", WebviewGpuPolicy: linux.WebviewGpuPolicyOnDemand},
		Windows:            &windows.Options{Theme: windows.SystemDefault},
	})
}

func confirmClose(ctx context.Context, core *app.App) bool {
	if !app.Busy(core) {
		return true
	}
	answer, err := runtime.MessageDialog(ctx, runtime.MessageDialogOptions{
		Type: runtime.QuestionDialog, Title: "Há trabalho em andamento",
		Message:       "O que já foi coletado está salvo. A extração será pausada e você poderá retomá-la depois.\n\nFechar o aplicativo?",
		DefaultButton: "Yes", Buttons: []string{"Yes", "No"},
	})
	return err != nil || answer == "Yes"
}
