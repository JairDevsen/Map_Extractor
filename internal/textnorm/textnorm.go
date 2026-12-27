// Package textnorm normaliza os dados de contato para comparação, busca e
// exibição.
package textnorm

import (
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Fold remove acentos, caixa e pontuação: "Clínica São José!" -> "clinica sao jose".
func Fold(s string) string {
	var b strings.Builder
	space := false
	for _, r := range norm.NFKD.String(s) {
		switch {
		case unicode.Is(unicode.Mn, r):
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(unicode.ToLower(r))
		default:
			space = true
		}
	}
	return b.String()
}

// Digits mantém apenas os algarismos.
func Digits(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
}

// Phone reduz um telefone brasileiro a DDD + número, sem +55 e sem zero de
// tronco. Devolve "" quando não há dígitos suficientes para comparar.
func Phone(s string) string {
	d := Digits(s)
	if strings.HasPrefix(d, "0800") || strings.HasPrefix(d, "0300") {
		return d
	}
	d = strings.TrimLeft(d, "0")
	if (len(d) == 12 || len(d) == 13) && strings.HasPrefix(d, "55") {
		d = d[2:]
	}
	if len(d) < 8 {
		return ""
	}
	return d
}

// FormatPhone apresenta um telefone brasileiro como (81) 3222-1111. Formatos
// desconhecidos são devolvidos como vieram.
func FormatPhone(s string) string {
	switch d := Phone(s); len(d) {
	case 10:
		return "(" + d[:2] + ") " + d[2:6] + "-" + d[6:]
	case 11:
		if d[0] == '0' {
			return d[:4] + " " + d[4:7] + " " + d[7:]
		}
		return "(" + d[:2] + ") " + d[2:7] + "-" + d[7:]
	}
	return strings.TrimSpace(s)
}

// sharedHosts são serviços em que o domínio não identifica uma empresa.
var sharedHosts = []string{
	"facebook.com", "fb.com", "instagram.com", "linktr.ee", "wa.me", "whatsapp.com",
	"linkedin.com", "youtube.com", "tiktok.com", "twitter.com", "x.com", "t.me",
	"google.com", "goo.gl", "bit.ly", "business.site", "wixsite.com", "blogspot.com",
	"wordpress.com", "doctoralia.com.br", "ifood.com.br", "jusbrasil.com.br",
	"olx.com.br", "mercadolivre.com.br", "booking.com", "tripadvisor.com.br", "beacons.ai",
}

func host(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}

// Domain devolve o domínio próprio da empresa, ou "" para sites hospedados em
// serviços compartilhados (redes sociais, agregadores de links etc.).
func Domain(raw string) string {
	h := host(raw)
	for _, s := range sharedHosts {
		if h == s || strings.HasSuffix(h, "."+s) {
			return ""
		}
	}
	return h
}

// IsInstagram informa se a URL aponta para o Instagram.
func IsInstagram(raw string) bool {
	h := host(raw)
	return h == "instagram.com" || strings.HasSuffix(h, ".instagram.com") || h == "instagr.am"
}

var (
	instaUser = regexp.MustCompile(`^[a-z0-9_](?:[a-z0-9_.]{0,28}[a-z0-9_])?$`)
	// Caminhos do Instagram que não são perfis.
	instaReserved = map[string]bool{
		"p": true, "reel": true, "reels": true, "tv": true, "stories": true, "explore": true,
		"accounts": true, "share": true, "about": true, "direct": true, "legal": true,
		"developer": true, "web": true, "static": true, "embed.js": true, "s": true, "ar": true,
		"instagram": true,
	}
)

// Instagram extrai o nome de usuário de uma URL ou de um "@perfil".
func Instagram(raw string) string {
	raw = strings.TrimSpace(raw)
	user := strings.TrimPrefix(raw, "@")
	if strings.Contains(raw, "/") {
		if !strings.Contains(raw, "://") {
			raw = "https://" + strings.TrimLeft(raw, "/")
		}
		if !IsInstagram(raw) {
			return ""
		}
		u, err := url.Parse(raw)
		if err != nil {
			return ""
		}
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if parts[0] == "_u" && len(parts) > 1 {
			parts = parts[1:]
		}
		user = strings.TrimPrefix(parts[0], "@")
	}
	user = strings.ToLower(user)
	if instaReserved[user] || !instaUser.MatchString(user) {
		return ""
	}
	return user
}

// InstagramURL devolve o endereço canônico do perfil, ou "".
func InstagramURL(raw string) string {
	if u := Instagram(raw); u != "" {
		return "https://www.instagram.com/" + u + "/"
	}
	return ""
}

// Address são as partes reconhecidas de um endereço brasileiro.
type Address struct {
	Street, Number, City, State, CEP string
}

var (
	reCEP    = regexp.MustCompile(`\b(\d{5})-?(\d{3})\b`)
	reCityUF = regexp.MustCompile(`(?:^|,)\s*([^,]+?)\s*[-–/]\s*([A-Z]{2})\s*(?:,|$)`)
	reNumber = regexp.MustCompile(`(?i)^\s*(?:n[º°.]?\s*)?(\d+[a-z]?|s/?n)\b`)
	streetKn = map[string]string{
		"r": "rua", "av": "avenida", "al": "alameda", "tv": "travessa", "trav": "travessa",
		"rod": "rodovia", "pc": "praca", "pca": "praca", "estr": "estrada", "est": "estrada",
		"dr": "doutor", "dra": "doutora", "prof": "professor", "cel": "coronel", "gen": "general",
		"pres": "presidente", "eng": "engenheiro", "sto": "santo", "sta": "santa", "sen": "senador",
		"gov": "governador", "mal": "marechal", "cap": "capitao", "des": "desembargador",
	}
)

// ParseAddress interpreta o formato usado pelo Google Maps no Brasil:
// "R. da Aurora, 295 - Boa Vista, Recife - PE, 50050-000".
func ParseAddress(s string) Address {
	var a Address
	s = strings.TrimSpace(s)
	if m := reCEP.FindStringSubmatch(s); m != nil {
		a.CEP = m[1] + "-" + m[2]
	}
	if all := reCityUF.FindAllStringSubmatch(s, -1); all != nil {
		m := all[len(all)-1]
		city := m[1]
		if i := strings.LastIndex(city, " - "); i >= 0 {
			city = city[i+3:]
		}
		a.City, a.State = strings.TrimSpace(city), m[2]
	}
	first, rest, _ := strings.Cut(s, ",")
	street, _, _ := strings.Cut(first, " - ")
	if Fold(street) != Fold(a.City) {
		words := strings.Fields(Fold(street))
		for i, w := range words {
			if full, ok := streetKn[w]; ok {
				words[i] = full
			}
		}
		a.Street = strings.Join(words, " ")
	}
	if m := reNumber.FindStringSubmatch(rest); m != nil {
		a.Number = strings.ToLower(strings.ReplaceAll(m[1], "/", ""))
	}
	return a
}

// Complete exige rua, número e cidade.
func (a Address) Complete() bool { return a.Street != "" && a.Number != "" && a.City != "" }

// Key identifica a porta de um endereço, ou "" se ele for vago demais.
func (a Address) Key() string {
	if a.Street == "" || a.Number == "" || a.Number == "sn" {
		return ""
	}
	return a.Street + "|" + a.Number + "|" + Fold(a.City)
}

var nameNoise = map[string]bool{
	"ltda": true, "me": true, "eireli": true, "epp": true, "sa": true, "mei": true,
	"de": true, "da": true, "do": true, "das": true, "dos": true, "e": true, "a": true, "o": true,
}

// NameKey normaliza a razão ou nome fantasia para comparação.
func NameKey(s string) string {
	var out []string
	for _, w := range strings.Fields(Fold(s)) {
		if !nameNoise[w] {
			out = append(out, w)
		}
	}
	return strings.Join(out, " ")
}

// Similarity compara dois nomes normalizados (0 a 1, coeficiente de Dice sobre
// pares de letras).
func Similarity(a, b string) float64 {
	if a == "" || b == "" {
		return 0
	}
	if a == b {
		return 1
	}
	pairs := func(s string) map[string]int {
		m := map[string]int{}
		r := []rune(s)
		for i := 0; i+1 < len(r); i++ {
			m[string(r[i:i+2])]++
		}
		return m
	}
	pa, pb := pairs(a), pairs(b)
	total, common := 0, 0
	for k, n := range pa {
		total += n
		common += min(n, pb[k])
	}
	for _, n := range pb {
		total += n
	}
	if total == 0 {
		return 0
	}
	return 2 * float64(common) / float64(total)
}
