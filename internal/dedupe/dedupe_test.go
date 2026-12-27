package dedupe

import (
	"testing"

	"b2b-extractor/internal/domain"
)

func lead(mod func(*domain.Lead)) Keys {
	l := domain.Lead{
		Name: "Clínica Sorriso", Phone: "(81) 3222-1111", Website: "https://sorriso.com.br",
		Instagram: "https://instagram.com/sorriso", Address: "R. da Aurora, 295 - Boa Vista, Recife - PE",
		City: "Recife", PlaceID: "0x1:0x1", Lat: -8.05, Lng: -34.88, HasGeo: true,
	}
	if mod != nil {
		mod(&l)
	}
	return KeysOf(l)
}

func TestCompare(t *testing.T) {
	base := lead(nil)
	cases := []struct {
		name string
		mod  func(*domain.Lead)
		want Verdict
	}{
		{"mesmo place id, nome alterado", func(l *domain.Lead) { l.Name = "Outro"; l.Phone = "" }, Same},
		{"anúncio repetido com outro id", func(l *domain.Lead) { l.PlaceID = "0x2:0x2"; l.Name = "Clinica Sorriso LTDA" }, Same},
		{"CSV antigo sem id nem coordenada", func(l *domain.Lead) {
			l.PlaceID, l.HasGeo = "", false
			l.Phone, l.Website, l.Instagram = "", "", ""
		}, Same},
		{"franquia: mesmo Instagram e site, outro endereço", func(l *domain.Lead) {
			l.PlaceID = "0x3:0x3"
			l.Phone = "(81) 3000-0000"
			l.Address = "Av. Boa Viagem, 10 - Pina, Recife - PE"
			l.Lat = -8.10
		}, Different},
		{"filial com o mesmo telefone central", func(l *domain.Lead) {
			l.PlaceID = "0x3:0x3"
			l.Address = "Av. Boa Viagem, 10 - Pina, Recife - PE"
			l.Lat = -8.10
		}, Suspect},
		{"unidades numeradas no mesmo prédio", func(l *domain.Lead) {
			l.PlaceID, l.Name, l.Phone = "0x7:0x7", "Clínica Sorriso 2", ""
		}, Different},
		{"mesma rua, outra porta", func(l *domain.Lead) {
			l.PlaceID, l.Address = "0x8:0x8", "R. da Aurora, 299 - Boa Vista, Recife - PE"
		}, Suspect},
		{"vizinhos de prédio sem relação", func(l *domain.Lead) {
			l.PlaceID, l.Name = "0x4:0x4", "Advocacia Lima"
			l.Phone, l.Website, l.Instagram = "(81) 3111-0000", "https://lima.adv.br", ""
		}, Different},
		{"dois dentistas na mesma recepção", func(l *domain.Lead) {
			l.PlaceID, l.Name = "0x5:0x5", "Dr. Paulo Mendes"
			l.Instagram, l.Website = "", ""
		}, Different},
		{"mesmo nome e local, sem contato em comum", func(l *domain.Lead) {
			l.PlaceID, l.Phone, l.Website, l.Instagram = "0x6:0x6", "", "", ""
		}, Suspect},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			other := lead(c.mod)
			if got, reason := Compare(base, other); got != c.want {
				t.Errorf("obteve %v (%s), esperava %v", got, reason, c.want)
			}
			if got, _ := Compare(other, base); got != c.want {
				t.Error("a comparação deveria ser simétrica")
			}
		})
	}
}
