package config

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDefaultsAreValid(t *testing.T) {
	d := Default()
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	if d.Workers != 1 || d.MinFollowers != 10000 {
		t.Error("os padrões conservadores mudaram")
	}
}

func TestValidateReportsEveryProblem(t *testing.T) {
	s := Default()
	s.Workers, s.DelayMinMs, s.DelayMaxMs = 50, 9000, 3000
	s.TileURL, s.BrowserPath, s.CSVDelimiter = "ftp://x", "/nao/existe", "|"
	err := s.Validate()
	if err == nil {
		t.Fatal("deveria falhar")
	}
	for _, want := range []string{"Workers", "intervalo máximo", "mapa", "navegador não encontrado", "Separador"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("faltou %q em: %v", want, err)
		}
	}
}

func TestPortablePaths(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MAP_EXTRACTOR_HOME", home)
	p, err := ResolvePaths()
	if err != nil || p.Data != filepath.Join(home, "data") {
		t.Errorf("%+v %v", p, err)
	}
}

func TestWaylandShowsBrowserByDefault(t *testing.T) {
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	if dataHomeIsLinux() && defaultHeadless() {
		t.Error("em Wayland o navegador deveria ficar visível por padrão")
	}
}

func dataHomeIsLinux() bool { return runtime.GOOS == "linux" }
