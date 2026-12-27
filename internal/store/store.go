// Package store persiste extrações, tarefas, leads e preferências em SQLite.
//
// Cada empresa coletada é gravada em uma transação própria, junto com o
// progresso da tarefa. Assim, um desligamento inesperado perde no máximo a
// empresa que estava sendo lida, e a retomada continua da seguinte.
package store

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"strings"

	_ "modernc.org/sqlite" // driver SQLite em Go puro, sem CGO
)

// Store dá acesso ao banco local.
type Store struct {
	w *sql.DB // conexão única de escrita: serializa as gravações
	r *sql.DB // leituras concorrentes (WAL), sem travar a interface
}

var migrations = []string{`
CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE niches (
	id INTEGER PRIMARY KEY, name TEXT NOT NULL COLLATE NOCASE UNIQUE,
	keywords TEXT NOT NULL DEFAULT '[]', custom INTEGER NOT NULL DEFAULT 1);
CREATE TABLE niche_sets (
	id INTEGER PRIMARY KEY, name TEXT NOT NULL COLLATE NOCASE UNIQUE, niches TEXT NOT NULL);
CREATE TABLE extractions (
	id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, status TEXT NOT NULL,
	reason TEXT NOT NULL DEFAULT '', config TEXT NOT NULL,
	found INTEGER NOT NULL DEFAULT 0, processed INTEGER NOT NULL DEFAULT 0,
	new_leads INTEGER NOT NULL DEFAULT 0, approved INTEGER NOT NULL DEFAULT 0,
	discarded INTEGER NOT NULL DEFAULT 0, duplicates INTEGER NOT NULL DEFAULT 0,
	out_of_area INTEGER NOT NULL DEFAULT 0, errors INTEGER NOT NULL DEFAULT 0,
	elapsed_ms INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL,
	started_at INTEGER NOT NULL DEFAULT 0, finished_at INTEGER NOT NULL DEFAULT 0);
CREATE TABLE tasks (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	extraction_id INTEGER NOT NULL REFERENCES extractions(id) ON DELETE CASCADE,
	niche TEXT NOT NULL, term TEXT NOT NULL, region_index INTEGER NOT NULL,
	region_name TEXT NOT NULL, lat REAL NOT NULL, lng REAL NOT NULL, cell_km REAL NOT NULL,
	depth INTEGER NOT NULL DEFAULT 0, status TEXT NOT NULL DEFAULT 'pendente',
	attempts INTEGER NOT NULL DEFAULT 0, listed INTEGER NOT NULL DEFAULT 0,
	error TEXT NOT NULL DEFAULT '',
	found INTEGER NOT NULL DEFAULT 0, processed INTEGER NOT NULL DEFAULT 0,
	new_leads INTEGER NOT NULL DEFAULT 0, approved INTEGER NOT NULL DEFAULT 0,
	discarded INTEGER NOT NULL DEFAULT 0, duplicates INTEGER NOT NULL DEFAULT 0,
	out_of_area INTEGER NOT NULL DEFAULT 0, errors INTEGER NOT NULL DEFAULT 0,
	started_at INTEGER NOT NULL DEFAULT 0, finished_at INTEGER NOT NULL DEFAULT 0);
CREATE INDEX idx_tasks_extraction ON tasks(extraction_id, status);
CREATE TABLE task_places (
	id INTEGER PRIMARY KEY, task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
	url TEXT NOT NULL, place_id TEXT NOT NULL, name TEXT NOT NULL,
	lat REAL NOT NULL, lng REAL NOT NULL, has_geo INTEGER NOT NULL,
	status TEXT NOT NULL DEFAULT 'pendente', error TEXT NOT NULL DEFAULT '',
	UNIQUE(task_id, url));
CREATE TABLE leads (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL, phone TEXT NOT NULL, address TEXT NOT NULL, city TEXT NOT NULL,
	state TEXT NOT NULL, region TEXT NOT NULL, niche TEXT NOT NULL, category TEXT NOT NULL,
	website TEXT NOT NULL, instagram TEXT NOT NULL, followers INTEGER NOT NULL DEFAULT -1,
	insta_status TEXT NOT NULL DEFAULT '', insta_checked INTEGER NOT NULL DEFAULT 0,
	place_id TEXT NOT NULL, maps_url TEXT NOT NULL, lat REAL NOT NULL, lng REAL NOT NULL,
	has_geo INTEGER NOT NULL, status TEXT NOT NULL DEFAULT 'novo', notes TEXT NOT NULL DEFAULT '',
	tags TEXT NOT NULL DEFAULT '[]', approved INTEGER NOT NULL DEFAULT 1,
	discard_reason TEXT NOT NULL DEFAULT '', collected_at INTEGER NOT NULL, updated_at INTEGER NOT NULL,
	phone_key TEXT NOT NULL, domain_key TEXT NOT NULL, insta_key TEXT NOT NULL,
	name_key TEXT NOT NULL, addr_key TEXT NOT NULL, addr_complete INTEGER NOT NULL,
	search_text TEXT NOT NULL);
CREATE UNIQUE INDEX idx_leads_place ON leads(place_id) WHERE place_id <> '';
CREATE INDEX idx_leads_phone ON leads(phone_key) WHERE phone_key <> '';
CREATE INDEX idx_leads_domain ON leads(domain_key) WHERE domain_key <> '';
CREATE INDEX idx_leads_insta ON leads(insta_key) WHERE insta_key <> '';
CREATE INDEX idx_leads_name ON leads(name_key);
CREATE INDEX idx_leads_addr ON leads(addr_key) WHERE addr_key <> '';
CREATE INDEX idx_leads_collected ON leads(collected_at);
-- Um lead fundido responde por todos os anúncios que o originaram.
CREATE TABLE place_aliases (
	place_id TEXT PRIMARY KEY, lead_id INTEGER NOT NULL REFERENCES leads(id) ON DELETE CASCADE) WITHOUT ROWID;
CREATE INDEX idx_aliases_lead ON place_aliases(lead_id);
CREATE TABLE lead_sources (
	lead_id INTEGER NOT NULL REFERENCES leads(id) ON DELETE CASCADE,
	extraction_id INTEGER NOT NULL REFERENCES extractions(id) ON DELETE CASCADE,
	niche TEXT NOT NULL, region TEXT NOT NULL, approved INTEGER NOT NULL,
	reason TEXT NOT NULL DEFAULT '', found_at INTEGER NOT NULL,
	PRIMARY KEY (lead_id, extraction_id, niche)) WITHOUT ROWID;
CREATE INDEX idx_sources_extraction ON lead_sources(extraction_id, lead_id);
CREATE TABLE duplicate_pairs (
	id INTEGER PRIMARY KEY, lead_a INTEGER NOT NULL REFERENCES leads(id) ON DELETE CASCADE,
	lead_b INTEGER NOT NULL REFERENCES leads(id) ON DELETE CASCADE,
	reason TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'pendente', created_at INTEGER NOT NULL,
	UNIQUE(lead_a, lead_b));
CREATE INDEX idx_pairs_b ON duplicate_pairs(lead_b);
CREATE TABLE validations (
	id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, status TEXT NOT NULL,
	reason TEXT NOT NULL DEFAULT '', min_followers INTEGER NOT NULL,
	created_at INTEGER NOT NULL, finished_at INTEGER NOT NULL DEFAULT 0);
CREATE TABLE validation_items (
	validation_id INTEGER NOT NULL REFERENCES validations(id) ON DELETE CASCADE,
	lead_id INTEGER NOT NULL REFERENCES leads(id) ON DELETE CASCADE,
	status TEXT NOT NULL DEFAULT '', followers INTEGER NOT NULL DEFAULT -1,
	message TEXT NOT NULL DEFAULT '', PRIMARY KEY (validation_id, lead_id)) WITHOUT ROWID;
CREATE TABLE logs (
	id INTEGER PRIMARY KEY, extraction_id INTEGER NOT NULL REFERENCES extractions(id) ON DELETE CASCADE,
	task_id INTEGER NOT NULL, level TEXT NOT NULL, message TEXT NOT NULL, at INTEGER NOT NULL);
CREATE INDEX idx_logs_extraction ON logs(extraction_id, id);
CREATE TABLE exports (
	id INTEGER PRIMARY KEY, path TEXT NOT NULL, format TEXT NOT NULL,
	rows INTEGER NOT NULL, created_at INTEGER NOT NULL);
`}

// Open abre (ou cria) o banco e aplica as migrações pendentes.
func Open(path string) (*Store, error) {
	dsn := "file:" + (&url.URL{Path: path}).EscapedPath() + "?" + strings.Join([]string{
		"_pragma=journal_mode(WAL)", "_pragma=synchronous(FULL)", "_pragma=foreign_keys(1)",
		"_pragma=busy_timeout(10000)", "_txlock=immediate",
	}, "&")
	w, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	w.SetMaxOpenConns(1)
	r, err := sql.Open("sqlite", dsn+"&_pragma=query_only(1)")
	if err != nil {
		w.Close()
		return nil, err
	}
	r.SetMaxOpenConns(4)
	s := &Store{w: w, r: r}
	if err := s.migrate(); err != nil {
		s.Close()
		return nil, fmt.Errorf("abrir banco de dados %s: %w", path, err)
	}
	return s, nil
}

// Close encerra as conexões; o SQLite consolida o WAL nesse momento.
func (s *Store) Close() error {
	s.r.Close()
	return s.w.Close()
}

func (s *Store) migrate() error {
	var version int
	if err := s.w.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version > len(migrations) {
		return fmt.Errorf("o banco foi criado por uma versão mais nova do aplicativo")
	}
	for i := version; i < len(migrations); i++ {
		err := s.tx(context.Background(), func(tx *sql.Tx) error {
			if _, err := tx.Exec(migrations[i]); err != nil {
				return err
			}
			_, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", i+1))
			return err
		})
		if err != nil {
			return fmt.Errorf("migração %d: %w", i+1, err)
		}
	}
	return nil
}

func (s *Store) tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// collect percorre as linhas de uma consulta. Sempre devolve uma fatia não
// nula, para que a interface receba [] em vez de null.
func collect[T any](rows *sql.Rows, err error, scan func(*sql.Rows) (T, error)) ([]T, error) {
	out := []T{}
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return out, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func scanOne[T any](rows *sql.Rows) (T, error) {
	var v T
	return v, rows.Scan(&v)
}

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

func anySlice[T any](in []T) []any {
	out := make([]any, len(in))
	for i, v := range in {
		out[i] = v
	}
	return out
}
