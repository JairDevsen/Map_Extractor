// Package geo calcula distâncias e a malha de pontos usada para cobrir uma
// região circular.
//
// O Google Maps não oferece busca radial exata: cada busca devolve uma lista
// limitada de empresas próximas ao centro da tela. A cobertura é obtida
// dividindo o círculo em uma malha hexagonal de células menores, cada uma
// pesquisada em seu próprio ponto. Depois, o raio é aplicado às coordenadas
// reais de cada empresa com InRadius.
package geo

import "math"

const earthKm = 6371.0088

// Limites aceitos para o raio de uma região, em quilômetros.
const (
	MinRadiusKm = 0.5
	MaxRadiusKm = 100
)

// Níveis de densidade da malha.
const (
	DensityLow    = "economica"
	DensityMedium = "equilibrada"
	DensityHigh   = "detalhada"
)

// Point é uma coordenada geográfica em graus.
type Point struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

// Cell é uma célula da malha: um ponto de busca e o raio que ele cobre.
type Cell struct {
	Point
	RadiusKm float64 `json:"radiusKm"`
}

func rad(d float64) float64 { return d * math.Pi / 180 }

// Valid informa se a coordenada está dentro dos limites do globo. As latitudes
// extremas são recusadas porque o mapa (Web Mercator) não as representa.
func (p Point) Valid() bool {
	return !math.IsNaN(p.Lat) && !math.IsNaN(p.Lng) &&
		math.Abs(p.Lat) <= 85 && math.Abs(p.Lng) <= 180
}

// DistanceKm é a distância de grande círculo (haversine).
func DistanceKm(a, b Point) float64 {
	dLat, dLng := rad(b.Lat-a.Lat), rad(b.Lng-a.Lng)
	h := math.Pow(math.Sin(dLat/2), 2) +
		math.Cos(rad(a.Lat))*math.Cos(rad(b.Lat))*math.Pow(math.Sin(dLng/2), 2)
	return 2 * earthKm * math.Asin(math.Min(1, math.Sqrt(h)))
}

// InRadius informa se p está a no máximo radiusKm do centro.
func InRadius(center, p Point, radiusKm float64) bool {
	return DistanceKm(center, p) <= radiusKm
}

// AreaKm2 é a área aproximada do círculo sobre a esfera.
func AreaKm2(radiusKm float64) float64 {
	return 2 * math.Pi * earthKm * earthKm * (1 - math.Cos(radiusKm/earthKm))
}

// CellRadius devolve o raio das células para uma densidade.
func CellRadius(density string) float64 {
	switch density {
	case DensityLow:
		return 8
	case DensityHigh:
		return 2
	default:
		return 4
	}
}

// offset desloca um ponto por x km a leste e y km ao norte.
func offset(p Point, x, y float64) Point {
	lat := p.Lat + y/earthKm*180/math.Pi
	lng := p.Lng + x/(earthKm*math.Cos(rad(lat)))*180/math.Pi
	if lng > 180 {
		lng -= 360
	} else if lng < -180 {
		lng += 360
	}
	return Point{Lat: lat, Lng: lng}
}

// Cover devolve células de raio cellKm que, juntas, cobrem todo o círculo de
// raio radiusKm. As células se sobrepõem, como em qualquer cobertura por
// círculos; empresas repetidas são eliminadas por identificador.
func Cover(center Point, radiusKm, cellKm float64) []Cell {
	if radiusKm <= cellKm {
		return []Cell{{center, radiusKm}}
	}
	// 2% de folga compensam a distorção da projeção plana em raios grandes.
	r := cellKm * 0.98
	dx, dy := r*math.Sqrt(3), r*1.5
	rows := int(math.Ceil((radiusKm+r)/dy)) + 1
	cols := int(math.Ceil((radiusKm+r)/dx)) + 1

	var cells []Cell
	for row := -rows; row <= rows; row++ {
		shift := 0.0
		if row%2 != 0 {
			shift = dx / 2
		}
		for col := -cols; col <= cols; col++ {
			x, y := float64(col)*dx+shift, float64(row)*dy
			// Só interessam hexágonos que realmente tocam o círculo.
			if distanceToHexagon(x, y, cellKm) <= radiusKm {
				cells = append(cells, Cell{offset(center, x, y), cellKm})
			}
		}
	}
	return cells
}

// Subdivide cobre uma célula cheia com sete de metade do raio: uma central e
// seis ao redor, o menor arranjo possível.
func Subdivide(c Cell) []Cell {
	r := c.RadiusKm * 0.51 // 1% de folga para a curvatura
	out := []Cell{{c.Point, r}}
	for i := 0; i < 6; i++ {
		a := float64(i) * math.Pi / 3
		d := c.RadiusKm * math.Sqrt(3) / 2
		out = append(out, Cell{offset(c.Point, d*math.Cos(a), d*math.Sin(a)), r})
	}
	return out
}

// distanceToHexagon é a distância da origem ao hexágono de circunraio r
// centrado em (cx, cy), com vértices apontando para o norte.
func distanceToHexagon(cx, cy, r float64) float64 {
	var vx, vy [6]float64
	for i := range vx {
		a := math.Pi/6 + float64(i)*math.Pi/3
		vx[i], vy[i] = cx+r*math.Cos(a), cy+r*math.Sin(a)
	}
	inside, best := true, math.Inf(1)
	for i := range vx {
		j := (i + 1) % 6
		ex, ey := vx[j]-vx[i], vy[j]-vy[i]
		if ex*(-vy[i])-ey*(-vx[i]) < 0 {
			inside = false
		}
		t := math.Max(0, math.Min(1, (-vx[i]*ex-vy[i]*ey)/(ex*ex+ey*ey)))
		best = math.Min(best, math.Hypot(vx[i]+t*ex, vy[i]+t*ey))
	}
	if inside {
		return 0
	}
	return best
}

// ZoomFor devolve o maior zoom (uma casa decimal) em que uma célula inteira
// cabe em viewportPx pixels de tela.
func ZoomFor(lat, cellKm float64, viewportPx int) float64 {
	metersPerPixel := cellKm * 2000 / float64(viewportPx)
	z := math.Log2(156543.03392 * math.Cos(rad(lat)) / metersPerPixel)
	return math.Max(3, math.Min(18, math.Floor(z*10)/10))
}
