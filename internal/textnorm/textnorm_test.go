package textnorm

import "testing"

func TestFold(t *testing.T) {
	if got := Fold("  Clínica São-José & Cia. "); got != "clinica sao jose cia" {
		t.Errorf("Fold = %q", got)
	}
}

func TestPhone(t *testing.T) {
	for in, want := range map[string]string{
		"08132221111": "8132221111", "+55 (81) 3222-1111": "8132221111",
		"(81) 99999-1234": "81999991234", "5581999991234": "81999991234",
		"0800 123 4567": "08001234567", "123": "", "": "",
		"(55) 3222-1111": "5532221111", // DDD 55 (Santa Maria/RS) não é código do país
	} {
		if got := Phone(in); got != want {
			t.Errorf("Phone(%q) = %q, esperava %q", in, got, want)
		}
	}
	if got := FormatPhone("081999991234"); got != "(81) 99999-1234" {
		t.Errorf("FormatPhone = %q", got)
	}
}

func TestInstagram(t *testing.T) {
	for in, want := range map[string]string{
		"https://www.instagram.com/Clinica.Sorriso/?hl=pt": "clinica.sorriso",
		"instagram.com/abc":              "abc",
		"@Perfil_1":                      "perfil_1",
		"https://instagram.com/p/Cxyz/":  "",
		"https://instagram.com/reel/abc": "",
		"https://www.instagram.com/":     "",
		"https://notinstagram.com/abc":   "",
		"https://instagram.com/_u/abc":   "abc",
	} {
		if got := Instagram(in); got != want {
			t.Errorf("Instagram(%q) = %q, esperava %q", in, got, want)
		}
	}
}

func TestDomain(t *testing.T) {
	for in, want := range map[string]string{
		"https://www.Clinica.com.br/contato": "clinica.com.br", "http://m.facebook.com/x": "",
		"linktr.ee/x": "", "clinica.com": "clinica.com", "": "",
	} {
		if got := Domain(in); got != want {
			t.Errorf("Domain(%q) = %q, esperava %q", in, got, want)
		}
	}
}

func TestParseAddress(t *testing.T) {
	a := ParseAddress("R. Dr. José Mariano, 295 - Sala 3 - Boa Vista, Recife - PE, 50050-000")
	want := Address{"rua doutor jose mariano", "295", "Recife", "PE", "50050-000"}
	if a != want {
		t.Errorf("obteve %+v", a)
	}
	if !a.Complete() || a.Key() != ParseAddress("Rua Doutor José Mariano, 295, Recife - PE").Key() {
		t.Error("endereços equivalentes deveriam ter a mesma chave")
	}
	if b := ParseAddress("R. Dr. José Mariano, 295 - Sala 3 - Boa Vista, Recife - PE, 50050-000, Brasil"); b != want {
		t.Errorf("com país: %+v", b)
	}
	if a := ParseAddress("Boa Viagem, Recife - PE"); a.Complete() || a.City != "Recife" || a.State != "PE" {
		t.Errorf("endereço vago: %+v", a)
	}
	if a := ParseAddress("Av. Brasil, s/n - Centro, Embu-Guaçu - SP, 06900-000"); a.City != "Embu-Guaçu" || a.Key() != "" {
		t.Errorf("sem número: %+v", a)
	}
	if a := ParseAddress("Rua X, 10 - Centro - Olinda - PE"); a.City != "Olinda" {
		t.Errorf("cidade = %q", a.City)
	}
}

func TestSimilarity(t *testing.T) {
	a, b := NameKey("Clínica Odontológica Sorriso LTDA"), NameKey("Clinica Odontologica Sorriso")
	if Similarity(a, b) != 1 {
		t.Error("nomes equivalentes")
	}
	if s := Similarity(NameKey("Padaria Central"), NameKey("Oficina do Zé")); s > 0.4 {
		t.Errorf("nomes diferentes com similaridade %.2f", s)
	}
}
