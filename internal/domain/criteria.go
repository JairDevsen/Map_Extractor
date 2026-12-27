package domain

import "strings"

func trim(s string) string  { return strings.TrimSpace(s) }
func lower(s string) string { return strings.ToLower(s) }

// Check informa se o lead atende aos critérios e, se não atender, o motivo.
func (c Criteria) Check(l Lead, addressComplete bool) (bool, string) {
	tests := []struct {
		want          string
		has           bool
		missing, have string
	}{
		{c.Phone, l.Phone != "", "Sem telefone", "Tem telefone"},
		{c.Website, l.Website != "", "Sem website", "Tem website"},
		{c.Instagram, l.Instagram != "", "Sem Instagram", "Tem Instagram"},
		{c.Address, addressComplete, "Endereço incompleto", "Endereço completo"},
	}
	for _, t := range tests {
		switch {
		case t.want == Yes && !t.has:
			return false, t.missing
		case t.want == No && t.has:
			return false, t.have
		}
	}
	return true, ""
}
