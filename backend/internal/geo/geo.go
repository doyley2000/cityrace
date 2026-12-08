// Package geo is the Go implementation of the geofence math in
// scripts/reference_impl.py. It must agree with contracts/examples/geofence-vectors.json
// to within 0.5 m. Pure functions, no I/O.
package geo

import "math"

// EarthRadiusM is the IUGG mean Earth radius.
const EarthRadiusM = 6_371_008.8

// Point is a WGS84 coordinate.
type Point struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

func rad(d float64) float64 { return d * math.Pi / 180 }

// Haversine is the great-circle distance in metres.
func Haversine(a, b Point) float64 {
	p1, p2 := rad(a.Lat), rad(b.Lat)
	dp, dl := p2-p1, rad(b.Lng-a.Lng)
	h := math.Sin(dp/2)*math.Sin(dp/2) + math.Cos(p1)*math.Cos(p2)*math.Sin(dl/2)*math.Sin(dl/2)
	return 2 * EarthRadiusM * math.Asin(math.Min(1, math.Sqrt(h)))
}

// Slack is the extra radius a fix's accuracy earns: min(accuracy*factor, maxSlack).
func Slack(accuracyM, factor, maxSlackM float64) float64 {
	return math.Min(accuracyM*factor, maxSlackM)
}

// CircleResult is a circle geofence check.
type CircleResult struct {
	DistanceM, EffectiveRadiusM float64
	Inside                      bool
}

// Circle reports whether fix is inside radius + slack of centre (inclusive).
func Circle(centre Point, radiusM float64, fix Point, accuracyM, factor, maxSlackM float64) CircleResult {
	d := Haversine(centre, fix)
	eff := radiusM + Slack(accuracyM, factor, maxSlackM)
	return CircleResult{DistanceM: d, EffectiveRadiusM: eff, Inside: d <= eff}
}

// PolygonResult is a polygon geofence check.
type PolygonResult struct {
	InsideRing              bool
	DistanceToEdgeM, SlackM float64
	Inside                  bool
}

// Polygon checks fix against a closed ring (first == last): inside by the
// even-odd rule, or within slack of the nearest edge. The ring is projected to
// a local equirectangular plane centred on its vertex mean.
func Polygon(ring []Point, fix Point, accuracyM, factor, maxSlackM float64) PolygonResult {
	n := len(ring) - 1
	var lat0, lng0 float64
	for _, p := range ring[:n] {
		lat0 += p.Lat
		lng0 += p.Lng
	}
	lat0, lng0 = lat0/float64(n), lng0/float64(n)
	k := math.Cos(rad(lat0))
	proj := func(p Point) (float64, float64) {
		return EarthRadiusM * rad(p.Lng-lng0) * k, EarthRadiusM * rad(p.Lat-lat0)
	}
	px, py := proj(fix)
	inside := false
	edge := math.Inf(1)
	for i := 0; i < n; i++ {
		ax, ay := proj(ring[i])
		bx, by := proj(ring[i+1])
		if (ay > py) != (by > py) && px < (bx-ax)*(py-ay)/(by-ay)+ax {
			inside = !inside
		}
		edge = math.Min(edge, segDist(px, py, ax, ay, bx, by))
	}
	s := Slack(accuracyM, factor, maxSlackM)
	return PolygonResult{InsideRing: inside, DistanceToEdgeM: edge, SlackM: s, Inside: inside || edge <= s}
}

func segDist(px, py, ax, ay, bx, by float64) float64 {
	dx, dy := bx-ax, by-ay
	if dx == 0 && dy == 0 {
		return math.Hypot(px-ax, py-ay)
	}
	t := math.Max(0, math.Min(1, ((px-ax)*dx+(py-ay)*dy)/(dx*dx+dy*dy)))
	return math.Hypot(px-(ax+t*dx), py-(ay+t*dy))
}

// TimedFix is a fix with its monotonic time.
type TimedFix struct {
	Point
	TMs int64 `json:"t_ms"`
}

// ManualCheckin reports whether "I'm Here" may be used: some fix in
// [now-lookback, now] is within maxDistanceM of the stop (accuracy is not
// added). best is the closest such distance, or -1 with no fix in the window.
func ManualCheckin(stop Point, fixes []TimedFix, nowMs int64, maxDistanceM float64, lookbackSeconds int) (best float64, allowed bool) {
	best = -1
	lo := nowMs - int64(lookbackSeconds)*1000
	for _, f := range fixes {
		if f.TMs >= lo && f.TMs <= nowMs {
			if d := Haversine(stop, f.Point); best < 0 || d < best {
				best = d
			}
		}
	}
	return best, best >= 0 && best <= maxDistanceM
}
