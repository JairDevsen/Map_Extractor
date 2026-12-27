// Package dedupe decide se dois registros são a mesma empresa.
//
// Um único dado em comum raramente basta: franquias compartilham site e
// Instagram, e profissionais da mesma clínica compartilham telefone. Por isso a
// fusão automática exige sinais combinados, e os casos ambíguos vão para
// revisão manual.
package dedupe

import (
	"strings"

	"b2b-extractor/internal/domain"
	"b2b-extractor/internal/geo"
	"b2b-extractor/internal/textnorm"
)

// Verdict é o resultado de uma comparação.
type Verdict int

const (
	Different Verdict = iota
	Suspect
	Same
)

// Keys são os campos normalizados usados na comparação e indexados no banco.
type Keys struct {
	PlaceID, Phone, Domain, Instagram, Name, Address string
	City                                             string
	Point                                            geo.Point
	HasGeo                                           bool
}

// KeysOf normaliza um lead.
func KeysOf(l domain.Lead) Keys {
	return Keys{
		PlaceID:   l.PlaceID,
		Phone:     textnorm.Phone(l.Phone),
		Domain:    textnorm.Domain(l.Website),
		Instagram: textnorm.Instagram(l.Instagram),
		Name:      textnorm.NameKey(l.Name),
		Address:   textnorm.ParseAddress(l.Address).Key(),
		City:      textnorm.Fold(l.City),
		Point:     geo.Point{Lat: l.Lat, Lng: l.Lng},
		HasGeo:    l.HasGeo,
	}
}

func eq(a, b string) bool { return a != "" && a == b }

// similarName aceita pequenas variações de grafia, mas não de números:
// "Unidade 1" e "Unidade 2" são lugares distintos.
func similarName(a, b string) bool {
	return textnorm.Digits(a) == textnorm.Digits(b) && textnorm.Similarity(a, b) >= 0.85
}

// Compare classifica o par e explica o motivo.
func Compare(a, b Keys) (Verdict, string) {
	if eq(a.PlaceID, b.PlaceID) {
		return Same, "mesmo estabelecimento no Google Maps"
	}

	var (
		phone     = eq(a.Phone, b.Phone)
		site      = eq(a.Domain, b.Domain)
		insta     = eq(a.Instagram, b.Instagram)
		address   = eq(a.Address, b.Address)
		sameName  = similarName(a.Name, b.Name)
		placeDiff = a.PlaceID != "" && b.PlaceID != ""
	)
	// Portas diferentes na mesma rua são endereços diferentes, mesmo que os
	// pontos no mapa estejam a poucos metros.
	otherDoor := a.Address != "" && b.Address != "" && !address
	near, apart := address, otherDoor
	if a.HasGeo && b.HasGeo {
		d := geo.DistanceKm(a.Point, b.Point)
		near = address || d <= 0.1
		apart = d > 0.3
	}

	var signals []string
	add := func(ok bool, name string) {
		if ok {
			signals = append(signals, name)
		}
	}
	add(sameName, "nome")
	add(phone, "telefone")
	add(insta, "Instagram")
	add(site, "website")
	add(near, "localização")
	reason := "coincidem: " + strings.Join(signals, ", ")
	contact := phone || insta || site

	switch {
	case apart:
		// Endereços distintos: filiais. Só o telefone levanta dúvida.
		if phone && sameName {
			return Suspect, reason + "; endereços diferentes"
		}
		return Different, ""
	case sameName && near && contact && !otherDoor:
		return Same, reason
	case sameName && address && !placeDiff:
		return Same, reason
	case sameName && phone && (insta || site) && !otherDoor:
		return Same, reason
	// A partir daqui há indício, mas não certeza.
	case sameName && (near || contact):
		return Suspect, reason
	case phone && insta:
		return Suspect, reason
	}
	return Different, ""
}
