package web

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"time"
)

// ErrPlacesNotFound is returned by GetPlaces when the job's CSV output does not
// exist. Callers use it to distinguish a missing job (404) from other errors.
var ErrPlacesNotFound = errors.New("places not found")

// Place is a single map-able result extracted from a job's CSV output.
type Place struct {
	Title        string  `json:"title"`
	Address      string  `json:"address"`
	Latitude     float64 `json:"latitude"`
	Longitude    float64 `json:"longitude"`
	Link         string  `json:"link"`
	Category     string  `json:"category"`
	Phone        string  `json:"phone"`
	Website      string  `json:"website"`
	ReviewRating float64 `json:"review_rating"`
	ReviewCount  int     `json:"review_count"`
	Emails       string  `json:"emails"`
	Borough      string  `json:"borough"`
	City         string  `json:"city"`
	Located      bool    `json:"located"`
	Owner        string  `json:"owner"`
	Hours        string  `json:"hours"`
}

// completeAddress mirrors the JSON stored in the complete_address column.
type completeAddress struct {
	Borough string `json:"borough"`
	City    string `json:"city"`
}

// GetPlaces locates the job's CSV output and parses it into mappable places.
// In web mode each job writes exactly one {id}.csv, so that file is the single
// source of truth for the map.
func (s *Service) GetPlaces(_ context.Context, id string) ([]Place, error) {
	path, err := s.csvPath(id)
	if err != nil {
		return nil, err
	}

	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("csv file not found for job %s: %w", id, ErrPlacesNotFound)
		}

		return nil, err
	}

	defer func() {
		_ = f.Close()
	}()

	return parsePlaces(f)
}

// parsePlaces reads scraped results from a CSV stream. Rows without usable
// coordinates stay in the list with Located false, so the panel can show them
// without putting a pin on the map. Columns are resolved by header name so the
// parser tolerates reordering; the names mirror gmaps.Entry.CsvHeaders().
func parsePlaces(r io.Reader) ([]Place, error) {
	reader := csv.NewReader(r)
	reader.FieldsPerRecord = -1

	header, err := reader.Read()
	if err != nil {
		if err == io.EOF {
			return []Place{}, nil
		}

		return nil, err
	}

	col := make(map[string]int, len(header))
	for i, name := range header {
		col[name] = i
	}

	get := func(row []string, name string) string {
		idx, ok := col[name]
		if !ok || idx >= len(row) {
			return ""
		}

		return row[idx]
	}

	places := []Place{}

	for {
		row, err := reader.Read()
		if err == io.EOF {
			break
		}

		if err != nil {
			return nil, err
		}

		lat, errLat := strconv.ParseFloat(get(row, "latitude"), 64)
		lon, errLon := strconv.ParseFloat(get(row, "longitude"), 64)
		located := usableCoords(lat, lon, errLat, errLon)

		if !located {
			lat, lon = 0, 0
		}

		rating, _ := strconv.ParseFloat(get(row, "review_rating"), 64)
		if !finite(rating) {
			rating = 0
		}

		reviewCount, _ := strconv.Atoi(get(row, "review_count"))

		var addr completeAddress
		_ = json.Unmarshal([]byte(get(row, "complete_address")), &addr)

		places = append(places, Place{
			Title:        get(row, "title"),
			Address:      get(row, "address"),
			Latitude:     lat,
			Longitude:    lon,
			Link:         get(row, "link"),
			Category:     get(row, "category"),
			Phone:        get(row, "phone"),
			Website:      get(row, "website"),
			ReviewRating: rating,
			ReviewCount:  reviewCount,
			Emails:       get(row, "emails"),
			Borough:      addr.Borough,
			City:         addr.City,
			Located:      located,
			Owner:        ownerName(get(row, "owner")),
			Hours:        todayHours(get(row, "open_hours"), time.Now()),
		})
	}

	return dedupePlaces(places), nil
}

func dedupePlaces(places []Place) []Place {
	if len(places) < 2 {
		return places
	}

	order := make([]string, 0, len(places))
	byKey := make(map[string]Place, len(places))

	for _, place := range places {
		key := placeIdentity(place)
		current, seen := byKey[key]

		if !seen {
			order = append(order, key)
			byKey[key] = place

			continue
		}

		byKey[key] = mergePlace(current, place)
	}

	merged := make([]Place, 0, len(order))
	for _, key := range order {
		merged = append(merged, byKey[key])
	}

	return merged
}

func placeIdentity(p Place) string {
	if p.Link != "" {
		return "link:" + p.Link
	}

	return fmt.Sprintf("name:%s|%g|%g", p.Title, p.Latitude, p.Longitude)
}

func mergePlace(dst, src Place) Place {
	if !dst.Located && src.Located {
		dst.Latitude = src.Latitude
		dst.Longitude = src.Longitude
		dst.Located = true
	}

	if dst.Title == "" {
		dst.Title = src.Title
	}

	if dst.Address == "" {
		dst.Address = src.Address
	}

	if dst.Category == "" {
		dst.Category = src.Category
	}

	if dst.Phone == "" {
		dst.Phone = src.Phone
	}

	if dst.Website == "" {
		dst.Website = src.Website
	}

	if dst.Emails == "" {
		dst.Emails = src.Emails
	}

	if dst.Borough == "" {
		dst.Borough = src.Borough
	}

	if dst.City == "" {
		dst.City = src.City
	}

	if dst.Owner == "" {
		dst.Owner = src.Owner
	}

	if dst.Hours == "" {
		dst.Hours = src.Hours
	}

	if src.ReviewCount > dst.ReviewCount {
		dst.ReviewCount = src.ReviewCount
		dst.ReviewRating = src.ReviewRating
	} else if dst.ReviewRating == 0 && src.ReviewRating != 0 {
		dst.ReviewRating = src.ReviewRating
	}

	return dst
}

// finite reports whether f is a usable, real number (not NaN or ±Inf).
func finite(f float64) bool {
	return !math.IsNaN(f) && !math.IsInf(f, 0)
}

func usableCoords(lat, lon float64, errLat, errLon error) bool {
	if errLat != nil || errLon != nil {
		return false
	}

	if !finite(lat) || !finite(lon) {
		return false
	}

	if lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		return false
	}

	if lat == 0 && lon == 0 {
		return false
	}

	return true
}

func ownerName(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}

	var owner struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal([]byte(raw), &owner); err == nil {
		return strings.TrimSpace(owner.Name)
	}

	if strings.HasPrefix(raw, "{") {
		return ""
	}

	return raw
}

func todayHours(raw string, now time.Time) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "{}" || raw == "null" {
		return ""
	}

	var hours map[string][]string
	if err := json.Unmarshal([]byte(raw), &hours); err != nil {
		return ""
	}

	folded := make(map[string][]string, len(hours))
	for key, slots := range hours {
		folded[foldDay(key)] = slots
	}

	for _, name := range weekdayNames(now.Weekday()) {
		if slots, ok := folded[name]; ok {
			return formatSlots(slots)
		}
	}

	return ""
}

func weekdayNames(day time.Weekday) []string {
	switch day {
	case time.Monday:
		return []string{"monday", "segunda", "segunda-feira"}
	case time.Tuesday:
		return []string{"tuesday", "terca", "terca-feira"}
	case time.Wednesday:
		return []string{"wednesday", "quarta", "quarta-feira"}
	case time.Thursday:
		return []string{"thursday", "quinta", "quinta-feira"}
	case time.Friday:
		return []string{"friday", "sexta", "sexta-feira"}
	case time.Saturday:
		return []string{"saturday", "sabado", "sabado"}
	default:
		return []string{"sunday", "domingo"}
	}
}

func formatSlots(slots []string) string {
	var open []string
	closed := false

	for _, slot := range slots {
		slot = strings.TrimSpace(slot)
		if slot == "" {
			continue
		}

		folded := foldDay(slot)
		if folded == "fechado" || folded == "closed" || strings.HasPrefix(folded, "fechado") || strings.HasPrefix(folded, "closed") {
			closed = true
			continue
		}

		open = append(open, slot)
	}

	if len(open) == 0 {
		if closed {
			return "Fechado"
		}

		return ""
	}

	return strings.Join(open, ", ")
}

func foldDay(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	return strings.NewReplacer(
		"á", "a", "à", "a", "â", "a", "ã", "a",
		"é", "e", "ê", "e",
		"í", "i",
		"ó", "o", "ô", "o", "õ", "o",
		"ú", "u",
		"ç", "c",
	).Replace(s)
}
