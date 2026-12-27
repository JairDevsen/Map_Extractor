package browser

import (
	"strings"
	"testing"
)

func TestCandidatesPerSystem(t *testing.T) {
	env := func(k string) string {
		return map[string]string{"ProgramFiles": `C:\Program Files`, "LocalAppData": `C:\Users\Ana\AppData\Local`}[k]
	}
	win := candidates("windows", env)
	if len(win) != 8 || win[0].path != `C:\Program Files\Google\Chrome\Application\chrome.exe` {
		t.Errorf("windows: %+v", win)
	}
	for _, c := range candidates("linux", env) {
		if strings.HasPrefix(c.path, "/") {
			t.Errorf("no Linux a busca deve usar o PATH, não %q", c.path)
		}
	}
	if len(candidates("darwin", env)) == 0 {
		t.Error("macOS sem candidatos")
	}
}
