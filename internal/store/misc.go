package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"b2b-extractor/internal/config"
	"b2b-extractor/internal/domain"
	"b2b-extractor/internal/textnorm"
)

func sortedNonEmpty(in []string) []string {
	out := []string{}
	for _, v := range in {
		if v != "" {
			out = append(out, v)
		}
	}
	slices.SortFunc(out, func(a, b string) int { return strings.Compare(textnorm.Fold(a), textnorm.Fold(b)) })
	return out
}

// evolution conta as coletas por dia no fuso local, incluindo dias sem coleta.
func (s *Store) evolution(ctx context.Context, days int) ([]domain.DayCount, error) {
	if days < 1 || days > 366 {
		days = 30
	}
	now := time.Now()
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local).AddDate(0, 0, 1-days)
	out := make([]domain.DayCount, days)
	index := make(map[string]int, days)
	for i := range out {
		out[i].Day = start.AddDate(0, 0, i).Format(time.DateOnly)
		index[out[i].Day] = i
	}
	type row struct {
		at       int64
		approved bool
	}
	rows, err := s.r.QueryContext(ctx, "SELECT collected_at, approved FROM leads WHERE collected_at >= ?", start.UnixMilli())
	list, err := collect(rows, err, func(r *sql.Rows) (row, error) {
		var v row
		return v, r.Scan(&v.at, &v.approved)
	})
	for _, v := range list {
		if i, ok := index[time.UnixMilli(v.at).Format(time.DateOnly)]; ok {
			out[i].Leads++
			if v.approved {
				out[i].Approved++
			}
		}
	}
	return out, err
}

// LoadSettings devolve as preferências gravadas sobre os valores padrão, de
// modo que opções criadas em versões novas já nasçam preenchidas.
func (s *Store) LoadSettings(ctx context.Context) (config.Settings, error) {
	cfg := config.Default()
	var raw string
	err := s.r.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = 'app'").Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	return cfg, json.Unmarshal([]byte(raw), &cfg)
}

// SaveSettings grava as preferências.
func (s *Store) SaveSettings(ctx context.Context, cfg config.Settings) error {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	_, err = s.w.ExecContext(ctx, "INSERT INTO settings(key, value) VALUES ('app', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value", string(raw))
	return err
}

// SeedNiches grava os nichos iniciais em um banco novo.
func (s *Store) SeedNiches(ctx context.Context, niches []domain.Niche) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		for _, n := range niches {
			kw, err := json.Marshal(append([]string{}, n.Keywords...)) // nunca null
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO niches(name, keywords, custom) VALUES (?,?,0)", n.Name, string(kw)); err != nil {
				return err
			}
		}
		return nil
	})
}

// Niches lista os nichos predefinidos e personalizados.
func (s *Store) Niches(ctx context.Context) ([]domain.Niche, error) {
	rows, err := s.r.QueryContext(ctx, "SELECT id, name, keywords, custom FROM niches")
	out, err := collect(rows, err, func(r *sql.Rows) (domain.Niche, error) {
		var n domain.Niche
		var kw string
		if err := r.Scan(&n.ID, &n.Name, &kw, &n.Custom); err != nil {
			return n, err
		}
		return n, json.Unmarshal([]byte(kw), &n.Keywords)
	})
	slices.SortFunc(out, func(a, b domain.Niche) int {
		return strings.Compare(textnorm.Fold(a.Name), textnorm.Fold(b.Name))
	})
	return out, err
}

// SaveNiche cria ou atualiza um nicho pelo nome.
func (s *Store) SaveNiche(ctx context.Context, n domain.Niche) (domain.Niche, error) {
	terms := n.Terms()
	if len(terms) == 0 || strings.TrimSpace(n.Name) == "" {
		return n, errors.New("informe o nome do nicho")
	}
	n.Name, n.Keywords = terms[0], terms[1:]
	kw, err := json.Marshal(n.Keywords)
	if err != nil {
		return n, err
	}
	err = s.w.QueryRowContext(ctx, `INSERT INTO niches(name, keywords, custom) VALUES (?,?,1)
		ON CONFLICT(name) DO UPDATE SET keywords = excluded.keywords RETURNING id, name, custom`, n.Name, string(kw)).
		Scan(&n.ID, &n.Name, &n.Custom)
	return n, err
}

// DeleteNiche remove um nicho da lista de sugestões.
func (s *Store) DeleteNiche(ctx context.Context, id int64) error {
	_, err := s.w.ExecContext(ctx, "DELETE FROM niches WHERE id = ?", id)
	return err
}

// NicheSets lista as combinações salvas.
func (s *Store) NicheSets(ctx context.Context) ([]domain.NicheSet, error) {
	rows, err := s.r.QueryContext(ctx, "SELECT id, name, niches FROM niche_sets ORDER BY name")
	return collect(rows, err, func(r *sql.Rows) (domain.NicheSet, error) {
		var v domain.NicheSet
		var raw string
		if err := r.Scan(&v.ID, &v.Name, &raw); err != nil {
			return v, err
		}
		return v, json.Unmarshal([]byte(raw), &v.Niches)
	})
}

// SaveNicheSet cria ou substitui uma combinação pelo nome.
func (s *Store) SaveNicheSet(ctx context.Context, set domain.NicheSet) (domain.NicheSet, error) {
	set.Name = strings.TrimSpace(set.Name)
	if set.Name == "" || len(set.Niches) == 0 {
		return set, errors.New("informe um nome e selecione ao menos um nicho")
	}
	raw, err := json.Marshal(set.Niches)
	if err != nil {
		return set, err
	}
	err = s.w.QueryRowContext(ctx, `INSERT INTO niche_sets(name, niches) VALUES (?,?)
		ON CONFLICT(name) DO UPDATE SET niches = excluded.niches RETURNING id`, set.Name, string(raw)).Scan(&set.ID)
	return set, err
}

// DeleteNicheSet remove uma combinação salva.
func (s *Store) DeleteNicheSet(ctx context.Context, id int64) error {
	_, err := s.w.ExecContext(ctx, "DELETE FROM niche_sets WHERE id = ?", id)
	return err
}

// AddExport registra uma exportação no histórico.
func (s *Store) AddExport(ctx context.Context, e domain.ExportRecord) error {
	_, err := s.w.ExecContext(ctx, "INSERT INTO exports(path, format, rows, created_at) VALUES (?,?,?,?)", e.Path, e.Format, e.Rows, domain.NowMs())
	return err
}

// Exports lista as exportações mais recentes.
func (s *Store) Exports(ctx context.Context) ([]domain.ExportRecord, error) {
	rows, err := s.r.QueryContext(ctx, "SELECT id, path, format, rows, created_at FROM exports ORDER BY id DESC LIMIT 100")
	return collect(rows, err, func(r *sql.Rows) (domain.ExportRecord, error) {
		var e domain.ExportRecord
		return e, r.Scan(&e.ID, &e.Path, &e.Format, &e.Rows, &e.CreatedAt)
	})
}

const validationQuery = `SELECT v.id, v.name, v.status, v.reason, v.min_followers, v.created_at, v.finished_at,
	COUNT(i.lead_id), COALESCE(SUM(i.status<>''),0), COALESCE(SUM(i.status='aprovado'),0),
	COALESCE(SUM(i.status='rejeitado'),0), COALESCE(SUM(i.status='indisponivel'),0)
	FROM validations v LEFT JOIN validation_items i ON i.validation_id = v.id `

func scanValidation(r *sql.Rows) (domain.ValidationRun, error) {
	var v domain.ValidationRun
	return v, r.Scan(&v.ID, &v.Name, &v.Status, &v.Reason, &v.MinFollowers, &v.CreatedAt, &v.FinishedAt,
		&v.Total, &v.Analyzed, &v.Approved, &v.Rejected, &v.Unavailable)
}

// CreateValidation registra uma validação para os leads com Instagram.
func (s *Store) CreateValidation(ctx context.Context, name string, minFollowers int, f domain.LeadFilter) (domain.ValidationRun, error) {
	f.Instagram = domain.Yes
	cond, args := where(f)
	var id int64
	err := s.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "INSERT INTO validations(name, status, min_followers, created_at) VALUES (?,?,?,?)",
			name, domain.StatusPending, minFollowers, domain.NowMs())
		if err != nil {
			return err
		}
		if id, err = res.LastInsertId(); err != nil {
			return err
		}
		res, err = tx.ExecContext(ctx, "INSERT INTO validation_items(validation_id, lead_id) SELECT ?, l.id FROM leads l WHERE "+cond, append([]any{id}, args...)...)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return errors.New("nenhum lead com Instagram nesta seleção")
		}
		return nil
	})
	if err != nil {
		return domain.ValidationRun{}, err
	}
	return s.Validation(ctx, id)
}

// Validation devolve uma validação com seus totais.
func (s *Store) Validation(ctx context.Context, id int64) (domain.ValidationRun, error) {
	rows, err := s.w.QueryContext(ctx, validationQuery+"WHERE v.id = ? GROUP BY v.id", id)
	list, err := collect(rows, err, scanValidation)
	if err == nil && len(list) == 0 {
		err = domain.ErrNotFound
	}
	if err != nil {
		return domain.ValidationRun{}, err
	}
	return list[0], nil
}

// Validations lista as validações, da mais recente para a mais antiga.
func (s *Store) Validations(ctx context.Context) ([]domain.ValidationRun, error) {
	rows, err := s.r.QueryContext(ctx, validationQuery+"GROUP BY v.id ORDER BY v.id DESC LIMIT 200")
	return collect(rows, err, scanValidation)
}

// ValidationItems lista os perfis de uma validação; onlyPending restringe aos
// que ainda não foram analisados.
func (s *Store) ValidationItems(ctx context.Context, id int64, onlyPending bool) ([]domain.ValidationItem, error) {
	q := `SELECT l.id, l.name, l.instagram, i.followers, i.status, i.message FROM validation_items i
		JOIN leads l ON l.id = i.lead_id WHERE i.validation_id = ?`
	if onlyPending {
		q += " AND i.status = ''"
	}
	rows, err := s.r.QueryContext(ctx, q+" ORDER BY i.status = '', l.id", id)
	return collect(rows, err, func(r *sql.Rows) (domain.ValidationItem, error) {
		var v domain.ValidationItem
		return v, r.Scan(&v.LeadID, &v.Name, &v.Instagram, &v.Followers, &v.Status, &v.Message)
	})
}

// SaveValidationItem grava o resultado de um perfil na validação e no lead. Um
// perfil indisponível não apaga a contagem obtida anteriormente. checkedAt é a
// data real da leitura, que pode ser anterior quando ela foi reaproveitada.
func (s *Store) SaveValidationItem(ctx context.Context, validationID int64, it domain.ValidationItem, checkedAt int64) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE validation_items SET status=?, followers=?, message=? WHERE validation_id=? AND lead_id=?",
			it.Status, it.Followers, it.Message, validationID, it.LeadID); err != nil {
			return err
		}
		q := "UPDATE leads SET insta_status=?1, insta_checked=?2, followers=?3 WHERE id=?4"
		if it.Followers < 0 {
			q = "UPDATE leads SET insta_status=?1, insta_checked=CASE WHEN followers<0 THEN ?2 ELSE insta_checked END WHERE id=?4"
		}
		_, err := tx.ExecContext(ctx, q, it.Status, checkedAt, it.Followers, it.LeadID)
		return err
	})
}

// KnownFollowers devolve a última contagem de um lead e quando foi obtida.
func (s *Store) KnownFollowers(ctx context.Context, leadID int64) (followers int, checkedAt int64, err error) {
	err = s.r.QueryRowContext(ctx, "SELECT followers, insta_checked FROM leads WHERE id = ?", leadID).Scan(&followers, &checkedAt)
	return
}

// SetValidationStatus atualiza o estado de uma validação.
func (s *Store) SetValidationStatus(ctx context.Context, id int64, status, reason string) error {
	var finished int64
	if status == domain.StatusDone || status == domain.StatusCancelled {
		finished = domain.NowMs()
	}
	_, err := s.w.ExecContext(ctx, "UPDATE validations SET status=?, reason=?, finished_at=? WHERE id=?", status, reason, finished, id)
	return err
}

// DeleteValidation remove uma validação do histórico; os leads permanecem.
func (s *Store) DeleteValidation(ctx context.Context, id int64) error {
	_, err := s.w.ExecContext(ctx, "DELETE FROM validations WHERE id = ?", id)
	return err
}
