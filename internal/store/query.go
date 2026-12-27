package store

import (
	"context"
	"database/sql"
	"strings"

	"b2b-extractor/internal/domain"
	"b2b-extractor/internal/textnorm"
)

var sortColumns = map[string]string{
	"name": "l.name COLLATE NOCASE", "phone": "l.phone", "address": "l.address COLLATE NOCASE",
	"city": "l.city COLLATE NOCASE", "niche": "l.niche COLLATE NOCASE", "website": "l.website",
	"instagram": "l.instagram", "followers": "l.followers", "collectedAt": "l.collected_at", "status": "l.status",
}

// where traduz o filtro para SQL. Todos os valores vão como parâmetros.
func where(f domain.LeadFilter) (string, []any) {
	conds, args := []string{"1=1"}, []any{}
	add := func(cond string, a ...any) {
		conds = append(conds, cond)
		args = append(args, a...)
	}
	in := func(expr string, vals []string) {
		if len(vals) > 0 {
			add(expr+" IN ("+placeholders(len(vals))+")", anySlice(vals)...)
		}
	}
	tri := func(cond, v string) {
		switch v {
		case domain.Yes:
			add(cond)
		case domain.No:
			add("NOT (" + cond + ")")
		}
	}

	for _, word := range strings.Fields(textnorm.Fold(f.Search)) {
		add("instr(l.search_text, ?) > 0", word)
	}
	if len(f.IDs) > 0 {
		add("l.id IN ("+placeholders(len(f.IDs))+")", anySlice(f.IDs)...)
	}
	if f.ValidationID > 0 {
		sub := "l.id IN (SELECT lead_id FROM validation_items WHERE validation_id = ?"
		if f.InstaStatus != "" {
			add(sub+" AND status = ?)", f.ValidationID, f.InstaStatus)
		} else {
			add(sub+")", f.ValidationID)
		}
	} else if f.InstaStatus == "pendente" {
		add("l.insta_status = '' AND l.instagram <> ''")
	} else if f.InstaStatus != "" {
		add("l.insta_status = ?", f.InstaStatus)
	}
	if f.ExtractionID > 0 {
		// Dentro de uma extração, vale o resultado dos critérios dela.
		sub, a := "l.id IN (SELECT lead_id FROM lead_sources WHERE extraction_id = ?", []any{f.ExtractionID}
		switch f.Approval {
		case domain.Yes:
			sub += " AND approved = 1"
		case domain.No:
			sub += " AND approved = 0"
		}
		add(sub+")", a...)
	} else {
		tri("l.approved = 1", f.Approval)
	}
	if n := len(f.Niches); n > 0 {
		ph := placeholders(n)
		add("(l.niche IN ("+ph+") OR l.id IN (SELECT lead_id FROM lead_sources WHERE niche IN ("+ph+")))",
			append(anySlice(f.Niches), anySlice(f.Niches)...)...)
	}
	if n := len(f.Regions); n > 0 {
		ph := placeholders(n)
		add("(l.region IN ("+ph+") OR l.id IN (SELECT lead_id FROM lead_sources WHERE region IN ("+ph+")))",
			append(anySlice(f.Regions), anySlice(f.Regions)...)...)
	}
	in("l.city", f.Cities)
	in("l.status", f.Statuses)
	if len(f.Tags) > 0 {
		add("EXISTS (SELECT 1 FROM json_each(l.tags) WHERE value IN ("+placeholders(len(f.Tags))+"))", anySlice(f.Tags)...)
	}
	tri("l.phone <> ''", f.Phone)
	tri("l.website <> ''", f.Website)
	tri("l.instagram <> ''", f.Instagram)
	tri("l.addr_complete = 1", f.Address)
	if f.MinFollowers > 0 {
		add("l.followers >= ?", f.MinFollowers)
	}
	if f.MaxFollowers > 0 {
		add("l.followers BETWEEN 0 AND ?", f.MaxFollowers)
	}
	tri("l.id IN (SELECT lead_b FROM duplicate_pairs WHERE status = 'pendente')", f.Duplicates)
	return strings.Join(conds, " AND "), args
}

func orderBy(f domain.LeadFilter) string {
	col, ok := sortColumns[f.SortBy]
	if !ok {
		return "l.collected_at DESC, l.id DESC"
	}
	if f.SortDesc {
		return col + " DESC, l.id DESC"
	}
	// Em ordem crescente, células vazias vão para o fim da lista.
	if f.SortBy == "collectedAt" || f.SortBy == "followers" {
		return col + ", l.id"
	}
	return "(" + strings.TrimSuffix(col, " COLLATE NOCASE") + " = ''), " + col + ", l.id"
}

// ListLeads devolve uma página de leads filtrados e o total.
func (s *Store) ListLeads(ctx context.Context, f domain.LeadFilter) (domain.LeadPage, error) {
	if f.PageSize <= 0 || f.PageSize > 500 {
		f.PageSize = 50
	}
	cond, args := where(f)
	page := domain.LeadPage{Items: []domain.Lead{}}
	if err := s.r.QueryRowContext(ctx, "SELECT COUNT(*) FROM leads l WHERE "+cond, args...).Scan(&page.Total); err != nil {
		return page, err
	}
	last := max(0, (page.Total-1)/f.PageSize)
	page.Page = max(0, min(f.Page, last))
	rows, err := s.r.QueryContext(ctx, "SELECT "+leadCols+" FROM leads l WHERE "+cond+" ORDER BY "+orderBy(f)+" LIMIT ? OFFSET ?",
		append(args, f.PageSize, page.Page*f.PageSize)...)
	page.Items, err = collect(rows, err, scanLead)
	return page, err
}

// EachLead percorre todos os leads do filtro sem carregá-los na memória.
func (s *Store) EachLead(ctx context.Context, f domain.LeadFilter, fn func(domain.Lead) error) error {
	cond, args := where(f)
	rows, err := s.r.QueryContext(ctx, "SELECT "+leadCols+" FROM leads l WHERE "+cond+" ORDER BY "+orderBy(f), args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		l, err := scanLead(rows)
		if err != nil {
			return err
		}
		if err := fn(l); err != nil {
			return err
		}
	}
	return rows.Err()
}

// LeadIDs devolve os identificadores de todos os leads do filtro.
func (s *Store) LeadIDs(ctx context.Context, f domain.LeadFilter) ([]int64, error) {
	cond, args := where(f)
	rows, err := s.r.QueryContext(ctx, "SELECT l.id FROM leads l WHERE "+cond, args...)
	return collect(rows, err, scanOne[int64])
}

// Facets lista os valores existentes para os filtros.
func (s *Store) Facets(ctx context.Context) (domain.LeadFacets, error) {
	var f domain.LeadFacets
	for _, q := range []struct {
		dst *[]string
		sql string
	}{
		{&f.Niches, "SELECT niche FROM leads UNION SELECT niche FROM lead_sources"},
		{&f.Cities, "SELECT DISTINCT city FROM leads"},
		{&f.Regions, "SELECT region FROM leads UNION SELECT region FROM lead_sources"},
		{&f.Tags, "SELECT DISTINCT value FROM leads, json_each(leads.tags)"},
	} {
		rows, err := s.r.QueryContext(ctx, q.sql)
		vals, err := collect(rows, err, scanOne[string])
		if err != nil {
			return f, err
		}
		*q.dst = sortedNonEmpty(vals)
	}
	return f, nil
}

// Dashboard calcula os indicadores a partir dos dados gravados.
func (s *Store) Dashboard(ctx context.Context, days int) (domain.Dashboard, error) {
	var d domain.Dashboard
	err := s.r.QueryRowContext(ctx, `SELECT COALESCE(SUM(found),0), COALESCE(SUM(processed),0), COALESCE(SUM(duplicates),0),
		COALESCE(SUM(status='executando'),0), COALESCE(SUM(status='pendente'),0), COALESCE(SUM(status='pausada'),0)
		FROM extractions`).Scan(&d.Found, &d.Processed, &d.Duplicates, &d.Running, &d.Queued, &d.Paused)
	if err != nil {
		return d, err
	}
	err = s.r.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(approved),0), COALESCE(SUM(approved=0),0),
		COALESCE(SUM(phone<>''),0), COALESCE(SUM(website<>''),0), COALESCE(SUM(instagram<>''),0), COALESCE(SUM(addr_complete),0),
		COALESCE(SUM(approved=1 AND phone<>'' AND status IN ('novo','qualificado')),0) FROM leads`).
		Scan(&d.Leads, &d.Approved, &d.Discarded, &d.WithPhone, &d.WithWebsite, &d.WithInstagram, &d.WithAddress, &d.Potential)
	if err != nil {
		return d, err
	}
	if err := s.r.QueryRowContext(ctx, "SELECT COUNT(*) FROM duplicate_pairs WHERE status='pendente'").Scan(&d.PendingReview); err != nil {
		return d, err
	}
	named := func(r *sql.Rows) (domain.NamedCount, error) {
		var v domain.NamedCount
		return v, r.Scan(&v.Name, &v.Count)
	}
	for _, q := range []struct {
		dst *[]domain.NamedCount
		col string
	}{{&d.ByNiche, "niche"}, {&d.ByCity, "city"}, {&d.ByStatus, "status"}} {
		rows, err := s.r.QueryContext(ctx, "SELECT "+q.col+", COUNT(*) n FROM leads WHERE "+q.col+" <> '' GROUP BY 1 ORDER BY n DESC, 1 LIMIT 8")
		if *q.dst, err = collect(rows, err, named); err != nil {
			return d, err
		}
	}
	d.Evolution, err = s.evolution(ctx, days)
	return d, err
}
