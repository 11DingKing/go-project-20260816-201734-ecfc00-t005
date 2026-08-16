package domain

import (
	"math"
	"time"
)

// PatrolArea groups one or more responsibility grids.
type PatrolArea struct {
	ID    string
	Name  string
	Grids map[string]*ResponsibilityGrid
}

// ResponsibilityGrid defines a circular patrol boundary centered on a
// coordinate with a radius in meters.
type ResponsibilityGrid struct {
	ID        string
	AreaID    string
	Name      string
	CenterLat float64
	CenterLng float64
	RadiusM   float64
}

// Drone represents an unmanned aerial vehicle available for patrol.
type Drone struct {
	ID    string
	Name  string
	Model string
}

// PatrolVehicle represents a ground patrol vehicle.
type PatrolVehicle struct {
	ID    string
	Name  string
	Plate string
}

// Terminal tracks the connectivity of a ranger's patrol terminal.
type Terminal struct {
	ID         string
	RangerID   string
	LastSeenAt time.Time
}

// TrajectoryPoint is a single GPS reading collected during a patrol.
type TrajectoryPoint struct {
	Seq        int
	TaskID     string
	Lat        float64
	Lng        float64
	Timestamp  time.Time
	UploadedAt time.Time
	Recovered  bool
}

// Business-rule constants.
const (
	OfflineThreshold = 30 * time.Minute
	RecoveryWindow   = 1 * time.Hour
	DeviationLimitM  = 500.0
	MinDailyPatrols  = 2
)

// IsOffline reports whether the terminal has been silent longer than
// the offline threshold.
func (t *Terminal) IsOffline(now time.Time) bool {
	if t.LastSeenAt.IsZero() {
		return false
	}
	return now.Sub(t.LastSeenAt) > OfflineThreshold
}

// MustBackfill reports whether the terminal must still upload buffered
// trajectory data after reconnection.
func (t *Terminal) MustBackfill(now time.Time) bool {
	if t.LastSeenAt.IsZero() {
		return false
	}
	gap := now.Sub(t.LastSeenAt)
	return gap > OfflineThreshold && gap <= OfflineThreshold+RecoveryWindow
}

// HaversineMeters computes the great-circle distance between two
// latitude/longitude points in meters.
func HaversineMeters(lat1, lng1, lat2, lng2 float64) float64 {
	const r = 6371000.0
	la1 := lat1 * math.Pi / 180
	la2 := lat2 * math.Pi / 180
	dLat := (lat2 - lat1) * math.Pi / 180
	dLng := (lng2 - lng1) * math.Pi / 180
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(la1)*math.Cos(la2)*math.Sin(dLng/2)*math.Sin(dLng/2)
	c := 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
	return r * c
}

// DeviationMeters returns how far a point is outside the grid boundary.
// A negative (or zero) result means the point is inside the grid.
func (g *ResponsibilityGrid) DeviationMeters(lat, lng float64) float64 {
	dist := HaversineMeters(g.CenterLat, g.CenterLng, lat, lng)
	return dist - g.RadiusM
}
