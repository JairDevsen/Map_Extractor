package geo

import (
	"math"
	"math/rand"
	"testing"
)

var (
	recife   = Point{-8.0476, -34.8770}
	portoAle = Point{-30.0346, -51.2177}
	boaVista = Point{2.8235, -60.6758}
)

func TestDistanceKnownCities(t *testing.T) {
	olinda := Point{-8.0089, -34.8553}
	if d := DistanceKm(recife, olinda); math.Abs(d-4.92) > 0.1 {
		t.Errorf("Recife-Olinda = %.2f km", d)
	}
	sp, rio := Point{-23.5505, -46.6333}, Point{-22.9068, -43.1729}
	if d := DistanceKm(sp, rio); math.Abs(d-360.7) > 2 {
		t.Errorf("São Paulo-Rio = %.1f km", d)
	}
}

// Propriedade central: nenhum ponto do círculo pode ficar fora de todas as células.
func TestCoverLeavesNoGaps(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for _, center := range []Point{recife, portoAle, boaVista, {64, 25}} {
		for _, radius := range []float64{0.5, 3, 4.1, 15, 40, 100} {
			for _, density := range []string{DensityLow, DensityMedium, DensityHigh} {
				cells := Cover(center, radius, CellRadius(density))
				for i := 0; i < 1500; i++ {
					ang, dist := rng.Float64()*2*math.Pi, radius*math.Sqrt(rng.Float64())
					if i%3 == 0 {
						dist = radius * 0.9999 // a borda é o caso mais difícil
					}
					p := offset(center, dist*math.Cos(ang), dist*math.Sin(ang))
					if DistanceKm(center, p) > radius {
						continue
					}
					if !covered(cells, p) {
						t.Fatalf("ponto descoberto: centro %v raio %v densidade %s", center, radius, density)
					}
				}
			}
		}
	}
}

func covered(cells []Cell, p Point) bool {
	for _, c := range cells {
		if InRadius(c.Point, p, c.RadiusKm) {
			return true
		}
	}
	return false
}

func TestCoverIsNotWasteful(t *testing.T) {
	cells := Cover(recife, 15, 4)
	// Área do círculo / área do hexágono = 17; a borda exige algumas a mais.
	if len(cells) < 17 || len(cells) > 32 {
		t.Errorf("15 km com células de 4 km gerou %d células", len(cells))
	}
	if got := Cover(recife, 3, 4); len(got) != 1 || got[0].RadiusKm != 3 {
		t.Errorf("raio menor que a célula deveria gerar uma célula do próprio raio: %v", got)
	}
}

func TestSubdivideCoversParent(t *testing.T) {
	parent := Cell{recife, 4}
	kids := Subdivide(parent)
	if len(kids) != 7 {
		t.Errorf("esperava 7 células filhas, obteve %d", len(kids))
	}
	for i := 0; i < 3600; i++ {
		a, d := rad(float64(i)/10), 4*math.Sqrt(float64(i%40+1)/40)
		if !covered(kids, offset(recife, d*math.Cos(a), d*math.Sin(a))) {
			t.Fatalf("ponto descoberto a %d graus, %.2f km", i/10, d)
		}
	}
}

func TestZoomFitsCell(t *testing.T) {
	for _, km := range []float64{0.5, 2, 4, 8} {
		z := ZoomFor(recife.Lat, km, 800)
		px := km * 2000 / (156543.03392 * math.Cos(rad(recife.Lat)) / math.Exp2(z))
		if px > 801 || px < 700 {
			t.Errorf("célula de %v km ocupa %.0f px no zoom %.1f", km, px, z)
		}
	}
}

func TestInRadiusAndArea(t *testing.T) {
	if !InRadius(recife, offset(recife, 0, 9.99), 10) || InRadius(recife, offset(recife, 0, 10.01), 10) {
		t.Error("limite do raio incorreto")
	}
	if a := AreaKm2(15); math.Abs(a-706.86) > 0.5 {
		t.Errorf("área de 15 km = %.2f", a)
	}
}
