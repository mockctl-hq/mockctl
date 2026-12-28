package runtime

import (
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
)

const earthRadiusKm = 6371.0

// ApplySpatialFilter processes ?_near= and ?_bbox= query parameters on stateful collections (RFC 6.281).
func ApplySpatialFilter(records []map[string]any, query url.Values) []map[string]any {
	nearParam := query.Get("_near")
	if nearParam == "" {
		nearParam = query.Get("near")
	}
	bboxParam := query.Get("_bbox")
	if bboxParam == "" {
		bboxParam = query.Get("bbox")
	}

	if nearParam == "" && bboxParam == "" {
		return records
	}

	latProp := query.Get("_lat_prop")
	lngProp := query.Get("_lng_prop")

	if nearParam != "" {
		parts := strings.Split(nearParam, ",")
		if len(parts) >= 3 {
			targetLat, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
			targetLng, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
			radiusKm, err3 := strconv.ParseFloat(strings.TrimSpace(parts[2]), 64)

			if err1 == nil && err2 == nil && err3 == nil {
				type matchedRecord struct {
					doc      map[string]any
					distance float64
				}
				var matched []matchedRecord

				for _, doc := range records {
					lat, lng, ok := extractCoordinates(doc, latProp, lngProp)
					if !ok {
						continue
					}
					dist := haversineDistance(targetLat, targetLng, lat, lng)
					if dist <= radiusKm {
						cloned := make(map[string]any, len(doc)+1)
						for k, v := range doc {
							cloned[k] = v
						}
						cloned["_distance_km"] = math.Round(dist*100) / 100
						matched = append(matched, matchedRecord{
							doc:      cloned,
							distance: dist,
						})
					}
				}

				sort.SliceStable(matched, func(i, j int) bool {
					return matched[i].distance < matched[j].distance
				})

				res := make([]map[string]any, len(matched))
				for i, m := range matched {
					res[i] = m.doc
				}
				if bboxParam == "" {
					return res
				}
				records = res
			}
		}
	}

	if bboxParam != "" {
		parts := strings.Split(bboxParam, ",")
		if len(parts) >= 4 {
			minLng, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
			minLat, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
			maxLng, err3 := strconv.ParseFloat(strings.TrimSpace(parts[2]), 64)
			maxLat, err4 := strconv.ParseFloat(strings.TrimSpace(parts[3]), 64)

			if err1 == nil && err2 == nil && err3 == nil && err4 == nil {
				var res []map[string]any
				for _, doc := range records {
					lat, lng, ok := extractCoordinates(doc, latProp, lngProp)
					if !ok {
						continue
					}
					if lat >= minLat && lat <= maxLat && lng >= minLng && lng <= maxLng {
						res = append(res, doc)
					}
				}
				return res
			}
		}
	}

	return records
}

func extractCoordinates(doc map[string]any, latProp, lngProp string) (float64, float64, bool) {
	var latVal, lngVal any
	if latProp != "" {
		latVal = doc[latProp]
	} else {
		for _, k := range []string{"lat", "latitude", "coord_lat", "geo_lat"} {
			if v, ok := doc[k]; ok {
				latVal = v
				break
			}
		}
	}

	if lngProp != "" {
		lngVal = doc[lngProp]
	} else {
		for _, k := range []string{"lng", "lon", "longitude", "coord_lng", "geo_lng"} {
			if v, ok := doc[k]; ok {
				lngVal = v
				break
			}
		}
	}

	if latVal == nil || lngVal == nil {
		return 0, 0, false
	}

	lat, ok1 := toFloat(latVal)
	lng, ok2 := toFloat(lngVal)
	return lat, lng, ok1 && ok2
}

func haversineDistance(lat1, lon1, lat2, lon2 float64) float64 {
	dLat := (lat2 - lat1) * (math.Pi / 180.0)
	dLon := (lon2 - lon1) * (math.Pi / 180.0)

	rLat1 := lat1 * (math.Pi / 180.0)
	rLat2 := lat2 * (math.Pi / 180.0)

	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(rLat1)*math.Cos(rLat2)*math.Sin(dLon/2)*math.Sin(dLon/2)
	c := 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))

	return earthRadiusKm * c
}
