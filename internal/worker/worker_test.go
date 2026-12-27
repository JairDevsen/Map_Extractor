package worker

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"b2b-extractor/internal/domain"
	"b2b-extractor/internal/geo"
	"b2b-extractor/internal/scraper"
	"b2b-extractor/internal/store"
)

var center = geo.Point{Lat: -8.05, Lng: -34.88}

// fakeSource simula o Google Maps com respostas programáveis.
type fakeSource struct {
	mu       sync.Mutex
	perQuery int
	delay    time.Duration
	search   func(scraper.Query) (scraper.Listing, error)
	details  func(domain.PlaceRef) error
	visited  map[string]int
	open     atomic.Int32
	dead     atomic.Bool
}

type fakeSession struct{ f *fakeSource }

func (f *fakeSource) factory(context.Context) (Session, error) {
	f.open.Add(1)
	return &fakeSession{f}, nil
}

func (s *fakeSession) Alive() bool { return !s.f.dead.Load() }
func (s *fakeSession) Close()      { s.f.open.Add(-1) }

func ref(term string, i int, p geo.Point) domain.PlaceRef {
	id := fmt.Sprintf("%s-%d", term, i)
	return domain.PlaceRef{URL: "https://maps/" + id, PlaceID: id, Name: id, Lat: p.Lat, Lng: p.Lng, HasGeo: true}
}

func (s *fakeSession) Search(ctx context.Context, q scraper.Query) (scraper.Listing, error) {
	if s.f.search != nil {
		return s.f.search(q)
	}
	var out scraper.Listing
	for i := 0; i < s.f.perQuery; i++ {
		out.Places = append(out.Places, ref(q.Term, i, center))
	}
	return out, ctx.Err()
}

func (s *fakeSession) Details(ctx context.Context, p domain.PlaceRef) (domain.Business, error) {
	select {
	case <-ctx.Done():
		return domain.Business{}, context.Cause(ctx)
	case <-time.After(s.f.delay):
	}
	if s.f.details != nil {
		if err := s.f.details(p); err != nil {
			return domain.Business{}, err
		}
	}
	s.f.mu.Lock()
	s.f.visited[p.PlaceID]++
	n := len(s.f.visited)
	s.f.mu.Unlock()
	return domain.Business{Name: "Empresa " + p.PlaceID, PlaceID: p.PlaceID, Website: "https://e.example",
		Address: fmt.Sprintf("Rua Teste, %d - Centro, Recife - PE", n), Lat: p.Lat, Lng: p.Lng, HasGeo: true}, nil
}

func (s *fakeSession) FindInstagram(context.Context, string) (string, error) {
	return "", errors.New("fora do ar")
}

type env struct {
	t  *testing.T
	st *store.Store
	m  *Manager
	f  *fakeSource
}

func setup(t *testing.T, f *fakeSource, l Limits) *env {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	f.visited = map[string]int{}
	if l.Workers == 0 {
		l.Workers = 1
	}
	if l.MaxActive == 0 {
		l.MaxActive = 1
	}
	m := NewManager(st, f.factory, l, Events{})
	t.Cleanup(func() { m.Shutdown(); st.Close() })
	return &env{t, st, m, f}
}

func config(terms ...string) domain.ExtractionConfig {
	cfg := domain.ExtractionConfig{Name: "Teste", Density: geo.DensityMedium,
		Regions: []domain.Region{{Name: "Recife", City: "Recife", State: "PE", Lat: center.Lat, Lng: center.Lng, RadiusKm: 3}}}
	for _, term := range terms {
		cfg.Niches = append(cfg.Niches, domain.Niche{Name: term})
	}
	return cfg
}

func (e *env) start(cfg domain.ExtractionConfig) int64 {
	e.t.Helper()
	tasks, err := Plan(cfg)
	if err != nil {
		e.t.Fatal(err)
	}
	id, err := e.st.CreateExtraction(context.Background(), cfg, tasks)
	if err != nil {
		e.t.Fatal(err)
	}
	if err := e.m.Enqueue(id, cfg); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *env) get(id int64) domain.Extraction {
	e.t.Helper()
	x, err := e.st.Extraction(context.Background(), id)
	if err != nil {
		e.t.Fatal(err)
	}
	return x
}

func (e *env) wait(id int64, what string, cond func(domain.Extraction) bool) domain.Extraction {
	e.t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if x := e.get(id); cond(x) {
			return x
		}
	}
	e.t.Fatalf("tempo esgotado esperando %s: %+v", what, e.get(id))
	return domain.Extraction{}
}

func is(status string) func(domain.Extraction) bool {
	return func(e domain.Extraction) bool { return e.Status == status }
}

func TestRunsToCompletionAndDedupes(t *testing.T) {
	e := setup(t, &fakeSource{perQuery: 4}, Limits{Workers: 3})
	x := e.wait(e.start(config("Dentista", "Advogado")), "conclusão", is(domain.StatusDone))
	if x.Counters.NewLeads != 8 || x.Counters.Processed != 8 || x.Progress != 1 {
		t.Errorf("%+v", x.Counters)
	}
	y := e.wait(e.start(config("Dentista")), "conclusão", is(domain.StatusDone))
	if y.Counters.Duplicates != 4 || y.Counters.NewLeads != 0 {
		t.Errorf("segunda extração: %+v", y.Counters)
	}
	for id, n := range e.f.visited {
		if n != 1 {
			t.Errorf("%s visitado %d vezes; conhecidos não devem ser abertos de novo", id, n)
		}
	}
	for end := time.Now().Add(2 * time.Second); e.f.open.Load() != 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("sessões ficaram abertas com os workers ociosos")
		}
	}
}

func TestPauseResumeLosesNothing(t *testing.T) {
	e := setup(t, &fakeSource{perQuery: 30, delay: 10 * time.Millisecond}, Limits{})
	cfg := config("Dentista")
	id := e.start(cfg)
	e.wait(id, "progresso", func(x domain.Extraction) bool { return x.Counters.Processed >= 3 })
	begin := time.Now()
	if err := e.m.Pause(id); err != nil {
		t.Fatal(err)
	}
	if time.Since(begin) > time.Second {
		t.Error("a pausa demorou")
	}
	p := e.get(id)
	if p.Status != domain.StatusPaused || p.Counters.Processed >= 30 {
		t.Fatalf("%+v", p)
	}
	time.Sleep(60 * time.Millisecond)
	if e.get(id).Counters.Processed != p.Counters.Processed {
		t.Error("continuou coletando depois da pausa")
	}
	if err := e.m.Enqueue(id, cfg); err != nil {
		t.Fatal(err)
	}
	x := e.wait(id, "conclusão", is(domain.StatusDone))
	if x.Counters.NewLeads != 30 || x.Counters.Found != 30 || len(e.f.visited) != 30 || x.ElapsedMs <= 0 {
		t.Errorf("%+v, visitados %d", x, len(e.f.visited))
	}
}

func TestCancelRunningPausedAndQueued(t *testing.T) {
	e := setup(t, &fakeSource{perQuery: 50, delay: 10 * time.Millisecond}, Limits{})
	a, b := e.start(config("A")), e.start(config("B"))
	e.wait(a, "progresso", func(x domain.Extraction) bool { return x.Counters.Processed > 0 })
	if e.get(b).Status != domain.StatusPending {
		t.Error("a segunda deveria aguardar na fila")
	}
	for _, id := range []int64{b, a} {
		if err := e.m.Cancel(id); err != nil {
			t.Fatal(err)
		}
		if x := e.get(id); x.Status != domain.StatusCancelled || x.TasksDone != x.TasksTotal {
			t.Errorf("%+v", x)
		}
	}
	if page, _ := e.st.ListLeads(context.Background(), domain.LeadFilter{}); page.Total == 0 {
		t.Error("cancelar não pode apagar o que foi coletado")
	}
	c := e.start(config("C"))
	e.wait(c, "progresso", func(x domain.Extraction) bool { return x.Counters.Processed > 0 })
	if err := errors.Join(e.m.Pause(c), e.m.Cancel(c)); err != nil {
		t.Fatal(err)
	}
	if e.get(c).Status != domain.StatusCancelled {
		t.Error("cancelar uma extração pausada")
	}
}

func TestShutdownThenRecover(t *testing.T) {
	f := &fakeSource{perQuery: 20, delay: 10 * time.Millisecond}
	e := setup(t, f, Limits{Workers: 2})
	cfg := config("A", "B")
	id := e.start(cfg)
	e.wait(id, "progresso", func(x domain.Extraction) bool { return x.Counters.Processed > 2 })
	e.m.Shutdown()
	if x := e.get(id); x.Status != domain.StatusPaused || x.Reason == "" {
		t.Fatalf("%+v", x)
	}
	m2 := NewManager(e.st, f.factory, Limits{Workers: 2, MaxActive: 1}, Events{})
	defer m2.Shutdown()
	if err := m2.Enqueue(id, cfg); err != nil {
		t.Fatal(err)
	}
	if x := e.wait(id, "conclusão", is(domain.StatusDone)); x.Counters.NewLeads != 40 {
		t.Errorf("%+v", x.Counters)
	}
}

func TestBlockPausesWithoutRetrying(t *testing.T) {
	var calls atomic.Int32
	f := &fakeSource{search: func(scraper.Query) (scraper.Listing, error) {
		calls.Add(1)
		return scraper.Listing{}, domain.ErrBlocked
	}}
	e := setup(t, f, Limits{})
	x := e.wait(e.start(config("A", "B", "C")), "pausa", is(domain.StatusPaused))
	if calls.Load() != 1 {
		t.Errorf("insistiu %d vezes após o bloqueio", calls.Load())
	}
	if !strings.Contains(x.Reason, "restringiu") {
		t.Errorf("motivo: %q", x.Reason)
	}
}

func TestTaskRetriesThenFailsWithoutStoppingOthers(t *testing.T) {
	f := &fakeSource{perQuery: 2}
	f.search = func(q scraper.Query) (scraper.Listing, error) {
		if q.Term == "Ruim" {
			return scraper.Listing{}, errors.New("falha simulada")
		}
		return scraper.Listing{Places: []domain.PlaceRef{ref(q.Term, 1, center)}}, nil
	}
	e := setup(t, f, Limits{})
	id := e.start(config("Ruim", "Bom"))
	x := e.wait(id, "conclusão", is(domain.StatusDone))
	if x.TasksError != 1 || x.Counters.NewLeads != 1 {
		t.Errorf("%+v", x)
	}
	failed, _ := e.st.Tasks(context.Background(), id, domain.StatusFailed, 10, 0)
	if len(failed) != 1 || failed[0].Attempts != maxTaskAttempts || failed[0].Error != "falha simulada" {
		t.Errorf("%+v", failed)
	}
}

func TestRepeatedPlaceFailuresPause(t *testing.T) {
	f := &fakeSource{perQuery: 20, details: func(domain.PlaceRef) error { return errors.New("sem internet") }}
	e := setup(t, f, Limits{})
	x := e.wait(e.start(config("A")), "pausa", is(domain.StatusPaused))
	if x.Counters.Errors != maxFailStreak || !strings.Contains(x.Reason, "conexão") {
		t.Errorf("%+v %q", x.Counters, x.Reason)
	}
}

func TestBrowserUnavailablePauses(t *testing.T) {
	e := setup(t, &fakeSource{}, Limits{})
	e.m.open = func(context.Context) (Session, error) { return nil, domain.ErrBrowserUnavailable }
	if x := e.wait(e.start(config("A")), "pausa", is(domain.StatusPaused)); !strings.Contains(x.Reason, "navegador") {
		t.Errorf("%q", x.Reason)
	}
}

func TestPanicDoesNotCrashApp(t *testing.T) {
	f := &fakeSource{search: func(scraper.Query) (scraper.Listing, error) { panic("bug") }}
	e := setup(t, f, Limits{})
	if x := e.wait(e.start(config("A")), "fim", is(domain.StatusDone)); x.TasksError != 1 {
		t.Errorf("%+v", x)
	}
}

func TestRadiusIsEnforcedAndSaturatedCellIsSplit(t *testing.T) {
	far := geo.Point{Lat: center.Lat + 0.05, Lng: center.Lng} // 5,5 km ao norte
	var cells []float64
	f := &fakeSource{search: func(q scraper.Query) (scraper.Listing, error) {
		cells = append(cells, q.CellKm)
		return scraper.Listing{Saturated: q.CellKm == 3, Places: []domain.PlaceRef{ref("in", len(cells), center), ref("out", len(cells), far)}}, nil
	}}
	e := setup(t, f, Limits{MaxSubdivisions: 1})
	x := e.wait(e.start(config("A")), "conclusão", is(domain.StatusDone))
	if len(cells) != 8 {
		t.Errorf("esperava a célula e 7 subdivisões, houve %d buscas", len(cells))
	}
	if x.Counters.OutOfArea != 8 || x.Counters.NewLeads != 8 {
		t.Errorf("%+v", x.Counters)
	}
}

func TestLimitsCanGrowAndShrink(t *testing.T) {
	e := setup(t, &fakeSource{perQuery: 5, delay: 5 * time.Millisecond}, Limits{})
	id := e.start(config("A", "B", "C", "D"))
	e.m.SetLimits(Limits{Workers: 4, MaxActive: 1})
	if n := len(e.m.Snapshot().Workers); n != 4 {
		t.Errorf("%d workers", n)
	}
	e.m.SetLimits(Limits{Workers: 1, MaxActive: 1})
	if x := e.wait(id, "conclusão", is(domain.StatusDone)); x.Counters.NewLeads != 20 {
		t.Errorf("%+v", x.Counters)
	}
	for end := time.Now().Add(2 * time.Second); len(e.m.Snapshot().Workers) != 1; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("os workers excedentes não saíram")
		}
	}
}

func TestPlanValidation(t *testing.T) {
	good := config("A")
	good.Niches[0].Keywords = []string{"B", "a", " "}
	if tasks, err := Plan(good); err != nil || len(tasks) != 2 {
		t.Errorf("%d tarefas, %v", len(tasks), err)
	}
	for name, mod := range map[string]func(*domain.ExtractionConfig){
		"sem região":  func(c *domain.ExtractionConfig) { c.Regions = nil },
		"sem nicho":   func(c *domain.ExtractionConfig) { c.Niches = nil },
		"raio enorme": func(c *domain.ExtractionConfig) { c.Regions[0].RadiusKm = 900 },
		"coordenada":  func(c *domain.ExtractionConfig) { c.Regions[0].Lat = 200 },
		"buscas demais": func(c *domain.ExtractionConfig) {
			c.Regions[0].RadiusKm, c.Density = 100, geo.DensityHigh
			c.Niches[0].Keywords = []string{"1", "2", "3"}
		},
	} {
		cfg := config("A")
		mod(&cfg)
		if _, err := Plan(cfg); err == nil {
			t.Errorf("%s: deveria falhar", name)
		}
	}
}
