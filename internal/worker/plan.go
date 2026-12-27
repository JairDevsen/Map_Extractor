package worker

import (
	"errors"
	"fmt"
	"strings"

	"b2b-extractor/internal/domain"
	"b2b-extractor/internal/geo"
)

// MaxTasks evita pesquisas que levariam semanas por engano de configuração.
const MaxTasks = 5000

// Validate confere uma configuração antes de criar a extração.
func Validate(cfg domain.ExtractionConfig) error {
	if len(cfg.Regions) == 0 {
		return errors.New("adicione ao menos uma região no mapa")
	}
	for i, r := range cfg.Regions {
		if !(geo.Point{Lat: r.Lat, Lng: r.Lng}).Valid() {
			return fmt.Errorf("a região %d tem coordenadas inválidas", i+1)
		}
		if r.RadiusKm < geo.MinRadiusKm || r.RadiusKm > geo.MaxRadiusKm {
			return fmt.Errorf("o raio de %s deve ficar entre 0,5 e %d km", r.Name, geo.MaxRadiusKm)
		}
	}
	terms := 0
	for _, n := range cfg.Niches {
		terms += len(n.Terms())
	}
	if terms == 0 {
		return errors.New("selecione ao menos um nicho")
	}
	if cfg.MaxPerSearch < 0 || cfg.MinFollowers < 0 {
		return errors.New("os limites não podem ser negativos")
	}
	return nil
}

// Cells devolve a malha de busca de uma região.
func Cells(r domain.Region, density string) []geo.Cell {
	return geo.Cover(geo.Point{Lat: r.Lat, Lng: r.Lng}, r.RadiusKm, geo.CellRadius(density))
}

// Plan transforma a configuração em tarefas: cada termo em cada ponto da malha
// de cada região.
func Plan(cfg domain.ExtractionConfig) ([]domain.Task, error) {
	if err := Validate(cfg); err != nil {
		return nil, err
	}
	var tasks []domain.Task
	for ri, r := range cfg.Regions {
		cells := Cells(r, cfg.Density)
		for _, n := range cfg.Niches {
			for _, term := range n.Terms() {
				for _, c := range cells {
					tasks = append(tasks, domain.Task{Niche: strings.TrimSpace(n.Name), Term: term, RegionIndex: ri,
						RegionName: r.Name, Lat: c.Lat, Lng: c.Lng, CellKm: c.RadiusKm})
				}
			}
		}
	}
	if len(tasks) > MaxTasks {
		return nil, fmt.Errorf("a pesquisa geraria %d buscas, acima do limite de %d; reduza o raio, os termos ou a densidade", len(tasks), MaxTasks)
	}
	return tasks, nil
}
