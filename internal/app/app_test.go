package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"b2b-extractor/internal/config"
	"b2b-extractor/internal/domain"
	"b2b-extractor/internal/instagram"
	"b2b-extractor/internal/scraper"
	"b2b-extractor/internal/worker"
)

// fakeDesktop registra os eventos como a interface os receberia: em JSON.
type fakeDesktop struct {
	mu     sync.Mutex
	events map[string][]string
	csv    string
	urls   []string
}

func (d *fakeDesktop) Emit(event string, data any) {
	raw, err := json.Marshal(data)
	if err != nil {
		panic(err)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.events[event] = append(d.events[event], string(raw))
}
func (d *fakeDesktop) count(event string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.events[event])
}
func (d *fakeDesktop) PickDirectory(_, initial string) (string, error) { return initial, nil }
func (d *fakeDesktop) PickCSV(string) (string, error)                  { return d.csv, nil }
func (d *fakeDesktop) OpenURL(u string)                                { d.urls = append(d.urls, u) }
func (d *fakeDesktop) OpenPath(string) error                           { return nil }

type fakeSession struct{}

func (fakeSession) Search(_ context.Context, q scraper.Query) (scraper.Listing, error) {
	var l scraper.Listing
	for i := 0; i < 3; i++ {
		id := fmt.Sprintf("%s-%d", q.Term, i)
		l.Places = append(l.Places, domain.PlaceRef{URL: "https://maps/" + id, PlaceID: id, Name: id, Lat: q.Center.Lat, Lng: q.Center.Lng, HasGeo: true})
	}
	return l, nil
}
func (fakeSession) Details(_ context.Context, p domain.PlaceRef) (domain.Business, error) {
	i := p.PlaceID[len(p.PlaceID)-1:]
	b := domain.Business{Name: "Empresa " + p.PlaceID, Phone: "813222000" + i, PlaceID: p.PlaceID,
		Address: "Rua " + p.PlaceID + ", 1" + i + " - Centro, Recife - PE", Website: "https://empresa" + i + ".com.br"}
	return b, nil
}
func (fakeSession) FindInstagram(_ context.Context, site string) (string, error) {
	if strings.Contains(site, "empresa0") {
		return "", nil
	}
	return "https://instagram.com/" + strings.TrimSuffix(strings.TrimPrefix(site, "https://"), ".com.br"), nil
}
func (fakeSession) Alive() bool { return true }
func (fakeSession) Close()      {}

type fakeProfile struct{}

func (fakeProfile) Description(_ context.Context, url string) (string, error) {
	if strings.Contains(url, "empresa1") {
		return "25 mil seguidores", nil
	}
	return "120 seguidores", nil
}
func (fakeProfile) Close() {}

func start(t *testing.T, dir string) (*App, *fakeDesktop) {
	t.Helper()
	t.Setenv("HOME", dir)
	d := &fakeDesktop{events: map[string][]string{}}
	paths := config.Paths{Data: filepath.Join(dir, "data"), Cache: filepath.Join(dir, "cache")}
	for _, p := range []string{paths.Data, paths.Cache} {
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	a, err := New(paths, d, Sources{
		Session: func(context.Context) (worker.Session, error) { return fakeSession{}, nil },
		Profile: func(context.Context) (instagram.Reader, error) { return fakeProfile{}, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	return a, d
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("tempo esgotado: %s", what)
}

// Percorre o caminho do usuário: configurar, extrair, validar, exportar, fechar
// e abrir de novo.
func TestFullJourney(t *testing.T) {
	dir := t.TempDir()
	a, d := start(t, dir)

	boot, err := a.Bootstrap()
	if err != nil || len(boot.Niches) < 15 || boot.Niches[0].Keywords == nil {
		t.Fatalf("%+v %v", boot.Niches, err)
	}
	s := boot.Settings
	s.ValidatorDelaySec, s.ExportDir = 3, filepath.Join(dir, "saida")
	if _, err := a.SaveSettings(s); err != nil {
		t.Fatal(err)
	}

	cfg := domain.ExtractionConfig{
		Regions:  []domain.Region{{Name: "Recife", City: "Recife", State: "PE", Lat: -8.05, Lng: -34.88, RadiusKm: 2}},
		Niches:   []domain.Niche{{Name: "Dentista"}},
		Criteria: domain.Criteria{Instagram: domain.Yes}, SearchWebsites: true, AutoValidate: true, MinFollowers: 10000,
	}
	if p := a.PreviewPlan(cfg); p.Searches != 1 || p.Problem != "" || len(p.Regions[0].Cells) != 1 {
		t.Errorf("prévia: %+v", p)
	}
	id, err := a.StartExtraction(cfg)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, "extração e validação", func() bool {
		runs, _ := a.Validations()
		return len(runs) == 1 && runs[0].Status == domain.StatusDone
	})
	list, _ := a.Extractions()
	if e := list[0]; e.Name != "Dentista em Recife" || e.Counters.NewLeads != 3 || e.Counters.Approved != 2 || e.Counters.Discarded != 1 {
		t.Errorf("%+v", e)
	}
	runs, _ := a.Validations()
	if runs[0].Total != 2 || runs[0].Approved != 1 || runs[0].Rejected != 1 {
		t.Errorf("%+v", runs[0])
	}
	eventually(t, "eventos de progresso", func() bool { return d.count(EventProgress) > 0 })
	if d.count(EventFinished) == 0 || d.count(EventValidation) == 0 {
		t.Error("faltaram eventos")
	}
	if !strings.Contains(d.events[EventProgress][0], `"extractions":[`) {
		t.Errorf("formato do evento: %s", d.events[EventProgress][0])
	}

	for i, req := range []ExportRequest{
		{Name: "todos", Format: "csv", Columns: s.ExportCols},
		{Name: "todos", Format: "xlsx", Columns: s.ExportCols, Filter: domain.LeadFilter{ExtractionID: id}},
		{Name: "todos", Format: "csv", Columns: s.ExportCols, Filter: domain.LeadFilter{ValidationID: runs[0].ID, InstaStatus: domain.InstaApproved}},
	} {
		rec, err := a.Export(req)
		if err != nil || rec.Rows != []int{3, 3, 1}[i] {
			t.Errorf("exportação %d: %+v %v", i, rec, err)
		}
		if i == 2 && filepath.Base(rec.Path) != "todos (2).csv" {
			t.Errorf("sobrescreveria um arquivo: %s", rec.Path)
		}
	}
	d.csv = filepath.Join(dir, "saida", "todos.csv")
	if r, err := a.ImportCSV(); err != nil || r.Added != 0 || r.Merged != 3 {
		t.Errorf("importar o próprio CSV não deve duplicar: %+v %v", r, err)
	}

	Close(a)
	b, _ := start(t, dir)
	defer Close(b)
	if boot, _ := b.Bootstrap(); boot.Settings.ValidatorDelaySec != 3 {
		t.Error("as configurações não persistiram")
	}
	if p, _ := b.Leads(domain.LeadFilter{}); p.Total != 3 {
		t.Errorf("os leads não persistiram: %d", p.Total)
	}
	if e, _ := b.Exports(); len(e) != 3 {
		t.Errorf("histórico de exportações: %d", len(e))
	}
	if err := b.DeleteExtraction(id); err != nil {
		t.Error(err)
	}
	if err := b.DeleteAllLeads(); err != nil {
		t.Error(err)
	}
	if dash, _ := b.Dashboard(7); dash.Leads != 0 {
		t.Errorf("%+v", dash)
	}
}

func TestRejectsBadInput(t *testing.T) {
	a, d := start(t, t.TempDir())
	defer Close(a)
	for _, u := range []string{"javascript:alert(1)", "file:///etc/passwd", "", "https://"} {
		if a.OpenURL(u) == nil {
			t.Errorf("%q aceito", u)
		}
	}
	if len(d.urls) != 0 {
		t.Error("abriu endereço inválido")
	}
	if _, err := a.StartExtraction(domain.ExtractionConfig{}); err == nil {
		t.Error("extração vazia aceita")
	}
	if _, err := a.Export(ExportRequest{Format: "csv", Columns: []string{"name"}}); err == nil {
		t.Error("exportação vazia aceita")
	}
	bad := a.DefaultSettings()
	bad.Workers = 99
	if s, err := a.SaveSettings(bad); err == nil || s.Workers == 99 {
		t.Error("configuração inválida aceita")
	}
	if a.ResumeExtraction(123) == nil {
		t.Error("extração inexistente")
	}
}
