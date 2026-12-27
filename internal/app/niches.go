package app

import (
	"context"

	"b2b-extractor/internal/domain"
	"b2b-extractor/internal/store"
)

// defaultNiches são sugestões iniciais; o usuário pode editar, excluir e criar
// outros livremente.
var defaultNiches = []domain.Niche{
	{Name: "Dentista", Keywords: []string{"Clínica odontológica", "Ortodontista"}},
	{Name: "Clínica odontológica", Keywords: []string{"Consultório odontológico"}},
	{Name: "Clínica de estética", Keywords: []string{"Centro de estética"}},
	{Name: "Harmonização facial", Keywords: []string{"Harmonização orofacial"}},
	{Name: "Clínica médica", Keywords: []string{"Consultório médico"}},
	{Name: "Cardiologista"}, {Name: "Oftalmologista"}, {Name: "Dermatologista"},
	{Name: "Fisioterapeuta", Keywords: []string{"Clínica de fisioterapia"}},
	{Name: "Fonoaudiólogo"}, {Name: "Psicólogo"},
	{Name: "Nutricionista"},
	{Name: "Advogado", Keywords: []string{"Escritório de advocacia"}},
	{Name: "Escritório de advocacia"},
	{Name: "Contador", Keywords: []string{"Escritório de contabilidade"}},
	{Name: "Academia", Keywords: []string{"Crossfit", "Estúdio de pilates"}},
	{Name: "Personal trainer"},
	{Name: "Restaurante"}, {Name: "Cafeteria"}, {Name: "Padaria"},
	{Name: "Imobiliária", Keywords: []string{"Corretor de imóveis"}},
	{Name: "Material de construção"}, {Name: "Loja de móveis"},
	{Name: "Oficina mecânica", Keywords: []string{"Auto center"}},
	{Name: "Loja de veículos", Keywords: []string{"Concessionária", "Seminovos"}},
	{Name: "Pet shop", Keywords: []string{"Clínica veterinária"}},
	{Name: "Salão de beleza", Keywords: []string{"Barbearia"}},
	{Name: "Escola de idiomas"}, {Name: "Hotel", Keywords: []string{"Pousada"}},
	{Name: "Arquiteto", Keywords: []string{"Escritório de arquitetura"}},
}

// seed grava as sugestões apenas em um banco sem nichos.
func seed(ctx context.Context, st *store.Store) error {
	existing, err := st.Niches(ctx)
	if err != nil || len(existing) > 0 {
		return err
	}
	return st.SeedNiches(ctx, defaultNiches)
}
