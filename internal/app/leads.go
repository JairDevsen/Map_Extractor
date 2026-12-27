package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"b2b-extractor/internal/domain"
	"b2b-extractor/internal/exporter"
	"b2b-extractor/internal/instagram"
)

// ─── Leads ───────────────────────────────────────────────────────────────────

// Leads devolve uma página de leads filtrados.
func (a *App) Leads(f domain.LeadFilter) (domain.LeadPage, error) {
	return a.store.ListLeads(context.Background(), f)
}

// LeadIDs devolve todos os identificadores do filtro, para seleção em massa.
func (a *App) LeadIDs(f domain.LeadFilter) ([]int64, error) {
	return a.store.LeadIDs(context.Background(), f)
}

// LeadFacets lista os valores disponíveis para filtrar.
func (a *App) LeadFacets() (domain.LeadFacets, error) { return a.store.Facets(context.Background()) }

// Lead devolve os detalhes de uma empresa.
func (a *App) Lead(id int64) (domain.LeadDetail, error) {
	return a.store.GetLead(context.Background(), id)
}

// UpdateLead grava edições do usuário.
func (a *App) UpdateLead(l domain.Lead) (domain.Lead, error) {
	return a.store.UpdateLead(context.Background(), l)
}

// SetLeadStatus muda a etapa comercial de vários leads.
func (a *App) SetLeadStatus(ids []int64, status string) error {
	return a.store.SetLeadStatus(context.Background(), ids, status)
}

// AddTag acrescenta uma etiqueta a vários leads.
func (a *App) AddTag(ids []int64, tag string) error {
	return a.store.AddTag(context.Background(), ids, tag)
}

// DeleteLeads exclui leads definitivamente.
func (a *App) DeleteLeads(ids []int64) error { return a.store.DeleteLeads(context.Background(), ids) }

// DeleteAllLeads apaga todos os dados de empresas do computador.
func (a *App) DeleteAllLeads() error {
	if Busy(a) {
		return errors.New("pause ou cancele as extrações e validações antes de apagar os dados")
	}
	return a.store.DeleteAllLeads(context.Background())
}

// DuplicatePairs lista os pares aguardando revisão.
func (a *App) DuplicatePairs() ([]domain.DuplicatePair, error) {
	return a.store.DuplicatePairs(context.Background(), 100)
}

// ResolveDuplicate funde o par ou confirma que são empresas diferentes.
func (a *App) ResolveDuplicate(id int64, merge bool) error {
	return a.store.ResolveDuplicate(context.Background(), id, merge)
}

// ─── Nichos ──────────────────────────────────────────────────────────────────

func (a *App) Niches() ([]domain.Niche, error) { return a.store.Niches(context.Background()) }

func (a *App) SaveNiche(n domain.Niche) (domain.Niche, error) {
	return a.store.SaveNiche(context.Background(), n)
}

func (a *App) DeleteNiche(id int64) error { return a.store.DeleteNiche(context.Background(), id) }

func (a *App) NicheSets() ([]domain.NicheSet, error) { return a.store.NicheSets(context.Background()) }

func (a *App) SaveNicheSet(s domain.NicheSet) (domain.NicheSet, error) {
	return a.store.SaveNicheSet(context.Background(), s)
}

func (a *App) DeleteNicheSet(id int64) error { return a.store.DeleteNicheSet(context.Background(), id) }

// ─── Validador ───────────────────────────────────────────────────────────────

// Validations lista as validações realizadas.
func (a *App) Validations() ([]domain.ValidationRun, error) {
	return a.store.Validations(context.Background())
}

// ValidationItems lista os perfis de uma validação.
func (a *App) ValidationItems(id int64) ([]domain.ValidationItem, error) {
	return a.store.ValidationItems(context.Background(), id, false)
}

// ValidationRequest define quais leads validar.
type ValidationRequest struct {
	Name         string            `json:"name"`
	MinFollowers int               `json:"minFollowers"`
	Filter       domain.LeadFilter `json:"filter"`
}

// CreateValidation cria uma validação e a inicia ou coloca na fila.
func (a *App) CreateValidation(req ValidationRequest) (domain.ValidationRun, error) {
	if !a.cfg().ValidatorEnabled {
		return domain.ValidationRun{}, errors.New("o validador está desativado")
	}
	if req.MinFollowers < 0 {
		return domain.ValidationRun{}, errors.New("o mínimo de seguidores não pode ser negativo")
	}
	if strings.TrimSpace(req.Name) == "" {
		req.Name = "Validação de " + time.Now().Format("02/01/2006 15:04")
	}
	run, err := a.store.CreateValidation(context.Background(), strings.TrimSpace(req.Name), req.MinFollowers, req.Filter)
	if err != nil {
		return run, err
	}
	a.startNextValidation()
	return a.store.Validation(context.Background(), run.ID)
}

func (a *App) startValidation(id int64) error {
	s := a.cfg()
	return a.validator.Start(id, instagram.Options{Delay: time.Duration(s.ValidatorDelaySec) * time.Second, Reuse: day(s.ReuseDays)})
}

// ResumeValidation retoma uma validação pausada.
func (a *App) ResumeValidation(id int64) error {
	if err := a.store.SetValidationStatus(context.Background(), id, domain.StatusPending, ""); err != nil {
		return err
	}
	a.startNextValidation()
	return nil
}

// PauseValidation interrompe uma validação, que pode ser retomada.
func (a *App) PauseValidation(id int64) error {
	if a.validator.Running() == id {
		a.validator.Pause()
		return nil
	}
	return a.store.SetValidationStatus(context.Background(), id, domain.StatusPaused, "")
}

// CancelValidation encerra uma validação.
func (a *App) CancelValidation(id int64) error {
	if a.validator.Running() == id {
		a.validator.Cancel()
		return nil
	}
	return a.store.SetValidationStatus(context.Background(), id, domain.StatusCancelled, "")
}

// DeleteValidation remove uma validação do histórico.
func (a *App) DeleteValidation(id int64) error {
	if a.validator.Running() == id {
		return errors.New("cancele a validação antes de removê-la")
	}
	return a.store.DeleteValidation(context.Background(), id)
}

// ─── Exportação e importação ─────────────────────────────────────────────────

// ExportRequest define uma exportação.
type ExportRequest struct {
	Name    string            `json:"name"`
	Dir     string            `json:"dir"`
	Format  string            `json:"format"`
	Columns []string          `json:"columns"`
	Filter  domain.LeadFilter `json:"filter"`
}

// Export grava os leads do filtro em um arquivo novo.
func (a *App) Export(req ExportRequest) (domain.ExportRecord, error) {
	ctx, s := context.Background(), a.cfg()
	if req.Dir == "" {
		req.Dir = s.ExportDir
	}
	if !filepath.IsAbs(req.Dir) {
		return domain.ExportRecord{}, errors.New("escolha a pasta de destino")
	}
	if req.Name == "" {
		req.Name = "Leads " + time.Now().Format("2006-01-02 15h04")
	}
	page, err := a.store.ListLeads(ctx, req.Filter)
	if err != nil {
		return domain.ExportRecord{}, err
	}
	if page.Total == 0 {
		return domain.ExportRecord{}, errors.New("nenhum lead corresponde a esta seleção")
	}
	path := freePath(filepath.Join(req.Dir, exporter.FileName(req.Name, req.Format)))
	rows, err := exporter.Write(path, exporter.Options{Format: req.Format, Columns: req.Columns, Delimiter: s.CSVDelimiter, BOM: s.CSVBom},
		func(fn func(domain.Lead) error) error { return a.store.EachLead(ctx, req.Filter, fn) })
	if err != nil {
		return domain.ExportRecord{}, err
	}
	rec := domain.ExportRecord{Path: path, Format: req.Format, Rows: rows, CreatedAt: domain.NowMs()}
	return rec, a.store.AddExport(ctx, rec)
}

// freePath evita sobrescrever arquivos: "leads.csv" vira "leads (2).csv".
func freePath(path string) string {
	ext := filepath.Ext(path)
	base := strings.TrimSuffix(path, ext)
	for i := 2; ; i++ {
		if _, err := os.Stat(path); err != nil {
			return path
		}
		path = fmt.Sprintf("%s (%d)%s", base, i, ext)
	}
}

// Exports lista as exportações realizadas.
func (a *App) Exports() ([]domain.ExportRecord, error) { return a.store.Exports(context.Background()) }

// OpenExportDir mostra a pasta de um arquivo exportado.
func (a *App) OpenExportDir(path string) error {
	dir := filepath.Dir(path)
	if _, err := os.Stat(dir); err != nil {
		return errors.New("a pasta não existe mais")
	}
	return a.desktop.OpenPath(dir)
}

// ImportResult resume uma importação.
type ImportResult struct {
	Added  int  `json:"added"`
	Merged int  `json:"merged"`
	Chosen bool `json:"chosen"` // falso quando o usuário fecha o seletor
}

// ImportCSV importa uma planilha, inclusive as das versões anteriores.
func (a *App) ImportCSV() (ImportResult, error) {
	path, err := a.desktop.PickCSV("Escolha a planilha de leads")
	if err != nil || path == "" {
		return ImportResult{}, err
	}
	leads, err := exporter.ReadCSV(path)
	if err != nil {
		return ImportResult{}, err
	}
	res := ImportResult{Chosen: true}
	res.Added, res.Merged, err = a.store.ImportLeads(context.Background(), leads)
	a.desktop.Emit(EventLeads, nil)
	return res, err
}
