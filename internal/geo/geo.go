// Package geo has the small amount of geometry the lab needs: distances
// between nodes, fibre delay for a distance, and movement along a route.
package geo

import (
	"math"

	"frr-metrics/internal/model"
)

const earthKm = 6371.0

// FibreUsPerKm is the one-way propagation delay of light in fibre (~2/3 c).
const FibreUsPerKm = 5.0

// DistanceKm is the great-circle distance between two positions.
func DistanceKm(a, b model.Position) float64 {
	rad := math.Pi / 180
	dLat, dLng := (b.Lat-a.Lat)*rad, (b.Lng-a.Lng)*rad
	h := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(a.Lat*rad)*math.Cos(b.Lat*rad)*math.Sin(dLng/2)*math.Sin(dLng/2)
	return 2 * earthKm * math.Asin(math.Min(1, math.Sqrt(h)))
}

// FibreDelayMs is the one-way delay over km of fibre.
func FibreDelayMs(km float64) float64 { return km * FibreUsPerKm / 1000 }

// Route is a closed loop of waypoints travelled at constant speed.
type Route struct {
	Waypoints []model.Position
	SpeedKmh  float64
}

// Length is the loop length in km.
func (r Route) Length() float64 {
	var l float64
	for i := range r.Waypoints {
		l += DistanceKm(r.Waypoints[i], r.Waypoints[(i+1)%len(r.Waypoints)])
	}
	return l
}

// At returns the position after travelling for hours along the loop.
func (r Route) At(hours float64) model.Position {
	n := len(r.Waypoints)
	if n == 0 {
		return model.Position{}
	}
	if n == 1 || r.SpeedKmh <= 0 {
		return r.Waypoints[0]
	}
	total := r.Length()
	d := math.Mod(hours*r.SpeedKmh, total)
	for i := 0; i < n; i++ {
		a, b := r.Waypoints[i], r.Waypoints[(i+1)%n]
		seg := DistanceKm(a, b)
		if d <= seg {
			f := d / seg
			return model.Position{Lat: a.Lat + (b.Lat-a.Lat)*f, Lng: a.Lng + (b.Lng-a.Lng)*f}
		}
		d -= seg
	}
	return r.Waypoints[0]
}

// LinkQuality maps distance to impairment for a radio-like link: clean up to
// 80% of rangeKm, then loss ramps to 30% at the edge, and beyond range the
// link is gone (100% loss).
func LinkQuality(km, rangeKm float64) (lossPct float64) {
	switch {
	case rangeKm <= 0 || km <= 0.8*rangeKm:
		return 0
	case km >= rangeKm:
		return 100
	default:
		return math.Round(30*(km-0.8*rangeKm)/(0.2*rangeKm)*10) / 10
	}
}
