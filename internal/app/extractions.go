package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"b2b-extractor/internal/domain"
	"b2b-extractor/internal/geo"
	"b2b-extractor/internal/worker"
)

// RegionPlan é a malha de busca de uma região.
type RegionPlan struct {
	AreaKm2 float64    `json:"areaKm2"`
	Cells   []geo.Cell `json:"cells"`
}

// PlanPreview resume uma pesquisa antes de iniciá-la.
type PlanPreview struct {
	Regions []RegionPlan `json:"regions"`
	Terms   []string     `json:"terms"`
	// Searches é a quantidade de buscas; SearchMinutes, o tempo aproximado só
	// para elas. A leitura das empresas depende de quantas forem encontradas.
	Searches          int     `json:"searches"`
	SearchMinutes     float64 `json:"searchMinutes"`
	SecondsPerCompany float64 `json:"secondsPerCompany"`
	Problem           string  `json:"problem"`
}

// PreviewPlan calcula a cobertura e o custo de uma configuração, mesmo parcial.
func (a *App) PreviewPlan(cfg domain.ExtractionConfig) PlanPreview {
	s := a.cfg()
	out := PlanPreview{Regions: []RegionPlan{}, Terms: []string{}}
	for _, n := range cfg.Niches {
		out.Terms = append(out.Terms, n.Terms()...)
	}
	cells := 0
	for _, r := range cfg.Regions {
		plan := RegionPlan{AreaKm2: geo.AreaKm2(r.RadiusKm), Cells: []geo.Cell{}}
		if r.RadiusKm >= geo.MinRadiusKm && r.RadiusKm <= geo.MaxRadiusKm {
			plan.Cells = worker.Cells(r, cfg.Density)
		}
		cells += len(plan.Cells)
		out.Regions = append(out.Regions, plan)
	}
	out.Searches = cells * len(out.Terms)
	// Valores observados: ~25 s para rolar uma lista e ~3 s para abrir uma ficha.
	delay := float64(s.DelayMinMs+s.DelayMaxMs) / 2000
	out.SearchMinutes = math.Ceil(float64(out.Searches) * (delay + 25) / 60 / float64(s.Workers))
	out.SecondsPerCompany = math.Round((delay+3)/float64(s.Workers)*10) / 10
	if _, err := worker.Plan(cfg); err != nil {
		out.Problem = err.Error()
	}
	return out
}

// StartExtraction grava a pesquisa e a coloca na fila.
func (a *App) StartExtraction(cfg domain.ExtractionConfig) (int64, error) {
	cfg.Name = strings.TrimSpace(cfg.Name)
	if cfg.Name == "" {
		cfg.Name = defaultName(cfg)
	}
	for i := range cfg.Regions {
		if strings.TrimSpace(cfg.Regions[i].Name) == "" {
			cfg.Regions[i].Name = fmt.Sprintf("Região %d", i+1)
		}
	}
	tasks, err := worker.Plan(cfg)
	if err != nil {
		return 0, err
	}
	id, err := a.store.CreateExtraction(context.Background(), cfg, tasks)
	if err != nil {
		return 0, err
	}
	return id, a.manager.Enqueue(id, cfg)
}

func defaultName(cfg domain.ExtractionConfig) string {
	short := func(names []string) string {
		if len(names) == 0 {
			return ""
		}
		if len(names) > 1 {
			return fmt.Sprintf("%s e mais %d", names[0], len(names)-1)
		}
		return names[0]
	}
	var niches, regions []string
	for _, n := range cfg.Niches {
		niches = append(niches, n.Name)
	}
	for _, r := range cfg.Regions {
		regions = append(regions, r.Name)
	}
	return short(niches) + " em " + short(regions)
}

// PauseExtraction interrompe uma extração preservando o que foi coletado.
func (a *App) PauseExtraction(id int64) error { return a.manager.Pause(id) }

// CancelExtraction encerra uma extração em definitivo.
func (a *App) CancelExtraction(id int64) error { return a.manager.Cancel(id) }

// ResumeExtraction recoloca na fila uma extração pausada.
func (a *App) ResumeExtraction(id int64) error {
	e, err := a.store.Extraction(context.Background(), id)
	if err != nil {
		return err
	}
	if e.Status != domain.StatusPaused {
		return errors.New("só é possível retomar extrações pausadas")
	}
	return a.manager.Enqueue(id, e.Config)
}

// RetryFailed repete as buscas e empresas que terminaram com erro.
func (a *App) RetryFailed(id int64) error {
	ctx := context.Background()
	e, err := a.store.Extraction(ctx, id)
	if err != nil {
		return err
	}
	if e.Status != domain.StatusDone && e.Status != domain.StatusPaused {
		return errors.New("aguarde a extração terminar ou pause-a antes de repetir os erros")
	}
	n, err := a.store.RetryFailed(ctx, id)
	if err != nil {
		return err
	}
	if n == 0 {
		return errors.New("não há erros para repetir")
	}
	return a.manager.Enqueue(id, e.Config)
}

// DeleteExtraction remove a extração do histórico, mantendo os leads.
func (a *App) DeleteExtraction(id int64) error {
	e, err := a.store.Extraction(context.Background(), id)
	if err != nil {
		return err
	}
	if e.Status == domain.StatusRunning || e.Status == domain.StatusPending {
		return errors.New("cancele a extração antes de removê-la")
	}
	return a.store.DeleteExtraction(context.Background(), id)
}

// Extractions lista todas as extrações.
func (a *App) Extractions() ([]domain.Extraction, error) {
	return a.store.Extractions(context.Background())
}

// ExtractionTasks lista as buscas de uma extração.
func (a *App) ExtractionTasks(id int64, status string, limit, offset int) ([]domain.Task, error) {
	return a.store.Tasks(context.Background(), id, status, min(max(limit, 1), 500), max(offset, 0))
}

// ExtractionLogs lista as ocorrências mais recentes de uma extração.
func (a *App) ExtractionLogs(id int64, level string) ([]domain.LogEntry, error) {
	return a.store.Logs(context.Background(), id, level, 200)
}

// Progress devolve o retrato atual das extrações ativas.
func (a *App) Progress() worker.Progress { return a.manager.Snapshot() }

func (a *App) onFinished(e domain.Extraction) {
	a.desktop.Emit(EventFinished, e)
	if e.Status != domain.StatusDone || !e.Config.AutoValidate || !a.cfg().ValidatorEnabled {
		return
	}
	_, err := a.store.CreateValidation(context.Background(), e.Name, e.Config.MinFollowers,
		domain.LeadFilter{ExtractionID: e.ID, Approval: domain.Yes})
	if err != nil {
		// Extração sem nenhum Instagram: não há o que validar.
		slog.Info("validação automática não criada", "extração", e.ID, "motivo", err)
		return
	}
	a.startNextValidation()
}

func (a *App) onValidation(r domain.ValidationRun) {
	a.desktop.Emit(EventValidation, r)
	if r.Status != domain.StatusRunning {
		go a.startNextValidation()
	}
}

// startNextValidation inicia a validação mais antiga da fila, se houver.
func (a *App) startNextValidation() {
	a.valMu.Lock()
	defer a.valMu.Unlock()
	if a.closing || a.validator.Running() != 0 {
		return
	}
	runs, err := a.store.Validations(context.Background())
	if err != nil {
		slog.Error("ler fila de validações", "erro", err)
		return
	}
	for i := len(runs) - 1; i >= 0; i-- {
		if runs[i].Status == domain.StatusPending {
			if err := a.startValidation(runs[i].ID); err != nil {
				slog.Error("iniciar validação", "erro", err)
			}
			return
		}
	}
}

func day(n int) time.Duration { return time.Duration(n) * 24 * time.Hour }
