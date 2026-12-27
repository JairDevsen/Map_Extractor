package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"b2b-extractor/internal/dedupe"
	"b2b-extractor/internal/domain"
	"b2b-extractor/internal/textnorm"
)

const leadCols = `l.id, l.name, l.phone, l.address, l.city, l.state, l.region, l.niche, l.category,
	l.website, l.instagram, l.followers, l.insta_status, l.insta_checked, l.place_id, l.maps_url,
	l.lat, l.lng, l.has_geo, l.status, l.notes, l.tags, l.approved, l.discard_reason,
	l.collected_at, l.updated_at`

func leadDest(l *domain.Lead, tags *string) []any {
	return []any{&l.ID, &l.Name, &l.Phone, &l.Address, &l.City, &l.State, &l.Region, &l.Niche,
		&l.Category, &l.Website, &l.Instagram, &l.Followers, &l.InstaStatus, &l.InstaChecked,
		&l.PlaceID, &l.MapsURL, &l.Lat, &l.Lng, &l.HasGeo, &l.Status, &l.Notes, tags,
		&l.Approved, &l.DiscardReason, &l.CollectedAt, &l.UpdatedAt}
}

func scanLead(rows *sql.Rows) (domain.Lead, error) {
	var l domain.Lead
	var tags string
	if err := rows.Scan(leadDest(&l, &tags)...); err != nil {
		return l, err
	}
	return l, json.Unmarshal([]byte(tags), &l.Tags)
}

type querier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func getLead(ctx context.Context, q querier, id int64) (domain.Lead, error) {
	rows, err := q.QueryContext(ctx, "SELECT "+leadCols+" FROM leads l WHERE l.id = ?", id)
	found, err := collect(rows, err, scanLead)
	if err != nil {
		return domain.Lead{}, err
	}
	if len(found) == 0 {
		return domain.Lead{}, domain.ErrNotFound
	}
	return found[0], nil
}

// normalize padroniza os campos de um lead antes de gravar.
func normalize(l *domain.Lead) {
	for _, p := range []*string{&l.Name, &l.Phone, &l.Address, &l.City, &l.State, &l.Website, &l.Category} {
		*p = strings.Join(strings.Fields(*p), " ")
	}
	l.Phone = textnorm.FormatPhone(l.Phone)
	// O link do Instagram informado como website é um Instagram, não um site.
	if textnorm.IsInstagram(l.Website) {
		if l.Instagram == "" {
			l.Instagram = l.Website
		}
		l.Website = ""
	}
	l.Instagram = textnorm.InstagramURL(l.Instagram)
	if a := textnorm.ParseAddress(l.Address); a.City != "" {
		if l.City == "" {
			l.City = a.City
		}
		if l.State == "" {
			l.State = a.State
		}
	}
	if l.Status == "" {
		l.Status = domain.LeadNew
	}
	if l.Tags == nil {
		l.Tags = []string{}
	}
}

func searchText(l domain.Lead) string {
	return textnorm.Fold(strings.Join([]string{l.Name, l.Address, l.City, l.State, l.Niche, l.Category,
		textnorm.Domain(l.Website), textnorm.Instagram(l.Instagram), strings.Join(l.Tags, " ")}, " ")) +
		" " + textnorm.Digits(l.Phone)
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// writeLead insere (ID 0) ou atualiza um lead com todas as chaves derivadas.
func writeLead(ctx context.Context, tx *sql.Tx, l *domain.Lead) error {
	normalize(l)
	now := domain.NowMs()
	if l.CollectedAt == 0 {
		l.CollectedAt = now
	}
	l.UpdatedAt = now
	tags, err := json.Marshal(l.Tags)
	if err != nil {
		return err
	}
	k := dedupe.KeysOf(*l)
	cols := []string{"name", "phone", "address", "city", "state", "region", "niche", "category", "website",
		"instagram", "followers", "insta_status", "insta_checked", "place_id", "maps_url", "lat", "lng",
		"has_geo", "status", "notes", "tags", "approved", "discard_reason", "collected_at", "updated_at",
		"phone_key", "domain_key", "insta_key", "name_key", "addr_key", "addr_complete", "search_text"}
	args := []any{l.Name, l.Phone, l.Address, l.City, l.State, l.Region, l.Niche, l.Category, l.Website,
		l.Instagram, l.Followers, l.InstaStatus, l.InstaChecked, l.PlaceID, l.MapsURL, l.Lat, l.Lng,
		b2i(l.HasGeo), l.Status, l.Notes, string(tags), b2i(l.Approved), l.DiscardReason, l.CollectedAt, l.UpdatedAt,
		k.Phone, k.Domain, k.Instagram, k.Name, k.Address,
		b2i(textnorm.ParseAddress(l.Address).Complete()), searchText(*l)}
	if l.ID == 0 {
		res, err := tx.ExecContext(ctx, "INSERT INTO leads ("+strings.Join(cols, ",")+") VALUES ("+placeholders(len(cols))+")", args...)
		if err != nil {
			return err
		}
		l.ID, err = res.LastInsertId()
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE leads SET "+strings.Join(cols, "=?,")+"=? WHERE id=?", append(args, l.ID)...)
	return err
}

// fillBlanks completa campos vazios de dst com os de src. Nunca sobrescreve:
// dst pode conter correções feitas pelo usuário.
func fillBlanks(dst *domain.Lead, src domain.Lead) {
	set := func(d *string, s string) {
		if *d == "" {
			*d = s
		}
	}
	set(&dst.Phone, src.Phone)
	set(&dst.Address, src.Address)
	set(&dst.City, src.City)
	set(&dst.State, src.State)
	set(&dst.Region, src.Region)
	set(&dst.Niche, src.Niche)
	set(&dst.Category, src.Category)
	set(&dst.Website, src.Website)
	set(&dst.MapsURL, src.MapsURL)
	if dst.Instagram == "" {
		dst.Instagram, dst.Followers = src.Instagram, src.Followers
		dst.InstaStatus, dst.InstaChecked = src.InstaStatus, src.InstaChecked
	}
	set(&dst.PlaceID, src.PlaceID)
	if !dst.HasGeo && src.HasGeo {
		dst.Lat, dst.Lng, dst.HasGeo = src.Lat, src.Lng, true
	}
}

// upsert procura a empresa entre as já gravadas. Devolve o lead final e se ele
// é novo. Pares ambíguos são gravados separadamente e enviados para revisão.
func upsert(ctx context.Context, tx *sql.Tx, l domain.Lead) (domain.Lead, bool, error) {
	normalize(&l)
	k := dedupe.KeysOf(l)
	if known, ok, err := knownPlace(ctx, tx, l.PlaceID); err != nil {
		return l, false, err
	} else if ok {
		cur, err := getLead(ctx, tx, known)
		if err != nil {
			return l, false, err
		}
		return mergeInto(ctx, tx, cur, l)
	}
	rows, err := tx.QueryContext(ctx, "SELECT "+leadCols+` FROM leads l WHERE
		(?1 <> '' AND l.place_id = ?1) OR (?2 <> '' AND l.phone_key = ?2) OR
		(?3 <> '' AND l.insta_key = ?3) OR (?4 <> '' AND l.domain_key = ?4) OR
		(?5 <> '' AND l.addr_key = ?5) OR (?6 <> '' AND l.name_key = ?6)
		ORDER BY l.id`, k.PlaceID, k.Phone, k.Instagram, k.Domain, k.Address, k.Name)
	candidates, err := collect(rows, err, scanLead)
	if err != nil {
		return l, false, err
	}
	type suspect struct {
		id     int64
		reason string
	}
	var suspects []suspect
	for _, c := range candidates {
		switch verdict, reason := dedupe.Compare(dedupe.KeysOf(c), k); verdict {
		case dedupe.Same:
			return mergeInto(ctx, tx, c, l)
		case dedupe.Suspect:
			suspects = append(suspects, suspect{c.ID, reason})
		}
	}
	if err := writeLead(ctx, tx, &l); err != nil {
		return l, false, err
	}
	if err := alias(ctx, tx, l.PlaceID, l.ID); err != nil {
		return l, false, err
	}
	for _, s := range suspects {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO duplicate_pairs(lead_a, lead_b, reason, created_at)
			VALUES (?,?,?,?)`, s.id, l.ID, s.reason, domain.NowMs()); err != nil {
			return l, false, err
		}
	}
	return l, true, nil
}

func mergeInto(ctx context.Context, tx *sql.Tx, cur, in domain.Lead) (domain.Lead, bool, error) {
	fillBlanks(&cur, in)
	if cur.Approved = cur.Approved || in.Approved; cur.Approved {
		cur.DiscardReason = ""
	}
	if err := writeLead(ctx, tx, &cur); err != nil {
		return cur, false, err
	}
	return cur, false, alias(ctx, tx, in.PlaceID, cur.ID)
}

func alias(ctx context.Context, tx *sql.Tx, placeID string, leadID int64) error {
	if placeID == "" {
		return nil
	}
	_, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO place_aliases(place_id, lead_id) VALUES (?,?)", placeID, leadID)
	return err
}

// knownPlace localiza o lead que já responde por um anúncio do Google Maps.
func knownPlace(ctx context.Context, q querier, placeID string) (int64, bool, error) {
	if placeID == "" {
		return 0, false, nil
	}
	rows, err := q.QueryContext(ctx, "SELECT lead_id FROM place_aliases WHERE place_id = ?", placeID)
	ids, err := collect(rows, err, scanOne[int64])
	if err != nil || len(ids) == 0 {
		return 0, false, err
	}
	return ids[0], true, nil
}

// GetLead devolve um lead com as pesquisas em que apareceu.
func (s *Store) GetLead(ctx context.Context, id int64) (domain.LeadDetail, error) {
	l, err := getLead(ctx, s.r, id)
	if err != nil {
		return domain.LeadDetail{}, err
	}
	rows, err := s.r.QueryContext(ctx, `SELECT s.extraction_id, e.name, s.niche, s.region, s.approved, s.reason, s.found_at
		FROM lead_sources s JOIN extractions e ON e.id = s.extraction_id WHERE s.lead_id = ? ORDER BY s.found_at DESC`, id)
	src, err := collect(rows, err, func(r *sql.Rows) (domain.LeadSource, error) {
		var v domain.LeadSource
		return v, r.Scan(&v.ExtractionID, &v.ExtractionName, &v.Niche, &v.Region, &v.Approved, &v.Reason, &v.FoundAt)
	})
	return domain.LeadDetail{Lead: l, Sources: src}, err
}

// UpdateLead grava as edições do usuário. Campos de origem são preservados.
func (s *Store) UpdateLead(ctx context.Context, in domain.Lead) (domain.Lead, error) {
	if strings.TrimSpace(in.Name) == "" {
		return in, errors.New("o nome da empresa é obrigatório")
	}
	if !slices.Contains(domain.LeadStatuses, in.Status) {
		return in, errors.New("status de lead desconhecido")
	}
	if in.Instagram != "" && textnorm.Instagram(in.Instagram) == "" {
		return in, errors.New("informe um perfil válido do Instagram, como @empresa")
	}
	var out domain.Lead
	err := s.tx(ctx, func(tx *sql.Tx) error {
		cur, err := getLead(ctx, tx, in.ID)
		if err != nil {
			return err
		}
		if textnorm.Instagram(in.Instagram) != textnorm.Instagram(cur.Instagram) {
			cur.Followers, cur.InstaStatus, cur.InstaChecked = -1, "", 0
		}
		cur.Name, cur.Phone, cur.Address, cur.City, cur.State = in.Name, in.Phone, in.Address, in.City, in.State
		cur.Niche, cur.Website, cur.Instagram = in.Niche, in.Website, in.Instagram
		cur.Status, cur.Notes, cur.Tags = in.Status, in.Notes, cleanTags(in.Tags)
		out = cur
		return writeLead(ctx, tx, &out)
	})
	return out, err
}

func cleanTags(in []string) []string {
	out := []string{}
	for _, t := range in {
		t = strings.TrimSpace(t)
		if t != "" && !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, t) }) {
			out = append(out, t)
		}
	}
	return out
}

// SetLeadStatus altera a etapa de vários leads.
func (s *Store) SetLeadStatus(ctx context.Context, ids []int64, status string) error {
	if !slices.Contains(domain.LeadStatuses, status) {
		return errors.New("status de lead desconhecido")
	}
	return s.eachChunk(ctx, ids, func(tx *sql.Tx, chunk []any) error {
		_, err := tx.ExecContext(ctx, "UPDATE leads SET status=?, updated_at=? WHERE id IN ("+placeholders(len(chunk))+")",
			append([]any{status, domain.NowMs()}, chunk...)...)
		return err
	})
}

// AddTag acrescenta uma etiqueta a vários leads.
func (s *Store) AddTag(ctx context.Context, ids []int64, tag string) error {
	if strings.TrimSpace(tag) == "" {
		return errors.New("informe a etiqueta")
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		for _, id := range ids {
			l, err := getLead(ctx, tx, id)
			if errors.Is(err, domain.ErrNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			l.Tags = cleanTags(append(l.Tags, tag))
			if err := writeLead(ctx, tx, &l); err != nil {
				return err
			}
		}
		return nil
	})
}

// DeleteLeads remove leads definitivamente.
func (s *Store) DeleteLeads(ctx context.Context, ids []int64) error {
	return s.eachChunk(ctx, ids, func(tx *sql.Tx, chunk []any) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM leads WHERE id IN ("+placeholders(len(chunk))+")", chunk...)
		return err
	})
}

// DeleteAllLeads apaga todos os dados de empresas e compacta o arquivo, para
// que o conteúdo não permaneça recuperável no banco.
func (s *Store) DeleteAllLeads(ctx context.Context) error {
	if err := s.tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM leads; DELETE FROM task_places;")
		return err
	}); err != nil {
		return err
	}
	if _, err := s.w.ExecContext(ctx, "VACUUM"); err != nil {
		return err
	}
	_, err := s.w.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)")
	return err
}

func (s *Store) eachChunk(ctx context.Context, ids []int64, fn func(*sql.Tx, []any) error) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		for chunk := range slices.Chunk(ids, 500) {
			if err := fn(tx, anySlice(chunk)); err != nil {
				return err
			}
		}
		return nil
	})
}

// ImportLeads grava leads vindos de um CSV, aplicando a mesma deduplicação.
func (s *Store) ImportLeads(ctx context.Context, leads []domain.Lead) (added, merged int, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		for _, l := range leads {
			l.Approved = true
			_, isNew, err := upsert(ctx, tx, l)
			if err != nil {
				return err
			}
			if isNew {
				added++
			} else {
				merged++
			}
		}
		return nil
	})
	return
}

// DuplicatePairs lista os pares aguardando decisão.
func (s *Store) DuplicatePairs(ctx context.Context, limit int) ([]domain.DuplicatePair, error) {
	type row struct {
		p    domain.DuplicatePair
		a, b int64
	}
	rows, err := s.r.QueryContext(ctx, `SELECT id, lead_a, lead_b, reason, created_at FROM duplicate_pairs
		WHERE status = 'pendente' ORDER BY id DESC LIMIT ?`, limit)
	list, err := collect(rows, err, func(r *sql.Rows) (row, error) {
		var v row
		return v, r.Scan(&v.p.ID, &v.a, &v.b, &v.p.Reason, &v.p.CreatedAt)
	})
	out := make([]domain.DuplicatePair, 0, len(list))
	for _, v := range list {
		var errA, errB error
		v.p.A, errA = getLead(ctx, s.r, v.a)
		v.p.B, errB = getLead(ctx, s.r, v.b)
		if errA == nil && errB == nil {
			out = append(out, v.p)
		}
	}
	return out, err
}

// ResolveDuplicate conclui a revisão: funde os dois registros no mais antigo ou
// confirma que são empresas diferentes.
func (s *Store) ResolveDuplicate(ctx context.Context, pairID int64, merge bool) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		var a, b int64
		err := tx.QueryRowContext(ctx, "SELECT lead_a, lead_b FROM duplicate_pairs WHERE id = ? AND status = 'pendente'", pairID).Scan(&a, &b)
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New("este par já foi resolvido")
		}
		if err != nil {
			return err
		}
		if !merge {
			_, err := tx.ExecContext(ctx, "UPDATE duplicate_pairs SET status = 'diferentes' WHERE id = ?", pairID)
			return err
		}
		keep, err := getLead(ctx, tx, a)
		if err != nil {
			return err
		}
		drop, err := getLead(ctx, tx, b)
		if err != nil {
			return err
		}
		fillBlanks(&keep, drop)
		keep.Tags = cleanTags(append(keep.Tags, drop.Tags...))
		if drop.Notes != "" && drop.Notes != keep.Notes {
			keep.Notes = strings.TrimSpace(keep.Notes + "\n" + drop.Notes)
		}
		if keep.Status == domain.LeadNew {
			keep.Status = drop.Status
		}
		if keep.Approved = keep.Approved || drop.Approved; keep.Approved {
			keep.DiscardReason = ""
		}
		for _, q := range []string{
			"UPDATE OR IGNORE lead_sources SET lead_id = ?1 WHERE lead_id = ?2",
			"UPDATE OR IGNORE validation_items SET lead_id = ?1 WHERE lead_id = ?2",
			"UPDATE OR IGNORE duplicate_pairs SET lead_a = ?1 WHERE lead_a = ?2 AND lead_b <> ?1",
			"UPDATE OR IGNORE duplicate_pairs SET lead_b = ?1 WHERE lead_b = ?2 AND lead_a <> ?1",
			"UPDATE place_aliases SET lead_id = ?1 WHERE lead_id = ?2",
			"DELETE FROM leads WHERE id = ?2 AND ?1 <> ?2",
		} {
			if _, err := tx.ExecContext(ctx, q, a, b); err != nil {
				return err
			}
		}
		return writeLead(ctx, tx, &keep)
	})
}
