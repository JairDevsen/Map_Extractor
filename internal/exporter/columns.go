// Package exporter grava e lê planilhas de leads.
package exporter

import (
	"fmt"
	"strconv"
	"time"

	"b2b-extractor/internal/domain"
	"b2b-extractor/internal/textnorm"
)

// Column é uma coluna exportável. Header é o cabeçalho dos arquivos; os
// primeiros sete e "Seguidores" são os mesmos das versões de linha de comando,
// para que planilhas e automações existentes continuem funcionando.
type Column struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Header string `json:"header"`
	value  func(domain.Lead) any
}

var statusLabels = map[string]string{
	domain.LeadNew: "Novo", domain.LeadQualified: "Qualificado", domain.LeadContacted: "Contatado",
	domain.LeadNegotiate: "Em negociação", domain.LeadWon: "Cliente", domain.LeadLost: "Perdido",
}

func date(ms int64) string {
	if ms == 0 {
		return ""
	}
	return time.UnixMilli(ms).Format("2006-01-02 15:04")
}

func optional(ok bool, v any) any {
	if ok {
		return v
	}
	return ""
}

// Columns lista todas as colunas disponíveis, na ordem padrão.
var Columns = []Column{
	{"name", "Nome da empresa", "Name", func(l domain.Lead) any { return l.Name }},
	{"phone", "Telefone", "Phone", func(l domain.Lead) any { return l.Phone }},
	{"address", "Endereço", "Address", func(l domain.Lead) any { return l.Address }},
	{"website", "Website", "Website", func(l domain.Lead) any { return l.Website }},
	{"instagram", "Instagram", "Instagram", func(l domain.Lead) any { return l.Instagram }},
	{"city", "Cidade", "City", func(l domain.Lead) any { return cityState(l) }},
	{"niche", "Nicho", "Niche", func(l domain.Lead) any { return l.Niche }},
	{"followers", "Seguidores", "Seguidores", func(l domain.Lead) any { return optional(l.Followers >= 0, l.Followers) }},
	{"category", "Categoria no Maps", "Categoria", func(l domain.Lead) any { return l.Category }},
	{"region", "Região pesquisada", "Região", func(l domain.Lead) any { return l.Region }},
	{"status", "Status do lead", "Status", func(l domain.Lead) any { return statusLabels[l.Status] }},
	{"instaStatus", "Validação do Instagram", "Validação", func(l domain.Lead) any { return l.InstaStatus }},
	{"approved", "Atende aos critérios", "Aprovado", func(l domain.Lead) any {
		if l.Approved {
			return "Sim"
		}
		return "Não: " + l.DiscardReason
	}},
	{"tags", "Etiquetas", "Etiquetas", func(l domain.Lead) any { return join(l.Tags) }},
	{"notes", "Observações", "Observações", func(l domain.Lead) any { return l.Notes }},
	{"lat", "Latitude", "Latitude", func(l domain.Lead) any { return optional(l.HasGeo, l.Lat) }},
	{"lng", "Longitude", "Longitude", func(l domain.Lead) any { return optional(l.HasGeo, l.Lng) }},
	{"mapsUrl", "Link do Google Maps", "Google Maps", func(l domain.Lead) any { return l.MapsURL }},
	{"collectedAt", "Data da coleta", "Coletado em", func(l domain.Lead) any { return date(l.CollectedAt) }},
}

// cityState segue o formato original da coluna City: "Recife, PE".
func cityState(l domain.Lead) string {
	if l.State == "" || l.City == "" {
		return l.City
	}
	return l.City + ", " + l.State
}

func join(tags []string) string {
	out := ""
	for i, t := range tags {
		if i > 0 {
			out += "; "
		}
		out += t
	}
	return out
}

func pick(keys []string) ([]Column, error) {
	out := make([]Column, 0, len(keys))
	for _, k := range keys {
		found := false
		for _, c := range Columns {
			if c.Key == k {
				out, found = append(out, c), true
			}
		}
		if !found {
			return nil, fmt.Errorf("coluna desconhecida: %s", k)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("selecione ao menos uma coluna")
	}
	return out, nil
}

func text(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case int:
		return strconv.Itoa(v)
	case float64:
		return strconv.FormatFloat(v, 'f', 6, 64)
	default:
		return fmt.Sprint(v)
	}
}

// safeCell evita que o conteúdo coletado seja interpretado como fórmula ao abrir
// o CSV em uma planilha. Telefones com "+" não são afetados.
func safeCell(s string) string {
	if s == "" {
		return s
	}
	switch s[0] {
	case '=', '@', '\t', '\r':
		return "'" + s
	case '+', '-':
		if textnorm.Fold(s) != textnorm.Digits(s) && len(textnorm.Digits(s)) < 8 {
			return "'" + s
		}
	}
	return s
}
