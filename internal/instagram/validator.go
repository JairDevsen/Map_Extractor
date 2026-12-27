// Package instagram classifica leads pela quantidade de seguidores do perfil
// público no Instagram.
package instagram

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"b2b-extractor/internal/domain"
	"b2b-extractor/internal/scraper"
)

var followRegex = regexp.MustCompile(`(?i)([\d.,]+)\s*(milhões|milhão|mil|mi|bi|[KMB])?\s*(?:de\s+)?(?:followers|seguidores)`)

var multipliers = map[string]float64{
	"K": 1e3, "MIL": 1e3, "M": 1e6, "MI": 1e6, "MILHÃO": 1e6, "MILHÕES": 1e6, "B": 1e9, "BI": 1e9,
}

// ParseFollowers extrai a quantidade de seguidores da descrição do perfil, em
// português ("12,5 mil seguidores") ou inglês ("12.5K Followers").
func ParseFollowers(content string) (int, error) {
	content = strings.ReplaceAll(content, "\u00a0", " ")
	m := followRegex.FindStringSubmatch(content)
	if m == nil {
		return 0, errors.New("a quantidade de seguidores não foi encontrada")
	}
	number, suffix := strings.Trim(m[1], ".,"), strings.ToUpper(m[2])
	if suffix == "" {
		// Sem sufixo, ponto e vírgula são separadores de milhar: 3.541 = 3541.
		return strconv.Atoi(strings.NewReplacer(".", "", ",", "").Replace(number))
	}
	// Com sufixo, são separadores decimais: 12,5 mil = 12500.
	base, err := strconv.ParseFloat(strings.ReplaceAll(number, ",", "."), 64)
	if err != nil {
		return 0, err
	}
	return int(base*multipliers[suffix] + 0.5), nil
}

// Reader lê a descrição pública de um perfil.
type Reader interface {
	Description(ctx context.Context, profileURL string) (string, error)
	Close()
}

// Store é a persistência usada pelo validador.
type Store interface {
	Validation(ctx context.Context, id int64) (domain.ValidationRun, error)
	ValidationItems(ctx context.Context, id int64, onlyPending bool) ([]domain.ValidationItem, error)
	SaveValidationItem(ctx context.Context, validationID int64, it domain.ValidationItem, checkedAt int64) error
	KnownFollowers(ctx context.Context, leadID int64) (followers int, checkedAt int64, err error)
	SetValidationStatus(ctx context.Context, id int64, status, reason string) error
}

// Options ajusta o ritmo da validação.
type Options struct {
	Delay time.Duration
	// Reuse é a idade máxima de uma contagem já conhecida para dispensar nova
	// visita. Zero desativa o reaproveitamento.
	Reuse time.Duration
}

// maxLoginWalls é a quantidade de pedidos de login seguidos que encerra a
// validação: insistir não traria resultado e só geraria acessos inúteis.
const maxLoginWalls = 5

// Validator executa uma validação por vez.
type Validator struct {
	store    Store
	open     func(context.Context) (Reader, error)
	onChange func(domain.ValidationRun)

	mu     sync.Mutex
	id     int64
	cancel context.CancelCauseFunc
	done   chan struct{}
}

// New cria o validador. onChange é chamado a cada perfil e mudança de estado.
func New(st Store, open func(context.Context) (Reader, error), onChange func(domain.ValidationRun)) *Validator {
	return &Validator{store: st, open: open, onChange: onChange}
}

var (
	errPaused    = errors.New("")
	errCancelled = errors.New("cancelada pelo usuário")
	errShutdown  = errors.New("Interrompida pelo fechamento do aplicativo")
)

// Running devolve o identificador da validação em andamento, ou 0.
func (v *Validator) Running() int64 {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.id
}

// Start inicia ou retoma uma validação em segundo plano.
func (v *Validator) Start(id int64, opts Options) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.id != 0 {
		return errors.New("já existe uma validação em andamento")
	}
	if err := v.store.SetValidationStatus(context.Background(), id, domain.StatusRunning, ""); err != nil {
		return err
	}
	ctx, cancel := context.WithCancelCause(context.Background())
	v.id, v.cancel, v.done = id, cancel, make(chan struct{})
	go v.run(ctx, id, opts, v.done)
	return nil
}

// Pause interrompe a validação, que pode ser retomada depois.
func (v *Validator) Pause() { v.stop(errPaused) }

// Cancel encerra a validação em definitivo.
func (v *Validator) Cancel() { v.stop(errCancelled) }

// Shutdown interrompe a validação no fechamento do aplicativo.
func (v *Validator) Shutdown() { v.stop(errShutdown) }

func (v *Validator) stop(cause error) {
	v.mu.Lock()
	cancel, done := v.cancel, v.done
	v.mu.Unlock()
	if cancel != nil {
		cancel(cause)
		<-done
	}
}

func (v *Validator) run(ctx context.Context, id int64, opts Options, done chan struct{}) {
	bg := context.Background()
	err := v.process(ctx, id, opts)
	status, reason := domain.StatusDone, ""
	if err != nil {
		status, reason = domain.StatusPaused, err.Error()
		if errors.Is(err, errCancelled) {
			status, reason = domain.StatusCancelled, ""
		}
	}
	_ = v.store.SetValidationStatus(bg, id, status, reason) // sem banco, não há onde registrar
	v.mu.Lock()
	v.id, v.cancel, v.done = 0, nil, nil
	v.mu.Unlock()
	close(done)
	v.notify(id)
}

func (v *Validator) notify(id int64) {
	if r, err := v.store.Validation(context.Background(), id); err == nil {
		v.onChange(r)
	}
}

func (v *Validator) process(ctx context.Context, id int64, opts Options) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("falha interna: %v", p)
		}
	}()
	bg := context.Background()
	run, err := v.store.Validation(bg, id)
	if err != nil {
		return err
	}
	items, err := v.store.ValidationItems(bg, id, true)
	if err != nil {
		return err
	}
	var reader Reader
	defer func() {
		if reader != nil {
			reader.Close()
		}
	}()

	walls := 0
	for _, it := range items {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		followers, at, err := v.store.KnownFollowers(bg, it.LeadID)
		if err != nil {
			return err
		}
		if fresh := time.Since(time.UnixMilli(at)) < opts.Reuse; followers >= 0 && fresh {
			judge(&it, followers, run.MinFollowers)
			it.Message = "Contagem reaproveitada de validação anterior"
		} else {
			if reader == nil {
				if reader, err = v.open(ctx); err != nil {
					return err
				}
			} else if err := wait(ctx, opts.Delay); err != nil {
				return err
			}
			at = domain.NowMs()
			content, err := reader.Description(ctx, it.Instagram)
			if ctx.Err() != nil {
				return context.Cause(ctx)
			}
			if errors.Is(err, domain.ErrBlocked) || errors.Is(err, domain.ErrBrowserUnavailable) {
				return err
			}
			if errors.Is(err, scraper.ErrConnection) { // o perfil continua pendente
				return fmt.Errorf("%w; verifique a internet e retome", err)
			}
			if err == nil {
				followers, err = ParseFollowers(content)
			}
			if err != nil {
				it.Status, it.Followers, it.Message = domain.InstaUnavailable, -1, err.Error()
			} else {
				judge(&it, followers, run.MinFollowers)
			}
			if errors.Is(err, scraper.ErrLoginWall) {
				if walls++; walls == maxLoginWalls {
					// Este perfil continua pendente e será o primeiro da retomada.
					return fmt.Errorf("o Instagram está pedindo login em todos os perfis; aguarde algumas horas e retome")
				}
			} else {
				walls = 0
			}
		}
		if err := v.store.SaveValidationItem(bg, id, it, at); err != nil {
			return err
		}
		v.notify(id)
	}
	return nil
}

func judge(it *domain.ValidationItem, followers, minimum int) {
	it.Followers, it.Status, it.Message = followers, domain.InstaRejected, ""
	if followers >= minimum {
		it.Status = domain.InstaApproved
	}
}

func wait(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return context.Cause(ctx)
	case <-timer.C:
		return nil
	}
}
