// Package worker executa as extrações: distribui tarefas entre workers,
// controla pausa, retomada e cancelamento, e publica o progresso.
package worker

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"b2b-extractor/internal/domain"
	"b2b-extractor/internal/geo"
	"b2b-extractor/internal/scraper"
	"b2b-extractor/internal/store"
	"b2b-extractor/internal/textnorm"
)

// Session é o que um worker precisa do mecanismo de extração.
type Session interface {
	Search(context.Context, scraper.Query) (scraper.Listing, error)
	Details(context.Context, domain.PlaceRef) (domain.Business, error)
	FindInstagram(context.Context, string) (string, error)
	Alive() bool
	Close()
}

// SessionFactory abre uma sessão para um worker.
type SessionFactory func(context.Context) (Session, error)

// Store é a persistência usada pelo gerenciador.
type Store interface {
	ClaimTask(ctx context.Context, extractionID int64) (*domain.Task, error)
	SaveListing(ctx context.Context, t domain.Task, refs []domain.PlaceRef, outOfArea int, children []domain.Task) error
	PendingPlaces(ctx context.Context, taskID int64) ([]domain.PlaceRef, error)
	IsKnownPlace(ctx context.Context, placeID string) (bool, error)
	RecordPlace(ctx context.Context, t domain.Task, ref domain.PlaceRef, biz *domain.Business, cfg domain.ExtractionConfig) (store.Outcome, error)
	SkipOutOfArea(ctx context.Context, t domain.Task, placeRowID int64) error
	FailPlace(ctx context.Context, t domain.Task, placeRowID int64, cause error) error
	FinishTask(ctx context.Context, taskID int64, status, msg string) error
	NoteAttempt(ctx context.Context, taskID int64, msg string) error
	ReleaseTask(ctx context.Context, taskID int64) error
	SetExtractionStatus(ctx context.Context, id int64, status, reason string) error
	AddElapsed(ctx context.Context, id, ms int64) error
	Extraction(ctx context.Context, id int64) (domain.Extraction, error)
	AddLog(ctx context.Context, e domain.LogEntry) (domain.LogEntry, error)
}

// Limits são os ajustes lidos das configurações.
type Limits struct {
	Workers         int
	MaxActive       int
	MaxSubdivisions int
	RegionCooldown  time.Duration
}

// Events recebe as atualizações do gerenciador. As funções são chamadas de
// goroutines dos workers e não devem bloquear.
type Events struct {
	Progress func(Progress)
	Log      func(domain.LogEntry)
	Finished func(domain.Extraction)
}

// Situações de um worker.
const (
	StateIdle     = "ocioso"
	StateOpening  = "abrindo navegador"
	StateListing  = "listando empresas"
	StateReading  = "lendo empresa"
	StateSite     = "consultando site"
	StateCooldown = "pausa entre regiões"
)

// WorkerState descreve o que um worker está fazendo.
type WorkerState struct {
	ID           int    `json:"id"`
	State        string `json:"state"`
	ExtractionID int64  `json:"extractionId"`
	Niche        string `json:"niche"`
	Term         string `json:"term"`
	Region       string `json:"region"`
	Company      string `json:"company"`
	Attempt      int    `json:"attempt"`
}

// Progress é o retrato periódico das extrações ativas.
type Progress struct {
	Extractions []domain.Extraction `json:"extractions"`
	Workers     []WorkerState       `json:"workers"`
}

const (
	maxTaskAttempts = 3
	// Falhas seguidas que indicam um problema geral (internet, mudança na
	// página), e não de uma empresa específica.
	maxFailStreak = 5
	progressEvery = 400 * time.Millisecond
)

var (
	errPaused    = errors.New("pausada pelo usuário")
	errCancelled = errors.New("cancelada pelo usuário")
	errShutdown  = errors.New("Interrompida pelo fechamento do aplicativo")
	errStreak    = errors.New("muitas falhas seguidas; verifique a conexão com a internet e tente retomar")
)

// run é uma extração na fila ou em andamento.
type run struct {
	id       int64
	cfg      domain.ExtractionConfig
	ctx      context.Context
	cancel   context.CancelCauseFunc
	inflight int
	streak   int
	lastTick time.Time
}

// Manager coordena todas as extrações.
type Manager struct {
	store  Store
	open   SessionFactory
	events Events
	// bg é usado nas gravações, que precisam terminar mesmo após uma pausa.
	bg context.Context

	mu      sync.Mutex
	cond    *sync.Cond
	limits  Limits
	queue   []*run
	active  []*run
	states  map[int]*WorkerState
	closing bool
	dirty   bool
	wg      sync.WaitGroup
	stop    chan struct{}
}

// NewManager inicia os workers, que ficam ociosos até haver trabalho.
func NewManager(st Store, open SessionFactory, limits Limits, events Events) *Manager {
	m := &Manager{store: st, open: open, events: events, bg: context.Background(),
		states: map[int]*WorkerState{}, stop: make(chan struct{})}
	m.cond = sync.NewCond(&m.mu)
	m.SetLimits(limits)
	m.wg.Add(1)
	go m.publish()
	return m
}

// SetLimits aplica novas configurações. Workers excedentes terminam a tarefa
// atual antes de sair.
func (m *Manager) SetLimits(l Limits) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.limits = l
	for id := 1; id <= l.Workers; id++ {
		if _, running := m.states[id]; !running && !m.closing {
			m.states[id] = &WorkerState{ID: id, State: StateIdle}
			m.wg.Add(1)
			go m.work(id)
		}
	}
	m.dirty = true
	m.cond.Broadcast()
}

// Enqueue coloca uma extração (nova ou pausada) na fila.
func (m *Manager) Enqueue(id int64, cfg domain.ExtractionConfig) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closing {
		return errors.New("o aplicativo está sendo encerrado")
	}
	if m.find(id) != nil {
		return errors.New("esta extração já está na fila ou em andamento")
	}
	if err := m.store.SetExtractionStatus(m.bg, id, domain.StatusPending, ""); err != nil {
		return err
	}
	ctx, cancel := context.WithCancelCause(context.Background())
	m.queue = append(m.queue, &run{id: id, cfg: cfg, ctx: ctx, cancel: cancel})
	m.dirty = true
	m.cond.Broadcast()
	return nil
}

func (m *Manager) find(id int64) *run {
	for _, list := range [][]*run{m.active, m.queue} {
		for _, r := range list {
			if r.id == id {
				return r
			}
		}
	}
	return nil
}

// Pause interrompe uma extração preservando tudo o que já foi coletado. Retorna
// quando os workers a tiverem largado.
func (m *Manager) Pause(id int64) error { return m.interrupt(id, errPaused) }

// Cancel encerra uma extração em definitivo.
func (m *Manager) Cancel(id int64) error {
	m.mu.Lock()
	idle := m.find(id) == nil
	m.mu.Unlock()
	if idle { // já pausada: basta mudar a situação
		return m.store.SetExtractionStatus(m.bg, id, domain.StatusCancelled, "")
	}
	return m.interrupt(id, errCancelled)
}

func (m *Manager) interrupt(id int64, cause error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.find(id)
	if r == nil {
		return errors.New("esta extração não está em andamento")
	}
	r.cancel(cause)
	m.settle(r)
	for m.find(id) == r {
		m.cond.Wait()
	}
	return nil
}

// settle retira uma extração interrompida quando nenhum worker a usa mais.
// Exige m.mu.
func (m *Manager) settle(r *run) {
	if r.ctx.Err() == nil || r.inflight > 0 || m.find(r.id) != r {
		return
	}
	status, reason := domain.StatusPaused, ""
	switch cause := context.Cause(r.ctx); {
	case errors.Is(cause, errCancelled):
		status = domain.StatusCancelled
	case !errors.Is(cause, errPaused):
		reason = cause.Error()
	}
	m.remove(r, status, reason)
}

// remove encerra o acompanhamento de uma extração. Exige m.mu.
func (m *Manager) remove(r *run, status, reason string) {
	m.tick(r)
	if err := m.store.SetExtractionStatus(m.bg, r.id, status, reason); err != nil {
		m.log(r.id, 0, "erro", "não foi possível gravar a situação da extração: "+err.Error())
	}
	drop := func(x *run) bool { return x == r }
	m.active = slices.DeleteFunc(m.active, drop)
	m.queue = slices.DeleteFunc(m.queue, drop)
	r.cancel(nil)
	if e, err := m.store.Extraction(m.bg, r.id); err == nil && m.events.Finished != nil {
		go m.events.Finished(e)
	}
	m.dirty = true
	m.cond.Broadcast()
}

// Shutdown interrompe tudo com segurança e espera os workers terminarem.
func (m *Manager) Shutdown() {
	m.mu.Lock()
	if m.closing {
		m.mu.Unlock()
		return
	}
	m.closing = true
	for _, r := range slices.Concat(m.active, m.queue) {
		r.cancel(errShutdown)
		m.settle(r)
	}
	m.cond.Broadcast()
	m.mu.Unlock()
	close(m.stop)
	m.wg.Wait()
}

// Snapshot devolve o estado atual das extrações ativas e dos workers.
func (m *Manager) Snapshot() Progress {
	m.mu.Lock()
	runs := slices.Concat(m.active, m.queue)
	p := Progress{Extractions: []domain.Extraction{}, Workers: []WorkerState{}}
	for _, s := range m.states {
		p.Workers = append(p.Workers, *s)
	}
	m.mu.Unlock()
	slices.SortFunc(p.Workers, func(a, b WorkerState) int { return a.ID - b.ID })
	for _, r := range runs {
		if e, err := m.store.Extraction(m.bg, r.id); err == nil {
			p.Extractions = append(p.Extractions, e)
		}
	}
	return p
}

// publish envia o progresso em intervalos regulares, em vez de a cada evento,
// para não sobrecarregar a interface.
func (m *Manager) publish() {
	defer m.wg.Done()
	ticker := time.NewTicker(progressEvery)
	defer ticker.Stop()
	for n := 0; ; n++ {
		select {
		case <-m.stop:
			return
		case <-ticker.C:
		}
		m.mu.Lock()
		// O cronômetro avança mesmo sem novidades.
		send := m.dirty || (len(m.active) > 0 && n%3 == 0)
		m.dirty = false
		if send {
			for _, r := range m.active {
				m.tick(r)
			}
		}
		m.mu.Unlock()
		if send && m.events.Progress != nil {
			m.events.Progress(m.Snapshot())
		}
	}
}

// tick acumula o tempo de execução. Exige m.mu.
func (m *Manager) tick(r *run) {
	if r.lastTick.IsZero() {
		return
	}
	now := time.Now()
	if err := m.store.AddElapsed(m.bg, r.id, now.Sub(r.lastTick).Milliseconds()); err == nil {
		r.lastTick = now
	}
}

func (m *Manager) log(extractionID, taskID int64, level, msg string) {
	e, err := m.store.AddLog(m.bg, domain.LogEntry{ExtractionID: extractionID, TaskID: taskID, Level: level, Message: msg})
	if err == nil && m.events.Log != nil {
		m.events.Log(e)
	}
}

// next entrega a próxima tarefa. Com block falso devolve nil se não houver
// trabalho imediato; com block verdadeiro, nil significa que o worker deve sair.
func (m *Manager) next(id int, block bool) (*run, *domain.Task) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for {
		if m.closing || id > m.limits.Workers {
			return nil, nil
		}
		for len(m.active) < m.limits.MaxActive && len(m.queue) > 0 {
			r := m.queue[0]
			m.queue = m.queue[1:]
			m.active = append(m.active, r)
			r.lastTick = time.Now()
			if err := m.store.SetExtractionStatus(m.bg, r.id, domain.StatusRunning, ""); err != nil {
				r.cancel(err)
			}
			m.dirty = true
		}
		freed := false
		for _, r := range slices.Clone(m.active) {
			if r.ctx.Err() != nil {
				m.settle(r)
				continue
			}
			t, err := m.store.ClaimTask(m.bg, r.id)
			if err != nil {
				r.cancel(fmt.Errorf("falha no banco de dados: %w", err))
				m.settle(r)
				continue
			}
			if t != nil {
				r.inflight++
				return r, t
			}
			if r.inflight == 0 {
				m.remove(r, domain.StatusDone, "")
				freed = true
			}
		}
		if freed && len(m.queue) > 0 {
			continue
		}
		if !block {
			return nil, nil
		}
		m.cond.Wait()
	}
}

func (m *Manager) setState(id int, fn func(*WorkerState)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.states[id]; s != nil {
		fn(s)
		m.dirty = true
	}
}

// worker é o estado local de uma goroutine.
type worker struct {
	id         int
	m          *Manager
	session    Session
	run        *run
	lastRegion string
}

func (w *worker) closeSession() {
	if w.session != nil {
		w.session.Close()
		w.session = nil
	}
}

func (w *worker) state(state, company string) {
	w.m.setState(w.id, func(s *WorkerState) { s.State, s.Company = state, company })
}

func (m *Manager) work(id int) {
	defer m.wg.Done()
	w := &worker{id: id, m: m}
	defer func() {
		w.closeSession()
		m.mu.Lock()
		delete(m.states, id)
		m.dirty = true
		m.mu.Unlock()
	}()
	for {
		r, t := m.next(id, false)
		if t == nil {
			// Sem trabalho: libera a memória do navegador antes de dormir.
			w.closeSession()
			w.run, w.lastRegion = nil, ""
			m.setState(id, func(s *WorkerState) { *s = WorkerState{ID: id, State: StateIdle} })
			if r, t = m.next(id, true); t == nil {
				return
			}
		}
		if w.run != r {
			w.closeSession()
			w.run, w.lastRegion = r, ""
		}
		m.setState(id, func(s *WorkerState) {
			*s = WorkerState{ID: id, State: StateOpening, ExtractionID: r.id, Niche: t.Niche, Term: t.Term, Region: t.RegionName, Attempt: t.Attempts + 1}
		})
		err := w.safely(*t)
		w.conclude(*t, err)
	}
}

// safely impede que uma falha inesperada derrube o aplicativo.
func (w *worker) safely(t domain.Task) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("falha interna: %v", p)
		}
	}()
	return w.process(t)
}

// fatal marca erros que devem parar a extração inteira.
type fatal struct{ error }

func (f fatal) Unwrap() error { return f.error }

// conclude registra o desfecho de uma tarefa.
func (w *worker) conclude(t domain.Task, err error) {
	m, r := w.m, w.run
	var stop fatal
	var dbErr error
	switch {
	case err == nil:
		dbErr = m.store.FinishTask(m.bg, t.ID, domain.StatusDone, "")
	case r.ctx.Err() != nil:
		dbErr = m.store.ReleaseTask(m.bg, t.ID)
	case errors.As(err, &stop):
		m.log(r.id, t.ID, "erro", err.Error())
		dbErr = m.store.ReleaseTask(m.bg, t.ID)
		r.cancel(stop.error)
	default:
		w.closeSession()
		dbErr = m.store.NoteAttempt(m.bg, t.ID, err.Error())
		where := fmt.Sprintf("“%s” em %s", t.Term, t.RegionName)
		if t.Attempts+1 < maxTaskAttempts {
			m.log(r.id, t.ID, "aviso", fmt.Sprintf("%s falhou e será repetida: %v", where, err))
			dbErr = errors.Join(dbErr, m.store.ReleaseTask(m.bg, t.ID))
		} else {
			m.log(r.id, t.ID, "erro", fmt.Sprintf("%s não foi concluída: %v", where, err))
			dbErr = errors.Join(dbErr, m.store.FinishTask(m.bg, t.ID, domain.StatusFailed, err.Error()))
		}
	}
	if dbErr != nil {
		r.cancel(fmt.Errorf("falha ao gravar os resultados: %w", dbErr))
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if err == nil {
		r.streak = 0
	} else if r.ctx.Err() == nil {
		if r.streak++; r.streak >= maxFailStreak {
			r.cancel(errStreak)
		}
	}
	r.inflight--
	m.settle(r)
	m.dirty = true
	m.cond.Broadcast()
}

func (w *worker) process(t domain.Task) error {
	m, r, ctx := w.m, w.run, w.run.ctx
	if w.lastRegion != "" && w.lastRegion != t.RegionName {
		m.mu.Lock()
		wait := m.limits.RegionCooldown
		m.mu.Unlock()
		if wait > 0 {
			w.state(StateCooldown, "")
			select {
			case <-ctx.Done():
				return context.Cause(ctx)
			case <-time.After(wait):
			}
		}
	}
	w.lastRegion = t.RegionName

	if w.session != nil && !w.session.Alive() {
		w.closeSession()
	}
	if w.session == nil {
		w.state(StateOpening, "")
		s, err := m.open(ctx)
		if err != nil {
			return fatal{err}
		}
		w.session = s
	}

	if !t.Listed {
		if err := w.list(t); err != nil {
			return err
		}
	}
	places, err := m.store.PendingPlaces(m.bg, t.ID)
	if err != nil {
		return fatal{err}
	}
	failures := 0
	for _, p := range places {
		err := w.visit(t, p)
		var stop fatal
		switch {
		case err == nil:
			failures = 0
		case ctx.Err() != nil, errors.As(err, &stop):
			return err
		case !w.session.Alive():
			return err // a tarefa volta à fila e continua deste ponto
		default:
			m.log(r.id, t.ID, "aviso", fmt.Sprintf("%s: %v", p.Name, err))
			if err := m.store.FailPlace(m.bg, t, p.ID, err); err != nil {
				return fatal{err}
			}
			if failures++; failures >= maxFailStreak {
				return fatal{errStreak}
			}
		}
		m.setState(w.id, func(*WorkerState) {})
	}
	return nil
}

func classify(err error) error {
	if errors.Is(err, domain.ErrBlocked) {
		return fatal{fmt.Errorf("%w. Aguarde algumas horas antes de retomar", err)}
	}
	return err
}

// list executa a busca, aplica o raio da região e divide a célula se a lista
// veio cheia.
func (w *worker) list(t domain.Task) error {
	m, ctx := w.m, w.run.ctx
	cfg := w.run.cfg
	if t.RegionIndex >= len(cfg.Regions) {
		return fatal{errors.New("a configuração da extração está inconsistente")}
	}
	region := cfg.Regions[t.RegionIndex]
	cell := geo.Cell{Point: geo.Point{Lat: t.Lat, Lng: t.Lng}, RadiusKm: t.CellKm}
	w.state(StateListing, "")
	listing, err := w.session.Search(ctx, scraper.Query{Term: t.Term, Center: cell.Point, CellKm: t.CellKm, Max: cfg.MaxPerSearch})
	if err != nil {
		return classify(err)
	}

	center := geo.Point{Lat: region.Lat, Lng: region.Lng}
	inside, outside := make([]domain.PlaceRef, 0, len(listing.Places)), 0
	for _, p := range listing.Places {
		if p.HasGeo && !geo.InRadius(center, geo.Point{Lat: p.Lat, Lng: p.Lng}, region.RadiusKm) {
			outside++
			continue
		}
		inside = append(inside, p)
	}

	var children []domain.Task
	m.mu.Lock()
	maxDepth := m.limits.MaxSubdivisions
	m.mu.Unlock()
	if listing.Saturated {
		if t.Depth < maxDepth {
			for _, c := range geo.Subdivide(cell) {
				if geo.DistanceKm(center, c.Point) > region.RadiusKm+c.RadiusKm {
					continue // não toca a região
				}
				child := t
				child.Lat, child.Lng, child.CellKm, child.Depth = c.Lat, c.Lng, c.RadiusKm, t.Depth+1
				children = append(children, child)
			}
			m.log(w.run.id, t.ID, "info", fmt.Sprintf("“%s” em %s atingiu o limite de resultados; a área foi dividida em %d buscas menores", t.Term, t.RegionName, len(children)))
		} else {
			m.log(w.run.id, t.ID, "aviso", fmt.Sprintf("“%s” em %s atingiu o limite de resultados; podem existir outras empresas nesta área", t.Term, t.RegionName))
		}
	}
	if err := m.store.SaveListing(m.bg, t, inside, outside, children); err != nil {
		return fatal{err}
	}
	return nil
}

// visit processa um estabelecimento da lista.
func (w *worker) visit(t domain.Task, p domain.PlaceRef) error {
	m, ctx, cfg := w.m, w.run.ctx, w.run.cfg
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	known, err := m.store.IsKnownPlace(m.bg, p.PlaceID)
	if err != nil {
		return fatal{err}
	}
	if known {
		_, err := m.store.RecordPlace(m.bg, t, p, nil, cfg)
		if err == nil {
			return nil
		}
		if !errors.Is(err, domain.ErrNotFound) {
			return fatal{err}
		}
		// O lead foi excluído neste instante: segue como novo.
	}

	w.state(StateReading, p.Name)
	biz, err := w.session.Details(ctx, p)
	if err != nil {
		return classify(err)
	}
	region := cfg.Regions[t.RegionIndex]
	if !p.HasGeo && biz.HasGeo && !geo.InRadius(geo.Point{Lat: region.Lat, Lng: region.Lng}, geo.Point{Lat: biz.Lat, Lng: biz.Lng}, region.RadiusKm) {
		if err := m.store.SkipOutOfArea(m.bg, t, p.ID); err != nil {
			return fatal{err}
		}
		return nil
	}
	if cfg.SearchWebsites && biz.Instagram == "" && biz.Website != "" && !textnorm.IsInstagram(biz.Website) {
		w.state(StateSite, p.Name)
		found, err := w.session.FindInstagram(ctx, biz.Website)
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		if err != nil {
			// O site fora do ar não invalida os dados da empresa.
			m.log(w.run.id, t.ID, "info", fmt.Sprintf("O site de %s não pôde ser consultado: %v", biz.Name, err))
		}
		biz.Instagram = found
	}
	if _, err := m.store.RecordPlace(m.bg, t, p, &biz, cfg); err != nil {
		return fatal{err}
	}
	return nil
}
