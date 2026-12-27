package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"b2b-extractor/internal/domain"
	"b2b-extractor/internal/textnorm"
)

const counterCols = "found, processed, new_leads, approved, discarded, duplicates, out_of_area, errors"

func counterDest(c *domain.Counters) []any {
	return []any{&c.Found, &c.Processed, &c.NewLeads, &c.Approved, &c.Discarded, &c.Duplicates, &c.OutOfArea, &c.Errors}
}

// addCounters soma os incrementos na tarefa e na extração, na mesma transação
// do dado que os originou.
func addCounters(ctx context.Context, tx *sql.Tx, t domain.Task, d domain.Counters) error {
	const q = `UPDATE %s SET found=found+?, processed=processed+?, new_leads=new_leads+?, approved=approved+?,
		discarded=discarded+?, duplicates=duplicates+?, out_of_area=out_of_area+?, errors=errors+? WHERE id=?`
	args := []any{d.Found, d.Processed, d.NewLeads, d.Approved, d.Discarded, d.Duplicates, d.OutOfArea, d.Errors}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(q, "tasks"), append(args, t.ID)...); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, fmt.Sprintf(q, "extractions"), append(args[:8:8], t.ExtractionID)...)
	return err
}

func insertTasks(ctx context.Context, tx *sql.Tx, extractionID int64, tasks []domain.Task) error {
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO tasks(extraction_id, niche, term, region_index, region_name, lat, lng, cell_km, depth)
		VALUES (?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, t := range tasks {
		if _, err := stmt.ExecContext(ctx, extractionID, t.Niche, t.Term, t.RegionIndex, t.RegionName, t.Lat, t.Lng, t.CellKm, t.Depth); err != nil {
			return err
		}
	}
	return nil
}

// CreateExtraction grava a pesquisa e suas tarefas como pendentes.
func (s *Store) CreateExtraction(ctx context.Context, cfg domain.ExtractionConfig, tasks []domain.Task) (int64, error) {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return 0, err
	}
	var id int64
	err = s.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "INSERT INTO extractions(name, status, config, created_at) VALUES (?,?,?,?)",
			cfg.Name, domain.StatusPending, string(raw), domain.NowMs())
		if err != nil {
			return err
		}
		if id, err = res.LastInsertId(); err != nil {
			return err
		}
		return insertTasks(ctx, tx, id, tasks)
	})
	return id, err
}

const extractionQuery = `SELECT e.id, e.name, e.status, e.reason, e.config, e.elapsed_ms, e.created_at, e.started_at, e.finished_at,
	e.found, e.processed, e.new_leads, e.approved, e.discarded, e.duplicates, e.out_of_area, e.errors,
	(SELECT COUNT(*) FROM tasks t WHERE t.extraction_id = e.id),
	(SELECT COUNT(*) FROM tasks t WHERE t.extraction_id = e.id AND t.status NOT IN ('pendente','executando')),
	(SELECT COUNT(*) FROM tasks t WHERE t.extraction_id = e.id AND t.status = 'erro'),
	(SELECT COALESCE(SUM(MIN(1.0, 1.0 * t.processed / t.found)), 0) FROM tasks t
		WHERE t.extraction_id = e.id AND t.status IN ('pendente','executando') AND t.found > 0)
	FROM extractions e `

func scanExtraction(r *sql.Rows) (domain.Extraction, error) {
	var e domain.Extraction
	var raw string
	var partial float64
	dest := []any{&e.ID, &e.Name, &e.Status, &e.Reason, &raw, &e.ElapsedMs, &e.CreatedAt, &e.StartedAt, &e.FinishedAt}
	dest = append(dest, counterDest(&e.Counters)...)
	if err := r.Scan(append(dest, &e.TasksTotal, &e.TasksDone, &e.TasksError, &partial)...); err != nil {
		return e, err
	}
	if e.TasksTotal > 0 {
		e.Progress = (float64(e.TasksDone) + partial) / float64(e.TasksTotal)
	}
	return e, json.Unmarshal([]byte(raw), &e.Config)
}

// Extraction devolve uma extração com o progresso atual.
func (s *Store) Extraction(ctx context.Context, id int64) (domain.Extraction, error) {
	rows, err := s.r.QueryContext(ctx, extractionQuery+"WHERE e.id = ?", id)
	list, err := collect(rows, err, scanExtraction)
	if err == nil && len(list) == 0 {
		err = domain.ErrNotFound
	}
	if err != nil {
		return domain.Extraction{}, err
	}
	return list[0], nil
}

// Extractions lista todas as extrações, da mais recente para a mais antiga.
func (s *Store) Extractions(ctx context.Context) ([]domain.Extraction, error) {
	rows, err := s.r.QueryContext(ctx, extractionQuery+"ORDER BY e.id DESC")
	return collect(rows, err, scanExtraction)
}

const taskCols = `id, extraction_id, niche, term, region_index, region_name, lat, lng, cell_km, depth, status,
	attempts, listed, error, started_at, finished_at, ` + counterCols

func scanTask(r *sql.Rows) (domain.Task, error) {
	var t domain.Task
	dest := []any{&t.ID, &t.ExtractionID, &t.Niche, &t.Term, &t.RegionIndex, &t.RegionName, &t.Lat, &t.Lng, &t.CellKm,
		&t.Depth, &t.Status, &t.Attempts, &t.Listed, &t.Error, &t.StartedAt, &t.FinishedAt}
	return t, r.Scan(append(dest, counterDest(&t.Counters)...)...)
}

// Tasks lista as tarefas de uma extração, opcionalmente por situação.
func (s *Store) Tasks(ctx context.Context, extractionID int64, status string, limit, offset int) ([]domain.Task, error) {
	q, args := "SELECT "+taskCols+" FROM tasks WHERE extraction_id = ?", []any{extractionID}
	if status != "" {
		q, args = q+" AND status = ?", append(args, status)
	}
	rows, err := s.r.QueryContext(ctx, q+" ORDER BY id LIMIT ? OFFSET ?", append(args, limit, offset)...)
	return collect(rows, err, scanTask)
}

// ClaimTask reserva a próxima tarefa pendente. Devolve nil quando não há mais.
func (s *Store) ClaimTask(ctx context.Context, extractionID int64) (*domain.Task, error) {
	rows, err := s.w.QueryContext(ctx, `UPDATE tasks SET status='executando',
		started_at = CASE WHEN started_at = 0 THEN ? ELSE started_at END
		WHERE id = (SELECT id FROM tasks WHERE extraction_id = ? AND status = 'pendente' ORDER BY id LIMIT 1)
		RETURNING `+taskCols, domain.NowMs(), extractionID)
	list, err := collect(rows, err, scanTask)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// SaveListing grava os estabelecimentos listados e, se a célula estava cheia,
// as tarefas das subdivisões. A lista gravada é o que permite retomar no meio.
func (s *Store) SaveListing(ctx context.Context, t domain.Task, refs []domain.PlaceRef, outOfArea int, children []domain.Task) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		found := 0
		for _, p := range refs {
			res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO task_places(task_id, url, place_id, name, lat, lng, has_geo)
				VALUES (?,?,?,?,?,?,?)`, t.ID, p.URL, p.PlaceID, p.Name, p.Lat, p.Lng, b2i(p.HasGeo))
			if err != nil {
				return err
			}
			n, _ := res.RowsAffected()
			found += int(n)
		}
		if _, err := tx.ExecContext(ctx, "UPDATE tasks SET listed = 1 WHERE id = ?", t.ID); err != nil {
			return err
		}
		if err := insertTasks(ctx, tx, t.ExtractionID, children); err != nil {
			return err
		}
		return addCounters(ctx, tx, t, domain.Counters{Found: found, OutOfArea: outOfArea})
	})
}

// PendingPlaces lista o que ainda falta visitar em uma tarefa.
func (s *Store) PendingPlaces(ctx context.Context, taskID int64) ([]domain.PlaceRef, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT id, url, place_id, name, lat, lng, has_geo FROM task_places
		WHERE task_id = ? AND status = 'pendente' ORDER BY id`, taskID)
	return collect(rows, err, func(r *sql.Rows) (domain.PlaceRef, error) {
		var p domain.PlaceRef
		return p, r.Scan(&p.ID, &p.URL, &p.PlaceID, &p.Name, &p.Lat, &p.Lng, &p.HasGeo)
	})
}

// IsKnownPlace informa se o anúncio já pertence a um lead gravado.
func (s *Store) IsKnownPlace(ctx context.Context, placeID string) (bool, error) {
	_, ok, err := knownPlace(ctx, s.r, placeID)
	return ok, err
}

// Outcome descreve o que aconteceu com uma empresa processada.
type Outcome struct {
	LeadID   int64
	New      bool
	Approved bool
	Reason   string
}

// RecordPlace grava uma empresa, sua origem, o resultado dos critérios e o
// progresso da tarefa em uma única transação. biz nil indica um anúncio já
// conhecido, que não precisou ser visitado de novo.
func (s *Store) RecordPlace(ctx context.Context, t domain.Task, ref domain.PlaceRef, biz *domain.Business, cfg domain.ExtractionConfig) (Outcome, error) {
	var out Outcome
	err := s.tx(ctx, func(tx *sql.Tx) error {
		region := domain.Region{Name: t.RegionName}
		if t.RegionIndex < len(cfg.Regions) {
			region = cfg.Regions[t.RegionIndex]
		}
		var lead domain.Lead
		if biz == nil {
			id, ok, err := knownPlace(ctx, tx, ref.PlaceID)
			if err != nil {
				return err
			}
			if !ok {
				return domain.ErrNotFound
			}
			if lead, err = getLead(ctx, tx, id); err != nil {
				return err
			}
		} else {
			lead = domain.Lead{
				Name: biz.Name, Phone: biz.Phone, Address: biz.Address, Website: biz.Website, Instagram: biz.Instagram,
				Category: biz.Category, PlaceID: biz.PlaceID, MapsURL: biz.MapsURL, Lat: biz.Lat, Lng: biz.Lng, HasGeo: biz.HasGeo,
				Niche: t.Niche, Region: t.RegionName, Followers: -1,
			}
			normalize(&lead) // a cidade do endereço vale mais que a da região
			if lead.City == "" {
				lead.City, lead.State = region.City, region.State
			}
			lead.Approved, lead.DiscardReason = judge(lead, cfg)
			var err error
			if lead, out.New, err = upsert(ctx, tx, lead); err != nil {
				return err
			}
		}
		// O critério vale para o registro final, já com dados de outras coletas.
		out.LeadID = lead.ID
		out.Approved, out.Reason = judge(lead, cfg)
		if out.Approved && !lead.Approved {
			if _, err := tx.ExecContext(ctx, "UPDATE leads SET approved=1, discard_reason='' WHERE id=?", lead.ID); err != nil {
				return err
			}
		}

		var seen bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM lead_sources WHERE lead_id=? AND extraction_id=?)", lead.ID, t.ExtractionID).Scan(&seen); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO lead_sources(lead_id, extraction_id, niche, region, approved, reason, found_at)
			VALUES (?,?,?,?,?,?,?)`, lead.ID, t.ExtractionID, t.Niche, t.RegionName, b2i(out.Approved), out.Reason, domain.NowMs()); err != nil {
			return err
		}

		d := domain.Counters{Processed: 1, NewLeads: b2i(out.New), Duplicates: b2i(!out.New)}
		if !seen {
			d.Approved, d.Discarded = b2i(out.Approved), b2i(!out.Approved)
		}
		if _, err := tx.ExecContext(ctx, "UPDATE task_places SET status='concluida' WHERE id=?", ref.ID); err != nil {
			return err
		}
		return addCounters(ctx, tx, t, d)
	})
	return out, err
}

func judge(l domain.Lead, cfg domain.ExtractionConfig) (bool, string) {
	text := " " + textnorm.Fold(l.Name+" "+l.Category) + " "
	for _, w := range cfg.ExcludeKeywords {
		if f := textnorm.Fold(w); f != "" && strings.Contains(text, " "+f+" ") {
			return false, "Contém a palavra excluída “" + strings.TrimSpace(w) + "”"
		}
	}
	return cfg.Criteria.Check(l, textnorm.ParseAddress(l.Address).Complete())
}

// SkipOutOfArea encerra um estabelecimento cuja posição, só conhecida ao abrir
// a página, está fora da região.
func (s *Store) SkipOutOfArea(ctx context.Context, t domain.Task, placeRowID int64) error {
	return s.closePlace(ctx, t, placeRowID, "fora", "", domain.Counters{Found: -1, OutOfArea: 1})
}

// FailPlace encerra um estabelecimento que não pôde ser lido.
func (s *Store) FailPlace(ctx context.Context, t domain.Task, placeRowID int64, cause error) error {
	return s.closePlace(ctx, t, placeRowID, domain.StatusFailed, cause.Error(), domain.Counters{Processed: 1, Errors: 1})
}

func (s *Store) closePlace(ctx context.Context, t domain.Task, rowID int64, status, msg string, d domain.Counters) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE task_places SET status=?, error=? WHERE id=?", status, msg, rowID); err != nil {
			return err
		}
		return addCounters(ctx, tx, t, d)
	})
}

// FinishTask encerra uma tarefa.
func (s *Store) FinishTask(ctx context.Context, taskID int64, status, msg string) error {
	_, err := s.w.ExecContext(ctx, "UPDATE tasks SET status=?, error=?, finished_at=? WHERE id=?", status, msg, domain.NowMs(), taskID)
	return err
}

// NoteAttempt registra uma tentativa sem sucesso.
func (s *Store) NoteAttempt(ctx context.Context, taskID int64, msg string) error {
	_, err := s.w.ExecContext(ctx, "UPDATE tasks SET attempts = attempts + 1, error = ? WHERE id = ?", msg, taskID)
	return err
}

// ReleaseTask devolve uma tarefa interrompida para a fila.
func (s *Store) ReleaseTask(ctx context.Context, taskID int64) error {
	_, err := s.w.ExecContext(ctx, "UPDATE tasks SET status='pendente' WHERE id=? AND status='executando'", taskID)
	return err
}

// SetExtractionStatus muda a situação de uma extração.
func (s *Store) SetExtractionStatus(ctx context.Context, id int64, status, reason string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		now := domain.NowMs()
		started, finished := 0, int64(0)
		switch status {
		case domain.StatusRunning:
			started = 1
		case domain.StatusDone, domain.StatusCancelled, domain.StatusFailed:
			finished = now
		}
		if status == domain.StatusCancelled {
			if _, err := tx.ExecContext(ctx, "UPDATE tasks SET status='cancelada', finished_at=? WHERE extraction_id=? AND status IN ('pendente','executando')", now, id); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `UPDATE extractions SET status=?, reason=?, finished_at=?,
			started_at = CASE WHEN ? = 1 AND started_at = 0 THEN ? ELSE started_at END WHERE id=?`,
			status, reason, finished, started, now, id)
		return err
	})
}

// AddElapsed acumula tempo de execução.
func (s *Store) AddElapsed(ctx context.Context, id, ms int64) error {
	_, err := s.w.ExecContext(ctx, "UPDATE extractions SET elapsed_ms = elapsed_ms + ? WHERE id = ?", ms, id)
	return err
}

// RetryFailed recoloca na fila as tarefas e os estabelecimentos com erro.
func (s *Store) RetryFailed(ctx context.Context, id int64) (int64, error) {
	var total int64
	err := s.tx(ctx, func(tx *sql.Tx) error {
		// Estabelecimentos que falharam voltam a contar como não processados.
		if _, err := tx.ExecContext(ctx, `UPDATE tasks SET status='pendente', attempts=0, error='', finished_at=0,
			processed = processed - (SELECT COUNT(*) FROM task_places p WHERE p.task_id = tasks.id AND p.status='erro'), errors = 0
			WHERE extraction_id=? AND (status='erro' OR id IN (SELECT task_id FROM task_places WHERE status='erro'))`, id); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, "UPDATE task_places SET status='pendente', error='' WHERE status='erro' AND task_id IN (SELECT id FROM tasks WHERE extraction_id=?)", id)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		if _, err := tx.ExecContext(ctx, "UPDATE extractions SET processed = processed - ?, errors = 0 WHERE id = ?", n, id); err != nil {
			return err
		}
		return tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM tasks WHERE extraction_id=? AND status='pendente'", id).Scan(&total)
	})
	return total, err
}

// DeleteExtraction remove a pesquisa do histórico; os leads permanecem.
func (s *Store) DeleteExtraction(ctx context.Context, id int64) error {
	_, err := s.w.ExecContext(ctx, "DELETE FROM extractions WHERE id = ?", id)
	return err
}

// Recover ajusta o que ficou em andamento quando o aplicativo foi encerrado e
// devolve as extrações que podem ser retomadas.
func (s *Store) Recover(ctx context.Context) ([]int64, error) {
	const reason = "Interrompida pelo fechamento do aplicativo"
	var ids []int64
	err := s.tx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT id FROM extractions WHERE status IN ('executando','pendente') ORDER BY id")
		if ids, err = collect(rows, err, scanOne[int64]); err != nil {
			return err
		}
		for _, q := range []string{
			"UPDATE tasks SET status='pendente' WHERE status='executando'",
			"UPDATE extractions SET status='pausada', reason='" + reason + "' WHERE status IN ('executando','pendente')",
			"UPDATE validations SET status='pausada', reason='" + reason + "' WHERE status IN ('executando','pendente')",
		} {
			if _, err := tx.ExecContext(ctx, q); err != nil {
				return err
			}
		}
		return nil
	})
	return ids, err
}

// AddLog registra uma ocorrência e mantém as 2.000 mais recentes por extração.
func (s *Store) AddLog(ctx context.Context, e domain.LogEntry) (domain.LogEntry, error) {
	e.At = domain.NowMs()
	res, err := s.w.ExecContext(ctx, "INSERT INTO logs(extraction_id, task_id, level, message, at) VALUES (?,?,?,?,?)",
		e.ExtractionID, e.TaskID, e.Level, e.Message, e.At)
	if err != nil {
		return e, err
	}
	if e.ID, err = res.LastInsertId(); err != nil || e.ID%200 != 0 {
		return e, err
	}
	_, err = s.w.ExecContext(ctx, `DELETE FROM logs WHERE extraction_id = ?1 AND id <
		(SELECT id FROM logs WHERE extraction_id = ?1 ORDER BY id DESC LIMIT 1 OFFSET 1999)`, e.ExtractionID)
	return e, err
}

// Logs lista as ocorrências mais recentes; level vazio traz todas.
func (s *Store) Logs(ctx context.Context, extractionID int64, level string, limit int) ([]domain.LogEntry, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT id, extraction_id, task_id, level, message, at FROM logs
		WHERE extraction_id = ?1 AND (?2 = '' OR level = ?2) ORDER BY id DESC LIMIT ?3`, extractionID, level, limit)
	return collect(rows, err, func(r *sql.Rows) (domain.LogEntry, error) {
		var e domain.LogEntry
		return e, r.Scan(&e.ID, &e.ExtractionID, &e.TaskID, &e.Level, &e.Message, &e.At)
	})
}
