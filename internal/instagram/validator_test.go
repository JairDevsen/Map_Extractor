package instagram

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"b2b-extractor/internal/domain"
	"b2b-extractor/internal/scraper"
	"b2b-extractor/internal/store"
)

func TestParseFollowers(t *testing.T) {
	for in, want := range map[string]int{
		"12.5K Followers, 10 Following, 3 Posts": 12500,
		"3.541 seguidores, 12 seguindo":          3541,
		"1,234,567 Followers":                    1234567,
		"12,5 mil seguidores, 300 seguindo":      12500,
		"2 mi de seguidores":                     2000000,
		"1,2\u00a0milhões de seguidores":         1200000,
		"1M Followers":                           1000000,
		"1.1B followers":                         1100000000,
		"999 Seguidores":                         999,
		"0 Followers":                            0,
	} {
		if got, err := ParseFollowers(in); err != nil || got != want {
			t.Errorf("%q = %d (%v), esperava %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "Clínica odontológica em Recife", "seguidores"} {
		if _, err := ParseFollowers(in); err == nil {
			t.Errorf("%q deveria falhar", in)
		}
	}
}

type fakeReader struct {
	fn    func(url string) (string, error)
	calls *[]string
}

func (f fakeReader) Description(_ context.Context, url string) (string, error) {
	*f.calls = append(*f.calls, url)
	return f.fn(url)
}
func (f fakeReader) Close() {}

func setup(t *testing.T, n int, fn func(string) (string, error)) (*store.Store, *Validator, *[]string) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	var leads []domain.Lead
	for i := 0; i < n; i++ {
		leads = append(leads, domain.Lead{Name: fmt.Sprintf("E%d", i), Instagram: fmt.Sprintf("@perfil%d", i), Followers: -1})
	}
	if _, _, err := st.ImportLeads(context.Background(), leads); err != nil {
		t.Fatal(err)
	}
	calls := &[]string{}
	v := New(st, func(context.Context) (Reader, error) { return fakeReader{fn, calls}, nil }, func(domain.ValidationRun) {})
	return st, v, calls
}

func execute(t *testing.T, st *store.Store, v *Validator, minimum int, opts Options) domain.ValidationRun {
	t.Helper()
	r, err := st.CreateValidation(context.Background(), "v", minimum, domain.LeadFilter{})
	if err != nil {
		t.Fatal(err)
	}
	return resume(t, st, v, r.ID, opts)
}

func resume(t *testing.T, st *store.Store, v *Validator, id int64, opts Options) domain.ValidationRun {
	t.Helper()
	if err := v.Start(id, opts); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(5 * time.Second); v.Running() != 0; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("a validação não terminou")
		}
	}
	r, err := st.Validation(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestValidationAndReuse(t *testing.T) {
	st, v, calls := setup(t, 4, func(url string) (string, error) {
		switch {
		case strings.Contains(url, "perfil0"):
			return "12,5 mil seguidores", nil
		case strings.Contains(url, "perfil1"):
			return "300 seguidores", nil
		case strings.Contains(url, "perfil2"):
			return "", scraper.ErrNoProfile
		}
		return "", scraper.ErrLoginWall
	})
	r := execute(t, st, v, 10000, Options{Reuse: time.Hour})
	if r.Status != domain.StatusDone || r.Analyzed != 4 || r.Approved != 1 || r.Rejected != 1 || r.Unavailable != 2 {
		t.Errorf("%+v", r)
	}
	// Com outro limite, os perfis já contados não são visitados de novo.
	*calls = nil
	r = execute(t, st, v, 200, Options{Reuse: time.Hour})
	if r.Approved != 2 || len(*calls) != 2 {
		t.Errorf("%+v, %d visitas", r, len(*calls))
	}
	page, _ := st.ListLeads(context.Background(), domain.LeadFilter{ValidationID: r.ID, InstaStatus: domain.InstaApproved})
	if page.Total != 2 {
		t.Errorf("aprovados filtrados: %d", page.Total)
	}
}

func TestStopsWhenBlockedAndResumes(t *testing.T) {
	blocked := true
	st, v, calls := setup(t, 3, func(string) (string, error) {
		if blocked {
			return "", domain.ErrBlocked
		}
		return "50 seguidores", nil
	})
	r := execute(t, st, v, 10, Options{})
	if r.Status != domain.StatusPaused || r.Analyzed != 0 || len(*calls) != 1 {
		t.Errorf("%+v após %d visitas", r, len(*calls))
	}
	blocked = false
	if r = resume(t, st, v, r.ID, Options{}); r.Status != domain.StatusDone || r.Approved != 3 {
		t.Errorf("%+v", r)
	}
}

func TestStopsAfterRepeatedLoginWalls(t *testing.T) {
	st, v, calls := setup(t, 20, func(string) (string, error) { return "", scraper.ErrLoginWall })
	if r := execute(t, st, v, 10, Options{}); r.Status != domain.StatusPaused || len(*calls) != maxLoginWalls {
		t.Errorf("%+v após %d visitas", r, len(*calls))
	}
}

func TestPausesWithoutConnection(t *testing.T) {
	st, v, calls := setup(t, 3, func(string) (string, error) { return "", scraper.ErrConnection })
	r := execute(t, st, v, 10, Options{})
	if r.Status != domain.StatusPaused || r.Analyzed != 0 || r.Unavailable != 0 || len(*calls) != 1 {
		t.Errorf("%+v após %d visitas", r, len(*calls))
	}
}

func TestCancelIsImmediate(t *testing.T) {
	st, v, _ := setup(t, 3, func(string) (string, error) { return "1 seguidores", nil })
	r, err := st.CreateValidation(context.Background(), "v", 0, domain.LeadFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Start(r.ID, Options{Delay: time.Hour}); err != nil {
		t.Fatal(err)
	}
	if v.Start(r.ID, Options{}) == nil {
		t.Error("duas validações ao mesmo tempo")
	}
	time.Sleep(20 * time.Millisecond)
	begin := time.Now()
	v.Cancel()
	if time.Since(begin) > time.Second {
		t.Error("o cancelamento demorou")
	}
	if r, _ = st.Validation(context.Background(), r.ID); r.Status != domain.StatusCancelled {
		t.Errorf("%+v", r)
	}
}
