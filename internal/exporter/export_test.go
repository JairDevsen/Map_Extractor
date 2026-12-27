package exporter

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"b2b-extractor/internal/domain"

	"github.com/xuri/excelize/v2"
)

var sample = []domain.Lead{
	{Name: `Clínica "São José", Ltda`, Phone: "(81) 3222-1111", Address: "R. A, 1", City: "Recife", State: "PE",
		Niche: "Clínica", Followers: 12500, Approved: true, HasGeo: true, Lat: -8.05, Lng: -34.88, Status: domain.LeadNew},
	{Name: "=HYPERLINK(\"http://x\")", Phone: "+55 81 99999-0000", Followers: -1, DiscardReason: "Sem Instagram"},
}

func source(leads []domain.Lead) Source {
	return func(fn func(domain.Lead) error) error {
		for _, l := range leads {
			if err := fn(l); err != nil {
				return err
			}
		}
		return nil
	}
}

var legacy = []string{"name", "phone", "address", "website", "instagram", "city", "niche"}

func TestCSVKeepsLegacyLayout(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nova", "leads.csv")
	n, err := Write(path, Options{Format: "csv", Columns: legacy}, source(sample))
	if err != nil || n != 2 {
		t.Fatal(n, err)
	}
	raw, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(raw), "Name,Phone,Address,Website,Instagram,City,Niche\n") {
		t.Errorf("cabeçalho mudou: %.80s", raw)
	}
	recs, err := csv.NewReader(strings.NewReader(string(raw))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if recs[1][0] != sample[0].Name || recs[1][5] != "Recife, PE" {
		t.Errorf("%q", recs[1])
	}
	if recs[2][0][0] != '\'' || recs[2][1] != "+55 81 99999-0000" {
		t.Errorf("fórmula ou telefone: %q", recs[2])
	}
}

func TestCSVRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.csv")
	if _, err := Write(path, Options{Format: "csv", Columns: append(legacy, "followers"), Delimiter: ";", BOM: true}, source(sample)); err != nil {
		t.Fatal(err)
	}
	got, err := ReadCSV(path)
	if err != nil || len(got) != 2 {
		t.Fatal(got, err)
	}
	if got[0].Name != sample[0].Name || got[0].State != "PE" || got[0].Followers != 12500 || got[1].Followers != -1 || got[1].Name != sample[1].Name {
		t.Errorf("%+v", got)
	}
}

func TestReadCSVRejectsOtherFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.csv")
	for _, content := range []string{"", "a,b\n1,2\n"} {
		os.WriteFile(path, []byte(content), 0o600)
		if _, err := ReadCSV(path); err == nil {
			t.Errorf("%q deveria ser recusado", content)
		}
	}
}

func TestXLSX(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.xlsx")
	if _, err := Write(path, Options{Format: "xlsx", Columns: []string{"name", "followers", "approved"}}, source(sample)); err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenFile(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := f.GetRows("Leads")
	if err != nil || len(rows) != 3 {
		t.Fatal(rows, err)
	}
	if rows[0][1] != "Seguidores" || rows[1][1] != "12500" || rows[2][2] != "Não: Sem Instagram" {
		t.Errorf("%q", rows)
	}
	if formula, _ := f.GetCellFormula("Leads", "A3"); formula != "" {
		t.Error("o texto virou fórmula")
	}
}

func TestJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.json")
	for _, leads := range [][]domain.Lead{sample, nil} {
		if _, err := Write(path, Options{Format: "json", Columns: []string{"name", "followers", "lat"}}, source(leads)); err != nil {
			t.Fatal(err)
		}
		raw, _ := os.ReadFile(path)
		var got []map[string]any
		if err := json.Unmarshal(raw, &got); err != nil || len(got) != len(leads) {
			t.Fatalf("%v\n%s", err, raw)
		}
		if len(got) > 0 && (got[0]["followers"] != 12500.0 || got[1]["followers"] != nil || got[0]["lat"] != -8.05) {
			t.Errorf("%v", got)
		}
	}
}

func TestFailedExportKeepsPreviousFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x.csv")
	os.WriteFile(path, []byte("anterior"), 0o600)
	_, err := Write(path, Options{Format: "csv", Columns: legacy}, func(fn func(domain.Lead) error) error {
		fn(sample[0])
		return errors.New("falhou no meio")
	})
	if err == nil {
		t.Fatal("deveria falhar")
	}
	if raw, _ := os.ReadFile(path); string(raw) != "anterior" {
		t.Error("o arquivo anterior foi danificado")
	}
	if files, _ := os.ReadDir(dir); len(files) != 1 {
		t.Error("sobrou arquivo temporário")
	}
	if _, err := Write(path, Options{Format: "csv", Columns: []string{"cpf"}}, source(nil)); err == nil {
		t.Error("coluna inexistente aceita")
	}
}

func TestFileName(t *testing.T) {
	if got := FileName(` Dentistas: Recife/PE? `, "csv"); got != "Dentistas- Recife-PE-.csv" {
		t.Errorf("%q", got)
	}
	if got := FileName("...", "json"); got != "leads.json" {
		t.Errorf("%q", got)
	}
}
