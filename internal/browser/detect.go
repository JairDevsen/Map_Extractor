// Package browser localiza, instala e controla o navegador usado nas
// extrações.
package browser

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// Found é um navegador compatível encontrado no computador.
type Found struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type candidate struct{ name, path string }

func candidates(goos string, getenv func(string) string) []candidate {
	switch goos {
	case "windows":
		var out []candidate
		for _, root := range []string{getenv("ProgramFiles"), getenv("ProgramFiles(x86)"), getenv("LocalAppData")} {
			if root == "" {
				continue
			}
			for _, c := range []candidate{
				{"Google Chrome", `Google\Chrome\Application\chrome.exe`},
				{"Chromium", `Chromium\Application\chrome.exe`},
				{"Microsoft Edge", `Microsoft\Edge\Application\msedge.exe`},
				{"Brave", `BraveSoftware\Brave-Browser\Application\brave.exe`},
			} {
				out = append(out, candidate{c.name, root + `\` + c.path})
			}
		}
		return out
	case "darwin":
		return []candidate{
			{"Google Chrome", "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"},
			{"Chromium", "/Applications/Chromium.app/Contents/MacOS/Chromium"},
			{"Microsoft Edge", "/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge"},
			{"Brave", "/Applications/Brave Browser.app/Contents/MacOS/Brave Browser"},
		}
	}
	return []candidate{
		{"Google Chrome", "google-chrome-stable"}, {"Google Chrome", "google-chrome"},
		{"Chromium", "chromium"}, {"Chromium", "chromium-browser"},
		{"Microsoft Edge", "microsoft-edge-stable"}, {"Microsoft Edge", "microsoft-edge"},
		{"Brave", "brave-browser"}, {"Brave", "brave"},
	}
}

// Detect lista os navegadores instalados, em ordem de preferência.
func Detect() []Found {
	out := []Found{}
	seen := map[string]bool{}
	for _, c := range candidates(runtime.GOOS, os.Getenv) {
		path := c.path
		if !filepath.IsAbs(path) {
			var err error
			if path, err = exec.LookPath(path); err != nil {
				continue
			}
		}
		if info, err := os.Stat(path); err != nil || info.IsDir() {
			continue
		}
		real, err := filepath.EvalSymlinks(path)
		if err != nil {
			real = path
		}
		if !seen[real] {
			seen[real] = true
			out = append(out, Found{c.name, path})
		}
	}
	return out
}
