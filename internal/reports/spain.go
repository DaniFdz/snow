package reports

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/DaniFdz/snow-cli/internal/httpcache"
)

func fetchPirineu365(ctx context.Context, client *httpcache.Client, stationID string) (Report, error) {
	u := fmt.Sprintf("https://api.pirineu365.cat/api/v1/web/stations/%s/report?days_offset=0&format=json&language=en", stationID)
	body, err := client.Get(ctx, u, nil, reportTTL)
	if err != nil {
		return Report{}, err
	}
	return parsePirineu365(body)
}

func parsePirineu365(body []byte) (Report, error) {
	var raw struct {
		Success bool `json:"success"`
		Data    struct {
			IsActive   bool   `json:"is_active"`
			IsWinter   *bool  `json:"is_winter"`
			IsOpen     bool   `json:"is_open"`
			OpenStatus string `json:"open_status"`
			Updated    string `json:"updated"`
			Kilometers struct {
				Display bool    `json:"display"`
				Open    float64 `json:"open"`
				Total   float64 `json:"total"`
			} `json:"kilometers"`
			Snow struct {
				Display bool   `json:"display"`
				Min     int    `json:"min"`
				Max     int    `json:"max"`
				Quality string `json:"quality"`
			} `json:"snow"`
			SkiSlopes struct {
				Display bool `json:"display"`
				Stats   struct {
					Open  int `json:"open"`
					Total int `json:"total"`
				} `json:"stats"`
			} `json:"skislopes"`
			SkiLifts struct {
				Display bool `json:"display"`
				Stats   struct {
					Open  int `json:"open"`
					Total int `json:"total"`
				} `json:"stats"`
			} `json:"skilifts"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return Report{}, err
	}
	if !raw.Success {
		return Report{State: StateNoReport, Note: "api returned success=false"}, nil
	}
	d := raw.Data
	if d.IsWinter != nil && !*d.IsWinter {
		return Report{State: StateNoReport, UpdatedAt: d.Updated, Note: "off-season (is_winter=false)"}, nil
	}
	status := strings.ToLower(strings.TrimSpace(d.OpenStatus))
	if status == "" {
		return Report{State: StateNoReport, UpdatedAt: d.Updated, Note: "empty open_status"}, nil
	}
	rep := Report{
		State:     StateClosed,
		UpdatedAt: d.Updated,
	}
	if d.IsOpen || status == "open" {
		rep.State = StateOpen
	}
	if d.Snow.Display && (d.Snow.Max > 0 || d.Snow.Min > 0) {
		rep.DepthBaseCM = intPtr(d.Snow.Min)
		rep.DepthTopCM = intPtr(d.Snow.Max)
		rep.SnowQuality = strings.TrimSpace(d.Snow.Quality)
	}
	if d.Kilometers.Display {
		rep.OpenKM = floatPtr(round1(d.Kilometers.Open))
		if d.Kilometers.Total > 0 {
			rep.TotalKM = floatPtr(round1(d.Kilometers.Total))
		}
	}
	if d.SkiSlopes.Display {
		rep.OpenPistes = intPtr(d.SkiSlopes.Stats.Open)
		if d.SkiSlopes.Stats.Total > 0 {
			rep.TotalPistes = intPtr(d.SkiSlopes.Stats.Total)
		}
	}
	if d.SkiLifts.Display {
		rep.OpenLifts = intPtr(d.SkiLifts.Stats.Open)
		if d.SkiLifts.Stats.Total > 0 {
			rep.TotalLifts = intPtr(d.SkiLifts.Stats.Total)
		}
	}
	return rep, nil
}

const (
	baqueiraSummaryURL   = "https://www.baqueira.es/bb-content/headless/spotlio/summary"
	baqueiraBaseSensorID = "240d9920-da4d-11eb-b19b-6d4a576cf746" // Baqueira 1800
	baqueiraTopSensorID  = "4bcafe10-722e-11ed-a14f-db76d78fe0ec" // Baciver
)

func fetchBaqueira(ctx context.Context, client *httpcache.Client) (Report, error) {
	sumBody, err := client.Get(ctx, baqueiraSummaryURL, nil, reportTTL)
	if err != nil {
		return Report{}, err
	}
	var baseBody, topBody []byte
	if b, err := client.Get(ctx, "https://www.baqueira.es/bb-content/headless/meteo/sensor/"+baqueiraBaseSensorID, nil, reportTTL); err == nil {
		baseBody = b
	}
	if b, err := client.Get(ctx, "https://www.baqueira.es/bb-content/headless/meteo/sensor/"+baqueiraTopSensorID, nil, reportTTL); err == nil {
		topBody = b
	}
	return parseBaqueira(sumBody, baseBody, topBody)
}

func parseBaqueira(sumBody, baseSensorBody, topSensorBody []byte) (Report, error) {
	var sum struct {
		Totals *struct {
			Kilometros *struct {
				Open  *float64 `json:"open"`
				Total *float64 `json:"total"`
			} `json:"kilometros"`
			Pistas *struct {
				Open  *int `json:"open"`
				Total *int `json:"total"`
			} `json:"pistas"`
			Remontes *struct {
				Open  *int `json:"open"`
				Total *int `json:"total"`
			} `json:"remontes"`
		} `json:"totals"`
	}
	if err := json.Unmarshal(sumBody, &sum); err != nil {
		return Report{}, err
	}
	if sum.Totals == nil || (sum.Totals.Kilometros == nil && sum.Totals.Pistas == nil && sum.Totals.Remontes == nil) {
		return Report{State: StateNoReport, Note: "empty summary"}, nil
	}
	t := sum.Totals
	rep := Report{State: StateClosed}
	if t.Kilometros != nil {
		if t.Kilometros.Open != nil {
			rep.OpenKM = floatPtr(round1(*t.Kilometros.Open))
			if *t.Kilometros.Open > 0 {
				rep.State = StateOpen
			}
		}
		if t.Kilometros.Total != nil {
			rep.TotalKM = floatPtr(round1(*t.Kilometros.Total))
		}
	}
	if t.Pistas != nil {
		if t.Pistas.Open != nil {
			rep.OpenPistes = intPtr(*t.Pistas.Open)
			if *t.Pistas.Open > 0 {
				rep.State = StateOpen
			}
		}
		if t.Pistas.Total != nil {
			rep.TotalPistes = intPtr(*t.Pistas.Total)
		}
	}
	if t.Remontes != nil {
		if t.Remontes.Open != nil {
			rep.OpenLifts = intPtr(*t.Remontes.Open)
			if *t.Remontes.Open > 0 {
				rep.State = StateOpen
			}
		}
		if t.Remontes.Total != nil {
			rep.TotalLifts = intPtr(*t.Remontes.Total)
		}
	}
	if rep.OpenKM == nil && rep.OpenPistes == nil && rep.OpenLifts == nil {
		return Report{State: StateNoReport, Note: "empty summary"}, nil
	}

	parseSensor := func(b []byte) (depth *int, newSnow *int, quality string, updated string) {
		if len(b) == 0 {
			return nil, nil, "", ""
		}
		var s struct {
			Sensor struct {
				SnowThickness string `json:"snowThickness"`
				SnowNew       string `json:"snowNew"`
				SnowType      string `json:"snowType"`
				LastUpdate    string `json:"last_update"`
			} `json:"sensor"`
		}
		if json.Unmarshal(b, &s) != nil {
			return nil, nil, "", ""
		}
		depth = parseOptInt(s.Sensor.SnowThickness)
		newSnow = parseOptInt(s.Sensor.SnowNew)
		quality = strings.TrimSpace(s.Sensor.SnowType)
		if ts, err := strconv.ParseInt(s.Sensor.LastUpdate, 10, 64); err == nil && ts > 0 {
			updated = time.Unix(ts, 0).UTC().Format("2006-01-02 15:04Z")
		}
		return depth, newSnow, quality, updated
	}

	baseD, baseNew, qual, upd := parseSensor(baseSensorBody)
	topD, topNew, _, upd2 := parseSensor(topSensorBody)
	if upd != "" {
		rep.UpdatedAt = upd
	} else if upd2 != "" {
		rep.UpdatedAt = upd2
	}
	if rep.State == StateOpen || (baseD != nil && *baseD > 0) || (topD != nil && *topD > 0) {
		rep.DepthBaseCM = baseD
		rep.DepthTopCM = topD
		if qual != "" {
			rep.SnowQuality = qual
		}
		if topNew != nil && *topNew > 0 {
			rep.RecentSnowCM = topNew
		} else if baseNew != nil && *baseNew > 0 {
			rep.RecentSnowCM = baseNew
		}
	}
	return rep, nil
}

func fetchCandanchu(ctx context.Context, client *httpcache.Client) (Report, error) {
	body, err := client.Get(ctx, "https://candanchu.com/data/estado.json", nil, reportTTL)
	if err != nil {
		return Report{}, err
	}
	return parseCandanchu(body)
}

func parseCandanchu(body []byte) (Report, error) {
	var raw struct {
		Estacion         string `json:"estacion"`
		AperturaPrevista string `json:"apertura_prevista"`
		Emitido          string `json:"emitido"`
		FechaParte       string `json:"fecha_parte"`
		Resumen          struct {
			PistasAbiertas   int     `json:"pistas_abiertas"`
			PistasTotales    int     `json:"pistas_totales"`
			RemontesAbiertos int     `json:"remontes_abiertos"`
			RemontesTotales  int     `json:"remontes_totales"`
			KMEsquiables     float64 `json:"km_esquiables"`
			KMTotales        float64 `json:"km_totales"`
			EspesorMinCM     int     `json:"espesor_min_cm"`
			EspesorMaxCM     int     `json:"espesor_max_cm"`
			CalidadNieve     string  `json:"calidad_nieve"`
			NieveUlt24CM     int     `json:"nieve_ult24_cm"`
		} `json:"resumen"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return Report{}, err
	}
	state := strings.ToLower(strings.TrimSpace(raw.Estacion))
	if state == "" {
		return Report{State: StateNoReport}, nil
	}
	rep := Report{
		State:     StateClosed,
		UpdatedAt: strings.TrimSpace(raw.Emitido),
	}
	if state == "abierta" {
		rep.State = StateOpen
		rep.DepthBaseCM = intPtr(raw.Resumen.EspesorMinCM)
		rep.DepthTopCM = intPtr(raw.Resumen.EspesorMaxCM)
		rep.OpenKM = floatPtr(round1(raw.Resumen.KMEsquiables))
		rep.TotalKM = floatPtr(round1(raw.Resumen.KMTotales))
		rep.OpenPistes = intPtr(raw.Resumen.PistasAbiertas)
		rep.TotalPistes = intPtr(raw.Resumen.PistasTotales)
		rep.OpenLifts = intPtr(raw.Resumen.RemontesAbiertos)
		rep.TotalLifts = intPtr(raw.Resumen.RemontesTotales)
		rep.RecentSnowCM = intPtr(raw.Resumen.NieveUlt24CM)
		rep.SnowQuality = strings.TrimSpace(raw.Resumen.CalidadNieve)
	} else if raw.AperturaPrevista != "" {
		rep.Note = "planned opening " + raw.AperturaPrevista
	}
	return rep, nil
}

func fetchAstun(ctx context.Context, client *httpcache.Client) (Report, error) {
	body, err := client.Get(ctx, "https://candanchu.com/api/parte", nil, reportTTL)
	if err != nil {
		return Report{}, err
	}
	return parseAstun(body)
}

func parseAstun(body []byte) (Report, error) {
	var raw struct {
		Parte struct {
			Astun struct {
				Resumen struct {
					Fecha struct {
						Parte string `json:"parte"`
					} `json:"fecha"`
					Tipo struct {
						ID string `json:"id"`
					} `json:"tipo"`
					EstadoEstacion struct {
						ID     string `json:"id"`
						Nombre string `json:"nombre"`
					} `json:"estado_estacion"`
					Pistas struct {
						Abiertas string `json:"abiertas"`
						Totales  string `json:"totales"`
					} `json:"pistas"`
					Remontes struct {
						Abiertos string `json:"abiertos"`
						Totales  string `json:"totales"`
					} `json:"remontes"`
					KMEsquiables struct {
						Abiertos string `json:"abiertos"`
						Totales  string `json:"totales"`
					} `json:"km_esquiables"`
					CalidadNieve struct {
						Nombre string `json:"nombre"`
					} `json:"calidad_nieve"`
					Precip24 struct {
						Valor string `json:"valor"`
					} `json:"precipitaciones_nieve_ult24"`
					Espesores struct {
						Minimo string `json:"minimo"`
						Maximo string `json:"maximo"`
					} `json:"espesores"`
					Observaciones string `json:"observaciones"`
				} `json:"resumen"`
			} `json:"astun"`
		} `json:"parte"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return Report{}, err
	}
	r := raw.Parte.Astun.Resumen
	if strings.TrimSpace(r.EstadoEstacion.ID) == "" && strings.TrimSpace(r.EstadoEstacion.Nombre) == "" {
		return Report{State: StateNoReport}, nil
	}
	rep := Report{
		State:     StateClosed,
		UpdatedAt: strings.TrimSpace(r.Fecha.Parte),
	}
	// tipo.id == "2" is a pre-opening forecast ("prevision"), not live open slopes.
	if r.Tipo.ID == "2" {
		rep.Note = "opening forecast only (not open yet)"
		return rep, nil
	}
	if r.EstadoEstacion.ID == "1" || strings.EqualFold(strings.TrimSpace(r.EstadoEstacion.Nombre), "abierta") {
		rep.State = StateOpen
		rep.DepthBaseCM = parseOptInt(r.Espesores.Minimo)
		rep.DepthTopCM = parseOptInt(r.Espesores.Maximo)
		rep.OpenKM = parseOptFloat(r.KMEsquiables.Abiertos)
		rep.TotalKM = parseOptFloat(r.KMEsquiables.Totales)
		rep.OpenPistes = parseOptInt(r.Pistas.Abiertas)
		rep.TotalPistes = parseOptInt(r.Pistas.Totales)
		rep.OpenLifts = parseOptInt(r.Remontes.Abiertos)
		rep.TotalLifts = parseOptInt(r.Remontes.Totales)
		rep.RecentSnowCM = parseOptInt(r.Precip24.Valor)
		if q := strings.TrimSpace(r.CalidadNieve.Nombre); q != "" && q != "-" {
			rep.SnowQuality = q
		}
	}
	return rep, nil
}

func fetchSierraNevada(ctx context.Context, client *httpcache.Client) (Report, error) {
	body, err := client.Get(ctx, "https://umb.sierranevada.es/umbraco/api/parte/previsiones", nil, reportTTL)
	if err != nil {
		return Report{}, err
	}
	return parseSierraNevada(body)
}

func parseSierraNevada(body []byte) (Report, error) {
	var raw struct {
		Partes []struct {
			Name  string `json:"Name"`
			Parte struct {
				ParteNieve struct {
					General struct {
						Fecha string `json:"fecha"`
						Hora  string `json:"hora"`
					} `json:"general"`
					EstadoEstacion string `json:"estadoestacion"`
					Nieve          struct {
						EspesorMinimo string `json:"espesorminimo"`
						EspesorMaximo string `json:"espesormaximo"`
						CalidadNieve  string `json:"calidadnieve"`
					} `json:"nieve"`
					Pistas struct {
						TotalPistasAbiertas  string `json:"@totalpistasabiertas"`
						AbiertasTotal        string `json:"@abiertas"`
						NumKilometros        string `json:"@numkilometros"`
						KilometrosEsquiables string `json:"@kilometrosesquiables"`
					} `json:"pistas"`
					Remontes struct {
						TotalRemontesAbiertos string `json:"@totalremontesabiertos"`
						AbiertosTotal         string `json:"@abiertos"`
					} `json:"remontes"`
				} `json:"partenieve"`
			} `json:"Parte"`
		} `json:"Partes"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return Report{}, err
	}
	if len(raw.Partes) == 0 {
		return Report{State: StateNoReport, Note: "empty partes"}, nil
	}
	chosenIdx := -1
	for i, p := range raw.Partes {
		if strings.EqualFold(strings.TrimSpace(p.Name), "hoy") {
			chosenIdx = i
			break
		}
	}
	if chosenIdx < 0 {
		return Report{State: StateNoReport, Note: "no live report (forecast only)"}, nil
	}
	pn := raw.Partes[chosenIdx].Parte.ParteNieve
	estado := strings.TrimSpace(pn.EstadoEstacion)
	if estado == "" {
		return Report{State: StateNoReport, UpdatedAt: strings.TrimSpace(pn.General.Fecha + " " + pn.General.Hora), Note: "missing estadoestacion"}, nil
	}
	rep := Report{
		State:     StateClosed,
		UpdatedAt: strings.TrimSpace(pn.General.Fecha + " " + pn.General.Hora),
	}
	openPistes := parseOptInt(pn.Pistas.TotalPistasAbiertas)
	openLifts := parseOptInt(pn.Remontes.TotalRemontesAbiertos)
	if strings.EqualFold(estado, "abierta") &&
		((openPistes != nil && *openPistes > 0) || (openLifts != nil && *openLifts > 0)) {
		rep.State = StateOpen
	}
	rep.TotalPistes = parseOptInt(pn.Pistas.AbiertasTotal)
	rep.TotalLifts = parseOptInt(pn.Remontes.AbiertosTotal)
	rep.TotalKM = parseOptFloat(pn.Pistas.NumKilometros)
	if rep.State == StateOpen {
		rep.OpenPistes = openPistes
		rep.OpenLifts = openLifts
		if km := parseDistanceKM(pn.Pistas.KilometrosEsquiables); km != nil {
			rep.OpenKM = km
		}
	}

	// Upstream uses 9999 as sentinel for missing minimum snow depth.
	minD := parseOptInt(pn.Nieve.EspesorMinimo)
	maxD := parseOptInt(pn.Nieve.EspesorMaximo)
	if minD != nil && maxD != nil && *minD < 9000 && *maxD >= *minD && (*maxD > 0 || rep.State == StateOpen) {
		rep.DepthBaseCM = minD
		rep.DepthTopCM = maxD
	}
	if q := strings.TrimSpace(pn.Nieve.CalidadNieve); q != "" && !strings.EqualFold(q, "cerrada") {
		rep.SnowQuality = q
	}
	return rep, nil
}

func parseDistanceKM(s string) *float64 {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" || s == "-" {
		return nil
	}
	isMeters := strings.HasSuffix(s, " m") || (strings.HasSuffix(s, "m") && !strings.HasSuffix(s, "km"))
	cleaned := strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(s, "km"), "m"))
	v := parseOptFloat(cleaned)
	if v == nil {
		return nil
	}
	if isMeters {
		return floatPtr(round1(*v / 1000.0))
	}
	return floatPtr(round1(*v))
}

var (
	reAramonStat   = regexp.MustCompile(`(?s)item-stats__value"[^>]*>([^<]*)</p>.*?item-stats__label"[^>]*>([^<]*)</p>`)
	reAramonIssued = regexp.MustCompile(`Emitido a las [^<]+`)
)

func fetchAramon(ctx context.Context, client *httpcache.Client, slug string) (Report, error) {
	u := fmt.Sprintf("https://www.aramon.com/%s/partes/parteNieve", slug)
	body, err := client.Get(ctx, u, nil, reportTTL)
	if err != nil {
		return Report{}, err
	}
	return parseAramon(string(body)), nil
}

func parseAramon(html string) Report {
	rep := Report{State: StateNoReport}
	if m := reAramonIssued.FindString(html); m != "" {
		rep.UpdatedAt = strings.TrimSpace(m)
	}
	lower := strings.ToLower(html)
	closedBanner := strings.Contains(lower, "estación cerrada") || strings.Contains(lower, "estacion cerrada")
	openBanner := strings.Contains(lower, "estación abierta") || strings.Contains(lower, "estacion abierta")

	stats := make(map[string]string)
	for _, m := range reAramonStat.FindAllStringSubmatch(html, -1) {
		val := strings.TrimSpace(m[1])
		label := strings.ToLower(strings.TrimSpace(m[2]))
		if _, exists := stats[label]; !exists {
			stats[label] = val
		}
	}

	if openBanner {
		rep.State = StateOpen
	} else if closedBanner {
		rep.State = StateClosed
	}

	if v := stats["kilómetros esquiables"]; v != "" {
		if m := reFloatFirst.FindString(v); m != "" {
			if km := parseOptFloat(m); km != nil {
				rep.OpenKM = km
				if !closedBanner && !openBanner && *km > 0 {
					rep.State = StateOpen
				}
			}
		}
	}
	if v := stats["remontes abiertos"]; v != "" {
		if m := reIntFirst.FindString(v); m != "" {
			rep.OpenLifts = parseOptInt(m)
		}
	}
	if v := stats["pistas abiertas"]; v != "" {
		if m := reIntFirst.FindString(v); m != "" {
			rep.OpenPistes = parseOptInt(m)
		}
	}
	if v := stats["espesor de nieve"]; v != "" {
		parts := strings.Split(v, "/")
		if len(parts) == 2 {
			minD := parseOptInt(reIntFirst.FindString(parts[0]))
			maxD := parseOptInt(reIntFirst.FindString(parts[1]))
			if minD != nil && maxD != nil && (*maxD > 0 || rep.State == StateOpen) {
				rep.DepthBaseCM = minD
				rep.DepthTopCM = maxD
			}
		}
	}
	return rep
}
