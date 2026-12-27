// Comando empacotar gera os arquivos de distribuição em dist-pacotes/.
//
//	go run ./cmd/empacotar            pacote do sistema atual
//	go run ./cmd/empacotar windows    pacote do Windows, a partir de qualquer sistema
//
// macOS e Linux usam componentes nativos e só podem ser gerados no próprio
// sistema.
package main

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	binDir = "build/bin"
	outDir = "dist-pacotes"
)

func main() {
	target := runtime.GOOS
	if len(os.Args) > 1 {
		target = os.Args[1]
	}
	if err := pack(target); err != nil {
		fmt.Fprintln(os.Stderr, "Erro:", err)
		os.Exit(1)
	}
}

func pack(target string) error {
	if target != "windows" && target != runtime.GOOS {
		return fmt.Errorf("o pacote para %s só pode ser gerado nesse sistema", target)
	}
	version, err := productVersion()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	out := filepath.Join(outDir, "map-extractor-"+version)

	switch target {
	case "windows":
		args := []string{"-platform", "windows/amd64"}
		_, nsisErr := exec.LookPath("makensis")
		if nsisErr == nil {
			args = append(args, "-nsis")
		} else {
			fmt.Println("NSIS não encontrado: será gerado só o executável portátil, sem instalador.")
		}
		if err := build(args...); err != nil {
			return err
		}
		err := copyFile(filepath.Join(binDir, "map-extractor.exe"), out+"-windows-portatil.exe")
		if err == nil && nsisErr == nil {
			err = copyFile(filepath.Join(binDir, "Map Extractor-amd64-installer.exe"), out+"-windows-instalador.exe")
		}
		return err
	case "darwin":
		if err := build("-platform", "darwin/universal"); err != nil {
			return err
		}
		apps, err := filepath.Glob(filepath.Join(binDir, "*.app"))
		if err != nil || len(apps) != 1 {
			return fmt.Errorf("aplicativo não encontrado em %s (%d candidatos)", binDir, len(apps))
		}
		// O ditto preserva permissões e a estrutura do aplicativo.
		return run("ditto", "-c", "-k", "--keepParent", apps[0], out+"-macos-universal.zip")
	case "linux":
		if err := build("-tags", "webkit2_41"); err != nil {
			return err
		}
		return tarball(filepath.Join(binDir, "map-extractor"), out+"-linux-"+runtime.GOARCH+"-portatil.tar.gz")
	}
	return fmt.Errorf("sistema sem suporte: %s", target)
}

func productVersion() (string, error) {
	raw, err := os.ReadFile("wails.json")
	if err != nil {
		return "", fmt.Errorf("execute na pasta do projeto: %w", err)
	}
	var cfg struct {
		Info struct {
			ProductVersion string `json:"productVersion"`
		} `json:"info"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return "", err
	}
	if cfg.Info.ProductVersion == "" {
		return "", errors.New("wails.json não informa productVersion")
	}
	return cfg.Info.ProductVersion, nil
}

func build(args ...string) error {
	wails, err := exec.LookPath("wails")
	if err != nil {
		// A pasta de programas do Go muitas vezes não está no PATH.
		gopath, _ := exec.Command("go", "env", "GOPATH").Output()
		wails, err = exec.LookPath(filepath.Join(strings.TrimSpace(string(gopath)), "bin", "wails"))
	}
	if err != nil {
		return errors.New("wails não encontrado; instale com: go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.5")
	}
	return run(wails, append([]string{"build", "-clean", "-trimpath"}, args...)...)
}

func run(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

// tarball mantém a permissão de execução, que um zip comum pode perder.
func tarball(from, to string) error {
	content, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	zw := gzip.NewWriter(out)
	tw := tar.NewWriter(zw)
	err = tw.WriteHeader(&tar.Header{Name: filepath.Base(from), Mode: 0o755, Size: int64(len(content))})
	if err == nil {
		_, err = tw.Write(content)
	}
	return errors.Join(err, tw.Close(), zw.Close(), out.Close())
}
