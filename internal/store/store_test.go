package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"b2b-extractor/internal/domain"
)

var ctx = context.Background()

func open(t *testing.T) (*Store, string) {
	t.Helper()
	// Espaços e acentos no caminho são comuns no Windows.
	path := filepath.Join(t.TempDir(), "João da Silva #1.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, path
}

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

var recife = domain.Region{Name: "Recife", City: "Recife", State: "PE", Lat: -8.05, Lng: -34.88, RadiusKm: 5}

func newExtraction(t *testing.T, s *Store, cfg domain.ExtractionConfig, terms ...string) (int64, []domain.Task) {
	t.Helper()
	cfg.Regions = []domain.Region{recife}
	var tasks []domain.Task
	for _, term := range terms {
		tasks = append(tasks, domain.Task{Niche: term, Term: term, RegionName: "Recife", Lat: recife.Lat, Lng: recife.Lng, CellKm: 5})
	}
	id := must[int64](t)(s.CreateExtraction(ctx, cfg, tasks))
	return id, must[[]domain.Task](t)(s.Tasks(ctx, id, "", 100, 0))
}

func place(t *testing.T, s *Store, task domain.Task, id string) domain.PlaceRef {
	t.Helper()
	ok(t, s.SaveListing(ctx, task, []domain.PlaceRef{{URL: "https://maps/" + id, PlaceID: id, Name: id, HasGeo: true}}, 0, nil))
	for _, p := range must[[]domain.PlaceRef](t)(s.PendingPlaces(ctx, task.ID)) {
		if p.PlaceID == id {
			return p
		}
	}
	t.Fatal("estabelecimento não listado")
	return domain.PlaceRef{}
}

func biz(id, name, phone, insta string) *domain.Business {
	return &domain.Business{Name: name, Phone: phone, Instagram: insta, PlaceID: id,
		Address: "R. da Aurora, " + phone + " - Boa Vista, Olinda - PE, 50050-000"}
}

func TestLeadWithoutInstagramIsKeptAndOnlyMarked(t *testing.T) {
	s, _ := open(t)
	cfg := domain.ExtractionConfig{Criteria: domain.Criteria{Instagram: domain.Yes}, ExcludeKeywords: []string{"Hospital"}}
	id, tasks := newExtraction(t, s, cfg, "Dentista")

	a := must[Outcome](t)(s.RecordPlace(ctx, tasks[0], place(t, s, tasks[0], "a"), biz("a", "Sorriso", "8132220001", ""), cfg))
	b := must[Outcome](t)(s.RecordPlace(ctx, tasks[0], place(t, s, tasks[0], "b"), biz("b", "Dente Bom", "8132220002", "@dentebom"), cfg))
	c := must[Outcome](t)(s.RecordPlace(ctx, tasks[0], place(t, s, tasks[0], "c"), biz("c", "Hospital Geral", "8132220003", "@hosp"), cfg))
	if a.Approved || a.Reason != "Sem Instagram" || !b.Approved || c.Approved {
		t.Errorf("critérios: %+v %+v %+v", a, b, c)
	}
	page := must[domain.LeadPage](t)(s.ListLeads(ctx, domain.LeadFilter{ExtractionID: id}))
	if page.Total != 3 {
		t.Fatalf("todos os registros deveriam existir, há %d", page.Total)
	}
	if page.Items[0].City != "Olinda" {
		t.Errorf("a cidade do endereço deveria prevalecer: %q", page.Items[0].City)
	}
	e := must[domain.Extraction](t)(s.Extraction(ctx, id))
	if e.Counters != (domain.Counters{Found: 3, Processed: 3, NewLeads: 3, Approved: 1, Discarded: 2}) {
		t.Errorf("contadores: %+v", e.Counters)
	}
}

func TestDeduplicationAcrossExtractions(t *testing.T) {
	s, _ := open(t)
	cfg := domain.ExtractionConfig{}
	_, t1 := newExtraction(t, s, cfg, "Dentista")
	first := must[Outcome](t)(s.RecordPlace(ctx, t1[0], place(t, s, t1[0], "a"), biz("a", "Sorriso", "8132220001", ""), cfg))

	e2, t2 := newExtraction(t, s, cfg, "Clínica")
	ref := place(t, s, t2[0], "a")
	if !must[bool](t)(s.IsKnownPlace(ctx, "a")) {
		t.Fatal("deveria ser conhecido")
	}
	again := must[Outcome](t)(s.RecordPlace(ctx, t2[0], ref, nil, cfg))
	// Mesmo endereço e telefone, outro anúncio, agora com Instagram.
	other := must[Outcome](t)(s.RecordPlace(ctx, t2[0], place(t, s, t2[0], "a2"), biz("a2", "Sorriso Ltda", "8132220001", "@sorriso"), cfg))
	if again.New || other.New || again.LeadID != first.LeadID || other.LeadID != first.LeadID {
		t.Errorf("deveria fundir: %+v %+v %+v", first, again, other)
	}
	d := must[domain.LeadDetail](t)(s.GetLead(ctx, first.LeadID))
	if d.Lead.Instagram != "https://www.instagram.com/sorriso/" || len(d.Sources) != 2 {
		t.Errorf("dados não completados: %+v", d)
	}
	if !must[bool](t)(s.IsKnownPlace(ctx, "a2")) {
		t.Error("o segundo anúncio deveria apontar para o lead fundido")
	}
	if c := must[domain.Extraction](t)(s.Extraction(ctx, e2)).Counters; c.Duplicates != 2 || c.Approved != 1 {
		t.Errorf("contadores: %+v", c)
	}
	for _, niche := range []string{"Dentista", "Clínica"} {
		if p := must[domain.LeadPage](t)(s.ListLeads(ctx, domain.LeadFilter{Niches: []string{niche}})); p.Total != 1 {
			t.Errorf("filtro por %s: %d", niche, p.Total)
		}
	}
}

func suspectPair(t *testing.T, s *Store) (domain.DuplicatePair, domain.Task) {
	t.Helper()
	cfg := domain.ExtractionConfig{}
	_, tasks := newExtraction(t, s, cfg, "Dentista")
	a, b := biz("a", "Sorriso", "8132220001", ""), biz("b", "Sorriso", "8132220001", "@sorriso")
	b.Address = "Av. Boa Viagem, 10 - Pina, Recife - PE"
	must[Outcome](t)(s.RecordPlace(ctx, tasks[0], place(t, s, tasks[0], "a"), a, cfg))
	must[Outcome](t)(s.RecordPlace(ctx, tasks[0], place(t, s, tasks[0], "b"), b, cfg))
	pairs := must[[]domain.DuplicatePair](t)(s.DuplicatePairs(ctx, 10))
	if len(pairs) != 1 {
		t.Fatalf("esperava um par em revisão, há %d", len(pairs))
	}
	return pairs[0], tasks[0]
}

func TestManualReviewMerge(t *testing.T) {
	s, _ := open(t)
	p, _ := suspectPair(t, s)
	p.B.Notes, p.B.Tags = "ligar à tarde", []string{"vip"}
	must[domain.Lead](t)(s.UpdateLead(ctx, p.B))
	ok(t, s.ResolveDuplicate(ctx, p.ID, true))
	page := must[domain.LeadPage](t)(s.ListLeads(ctx, domain.LeadFilter{}))
	if page.Total != 1 || page.Items[0].Notes != "ligar à tarde" || page.Items[0].Instagram == "" || len(page.Items[0].Tags) != 1 {
		t.Errorf("fusão incompleta: %+v", page)
	}
	if !must[bool](t)(s.IsKnownPlace(ctx, "b")) {
		t.Error("o anúncio fundido voltaria a ser coletado")
	}
	if s.ResolveDuplicate(ctx, p.ID, true) == nil {
		t.Error("resolver duas vezes deveria falhar")
	}
}

func TestManualReviewKeepBoth(t *testing.T) {
	s, _ := open(t)
	p, _ := suspectPair(t, s)
	ok(t, s.ResolveDuplicate(ctx, p.ID, false))
	if must[domain.LeadPage](t)(s.ListLeads(ctx, domain.LeadFilter{})).Total != 2 {
		t.Error("os dois registros deveriam permanecer")
	}
	if len(must[[]domain.DuplicatePair](t)(s.DuplicatePairs(ctx, 10))) != 0 {
		t.Error("o par não deveria voltar para revisão")
	}
}

func TestUserEditsSurviveNewCollection(t *testing.T) {
	s, _ := open(t)
	cfg := domain.ExtractionConfig{}
	_, tasks := newExtraction(t, s, cfg, "Dentista")
	r := must[Outcome](t)(s.RecordPlace(ctx, tasks[0], place(t, s, tasks[0], "a"), biz("a", "Sorriso", "8132220001", ""), cfg))
	l := must[domain.LeadDetail](t)(s.GetLead(ctx, r.LeadID)).Lead
	l.Phone, l.Status = "(81) 99999-0000", domain.LeadContacted
	must[domain.Lead](t)(s.UpdateLead(ctx, l))
	_, t2 := newExtraction(t, s, cfg, "Dentista")
	must[Outcome](t)(s.RecordPlace(ctx, t2[0], place(t, s, t2[0], "a"), biz("a", "Sorriso", "8132220001", ""), cfg))
	got := must[domain.LeadDetail](t)(s.GetLead(ctx, r.LeadID)).Lead
	if got.Phone != "(81) 99999-0000" || got.Status != domain.LeadContacted {
		t.Errorf("edição perdida: %+v", got)
	}
	l.Status = "inventado"
	if _, err := s.UpdateLead(ctx, l); err == nil {
		t.Error("status inválido aceito")
	}
}

func TestFilters(t *testing.T) {
	s, _ := open(t)
	leads := []domain.Lead{
		{Name: "Clínica São José", Phone: "8132220001", Address: "R. A, 1 - Centro, Recife - PE", Niche: "Clínica", Followers: 15000, Instagram: "@sj"},
		{Name: "Oficina 100%_boa", Website: "https://oficina.com.br", City: "Olinda", Niche: "Oficina", Followers: -1, Tags: []string{"quente"}},
		{Name: "Advocacia Lima", Phone: "8132220003", City: "Recife", Niche: "Advogado", Followers: 300, Instagram: "@lima"},
	}
	if added, merged, err := s.ImportLeads(ctx, leads); err != nil || added != 3 || merged != 0 {
		t.Fatal(added, merged, err)
	}
	if added, merged, err := s.ImportLeads(ctx, leads[:1]); err != nil || added != 0 || merged != 1 {
		t.Fatal("reimportar não pode duplicar", added, merged, err)
	}
	for name, c := range map[string]struct {
		f    domain.LeadFilter
		want int
	}{
		"sem filtro":              {domain.LeadFilter{}, 3},
		"busca sem acento":        {domain.LeadFilter{Search: "sao CLINICA"}, 1},
		"busca por telefone":      {domain.LeadFilter{Search: "32220003"}, 1},
		"caracteres curinga":      {domain.LeadFilter{Search: "100%_"}, 1},
		"aspas":                   {domain.LeadFilter{Search: `"' OR 1=1 --`}, 0},
		"com telefone":            {domain.LeadFilter{Phone: domain.Yes}, 2},
		"sem Instagram":           {domain.LeadFilter{Instagram: domain.No}, 1},
		"com website":             {domain.LeadFilter{Website: domain.Yes}, 1},
		"endereço completo":       {domain.LeadFilter{Address: domain.Yes}, 1},
		"cidade":                  {domain.LeadFilter{Cities: []string{"Recife"}}, 2},
		"etiqueta":                {domain.LeadFilter{Tags: []string{"quente"}}, 1},
		"mínimo de seguidores":    {domain.LeadFilter{MinFollowers: 10000}, 1},
		"máximo ignora incógnita": {domain.LeadFilter{MaxFollowers: 1000}, 1},
		"combinado":               {domain.LeadFilter{Phone: domain.Yes, Cities: []string{"Recife"}, Niches: []string{"Advogado"}}, 1},
	} {
		if p := must[domain.LeadPage](t)(s.ListLeads(ctx, c.f)); p.Total != c.want || len(p.Items) != c.want {
			t.Errorf("%s: obteve %d, esperava %d", name, p.Total, c.want)
		}
	}
	p := must[domain.LeadPage](t)(s.ListLeads(ctx, domain.LeadFilter{SortBy: "phone", PageSize: 2, Page: 9}))
	if p.Page != 1 || len(p.Items) != 1 || p.Items[0].Phone != "" {
		t.Errorf("paginação ou vazios no fim: %+v", p)
	}
	fc := must[domain.LeadFacets](t)(s.Facets(ctx))
	if len(fc.Cities) != 2 || len(fc.Niches) != 3 || len(fc.Tags) != 1 {
		t.Errorf("facetas: %+v", fc)
	}
	d := must[domain.Dashboard](t)(s.Dashboard(ctx, 30))
	if d.Leads != 3 || d.WithPhone != 2 || d.Potential != 2 || len(d.Evolution) != 30 || d.Evolution[29].Leads != 3 {
		t.Errorf("dashboard: %+v", d)
	}
}

func TestResumeAfterCrash(t *testing.T) {
	s, path := open(t)
	cfg := domain.ExtractionConfig{Name: "x"}
	id, _ := newExtraction(t, s, cfg, "Dentista", "Clínica")
	ok(t, s.SetExtractionStatus(ctx, id, domain.StatusRunning, ""))
	task := must[*domain.Task](t)(s.ClaimTask(ctx, id))
	ok(t, s.SaveListing(ctx, *task, []domain.PlaceRef{{URL: "u1", PlaceID: "1"}, {URL: "u2", PlaceID: "2"}, {URL: "u1", PlaceID: "1"}}, 4, nil))
	pend := must[[]domain.PlaceRef](t)(s.PendingPlaces(ctx, task.ID))
	must[Outcome](t)(s.RecordPlace(ctx, *task, pend[0], biz("1", "Um", "8132220001", ""), cfg))
	// Reabre sem encerrar a primeira conexão, como após uma queda.
	s2, err := Open(path)
	ok(t, err)
	defer s2.Close()
	ids := must[[]int64](t)(s2.Recover(ctx))
	if len(ids) != 1 || ids[0] != id {
		t.Fatalf("recuperáveis: %v", ids)
	}
	e := must[domain.Extraction](t)(s2.Extraction(ctx, id))
	if e.Status != domain.StatusPaused || e.Counters.Found != 2 || e.Counters.OutOfArea != 4 || e.Progress != 0.25 {
		t.Errorf("estado: %+v", e)
	}
	again := must[*domain.Task](t)(s2.ClaimTask(ctx, id))
	if again.ID != task.ID || !again.Listed {
		t.Error("deveria retomar a mesma tarefa sem listar de novo")
	}
	if left := must[[]domain.PlaceRef](t)(s2.PendingPlaces(ctx, again.ID)); len(left) != 1 || left[0].PlaceID != "2" {
		t.Errorf("restantes: %+v", left)
	}
}

func TestRetryFailedAndCancel(t *testing.T) {
	s, _ := open(t)
	id, tasks := newExtraction(t, s, domain.ExtractionConfig{}, "A", "B", "C")
	p := place(t, s, tasks[0], "a")
	ok(t, s.FailPlace(ctx, tasks[0], p.ID, errors.New("tempo esgotado")))
	ok(t, s.FinishTask(ctx, tasks[0].ID, domain.StatusDone, ""))
	ok(t, s.FinishTask(ctx, tasks[1].ID, domain.StatusFailed, "falhou"))
	if n := must[int64](t)(s.RetryFailed(ctx, id)); n != 3 {
		t.Errorf("tarefas na fila: %d", n)
	}
	if c := must[domain.Extraction](t)(s.Extraction(ctx, id)).Counters; c.Processed != 0 || c.Errors != 0 || c.Found != 1 {
		t.Errorf("contadores: %+v", c)
	}
	ok(t, s.SetExtractionStatus(ctx, id, domain.StatusCancelled, ""))
	if task := must[*domain.Task](t)(s.ClaimTask(ctx, id)); task != nil {
		t.Error("extração cancelada não deve entregar tarefas")
	}
}

func TestValidationPersistence(t *testing.T) {
	s, _ := open(t)
	_, _, err := s.ImportLeads(ctx, []domain.Lead{{Name: "A", Instagram: "@a1", Followers: -1}, {Name: "B", Followers: -1}, {Name: "C", Instagram: "@c1", Followers: -1}})
	ok(t, err)
	run := must[domain.ValidationRun](t)(s.CreateValidation(ctx, "v", 100, domain.LeadFilter{}))
	if run.Total != 2 {
		t.Fatalf("total %d", run.Total)
	}
	items := must[[]domain.ValidationItem](t)(s.ValidationItems(ctx, run.ID, true))
	items[0].Status, items[0].Followers = domain.InstaApproved, 500
	ok(t, s.SaveValidationItem(ctx, run.ID, items[0], 123))
	items[0].Status, items[0].Followers = domain.InstaUnavailable, -1
	ok(t, s.SaveValidationItem(ctx, run.ID, items[0], 456))
	f, at, err := s.KnownFollowers(ctx, items[0].LeadID)
	if err != nil || f != 500 || at != 123 {
		t.Errorf("a contagem anterior foi perdida: %d %d %v", f, at, err)
	}
	if n := len(must[[]domain.ValidationItem](t)(s.ValidationItems(ctx, run.ID, true))); n != 1 {
		t.Errorf("pendentes %d", n)
	}
	if _, err := s.CreateValidation(ctx, "v", 100, domain.LeadFilter{Search: "inexistente"}); err == nil {
		t.Error("validação vazia deveria falhar")
	}
	if n := len(must[[]domain.ValidationRun](t)(s.Validations(ctx))); n != 1 {
		t.Errorf("a validação vazia não deveria ser gravada: %d", n)
	}
}

func TestSettingsNichesAndSets(t *testing.T) {
	s, _ := open(t)
	set, err := s.LoadSettings(ctx)
	ok(t, err)
	set.Workers = 3
	ok(t, s.SaveSettings(ctx, set))
	if again, err := s.LoadSettings(ctx); err != nil || again.Workers != 3 || again.TileURL == "" {
		t.Errorf("%+v %v", again, err)
	}
	n := must[domain.Niche](t)(s.SaveNiche(ctx, domain.Niche{Name: " Pet shop ", Keywords: []string{"banho e tosa", "pet shop", ""}}))
	n2 := must[domain.Niche](t)(s.SaveNiche(ctx, domain.Niche{Name: "PET SHOP", Keywords: []string{"veterinário"}}))
	if n.ID != n2.ID || len(n.Keywords) != 1 {
		t.Errorf("%+v %+v", n, n2)
	}
	must[domain.NicheSet](t)(s.SaveNicheSet(ctx, domain.NicheSet{Name: "Saúde", Niches: []domain.Niche{n}}))
	if sets := must[[]domain.NicheSet](t)(s.NicheSets(ctx)); len(sets) != 1 || sets[0].Niches[0].Name != "Pet shop" {
		t.Errorf("%+v", sets)
	}
}

func TestDeleteAllLeads(t *testing.T) {
	s, _ := open(t)
	suspectPair(t, s)
	ok(t, s.DeleteAllLeads(ctx))
	for _, table := range []string{"leads", "lead_sources", "duplicate_pairs", "task_places", "place_aliases"} {
		var n int
		ok(t, s.r.QueryRow("SELECT COUNT(*) FROM "+table).Scan(&n))
		if n != 0 {
			t.Errorf("%s ainda tem %d registros", table, n)
		}
	}
}

func TestNewerDatabaseIsRefused(t *testing.T) {
	s, path := open(t)
	_, err := s.w.Exec("PRAGMA user_version = 99")
	ok(t, err)
	if other, err := Open(path); err == nil {
		other.Close()
		t.Error("abrir um banco mais novo deveria falhar")
	}
}

func TestLockIsExclusive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "uso.lock")
	first, err := Lock(path)
	ok(t, err)
	if _, err := Lock(path); !errors.Is(err, ErrLocked) {
		t.Errorf("segunda trava: %v", err)
	}
	first.Close()
	again, err := Lock(path)
	ok(t, err)
	again.Close()
}
