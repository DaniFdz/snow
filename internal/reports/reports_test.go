package reports

import "testing"

func TestParseNPyNullLengthsAndTieBreak(t *testing.T) {
	openPayload := []byte(`{
		"openingStatus": true,
		"updatedAt": 1796118032133,
		"snowInfo": [
			{"altitudeInMeter": 1680, "depthInCm": 30, "lastSnowFall": {"depthInCm": 10, "date": 1795737600000}},
			{"altitudeInMeter": 2500, "depthInCm": 40, "lastSnowFall": {"depthInCm": 15, "date": 1795737600000}}
		],
		"lifts": {"overall": {"total": 9, "opened": 2}},
		"alpineSkiTrails": {
			"overall": {"total": 3, "opened": 2},
			"list": [
				{"status": "OPEN", "lengthInMeters": 1200},
				{"status": "OPEN", "lengthInMeters": 1800},
				{"status": "CLOSED", "lengthInMeters": null}
			]
		}
	}`)
	rep, err := parseNPy(openPayload)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if rep.State != StateOpen || *rep.DepthBaseCM != 30 || *rep.DepthTopCM != 40 || *rep.OpenKM != 3.0 || *rep.OpenLifts != 2 {
		t.Fatalf("unexpected open report: %+v", rep)
	}
	if rep.TotalKM != nil {
		t.Fatalf("partial trail lengths must leave TotalKM nil so catalog km is preserved, got %v", *rep.TotalKM)
	}
	if rep.RecentSnowCM == nil || *rep.RecentSnowCM != 15 {
		t.Fatalf("same-date lastSnowFall tie must pick max depth (15), got %v", rep.RecentSnowCM)
	}

	noLengths := []byte(`{
		"openingStatus": false,
		"snowInfo": [],
		"lifts": {"overall": null},
		"alpineSkiTrails": {"list": [{"status": "CLOSED", "lengthInMeters": null}]}
	}`)
	rep, err = parseNPy(noLengths)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if rep.State != StateClosed || rep.OpenKM != nil || rep.TotalKM != nil || rep.OpenLifts != nil {
		t.Fatalf("expected nil km/lifts, got %+v", rep)
	}
}

func TestParsePirineu365StatesAndHiddenCounts(t *testing.T) {
	closedPreSeason := []byte(`{
		"success": true,
		"data": {
			"is_active": false,
			"is_winter": true,
			"is_open": false,
			"open_status": "closed",
			"updated": "01/12/2026 10:45",
			"kilometers": {"display": false, "open": 0, "total": 0},
			"snow": {"display": true, "min": 0, "max": 0, "quality": ""}
		}
	}`)
	rep, err := parsePirineu365(closedPreSeason)
	if err != nil || rep.State != StateClosed || rep.DepthBaseCM != nil || rep.OpenKM != nil {
		t.Fatalf("unexpected pre-season closed: %+v err=%v", rep, err)
	}

	openHidden := []byte(`{
		"success": true,
		"data": {
			"is_active": true,
			"is_winter": true,
			"is_open": true,
			"open_status": "open",
			"kilometers": {"display": false, "open": 0, "total": 0},
			"snow": {"display": true, "min": 0, "max": 0},
			"skislopes": {"display": false, "stats": {"open": 0, "total": 0}}
		}
	}`)
	rep, err = parsePirineu365(openHidden)
	if err != nil || rep.State != StateOpen || rep.OpenKM != nil || rep.OpenPistes != nil || rep.DepthBaseCM != nil {
		t.Fatalf("hidden open counts must remain nil, got %+v", rep)
	}

	activeEmptyStatus := []byte(`{"success": true, "data": {"is_active": true, "is_winter": true, "open_status": ""}}`)
	if rep, err := parsePirineu365(activeEmptyStatus); err != nil || rep.State != StateNoReport {
		t.Fatalf("empty status must be no_report even when is_active=true, got %+v", rep)
	}

	summer := []byte(`{"success": true, "data": {"is_active": true, "is_winter": false, "is_open": true, "open_status": "open"}}`)
	if rep, err := parsePirineu365(summer); err != nil || rep.State != StateNoReport {
		t.Fatalf("is_winter=false must be no_report, got %+v", rep)
	}
}

func TestParseBaqueiraEmptyPayload(t *testing.T) {
	rep, err := parseBaqueira([]byte(`{}`), nil, nil)
	if err != nil || rep.State != StateNoReport {
		t.Fatalf("empty Baqueira payload must be no_report, got %+v err=%v", rep, err)
	}
}

func TestParseAstunForecastNotReportedAsOpen(t *testing.T) {
	preOpeningForecast := []byte(`{
		"parte": {
			"astun": {
				"resumen": {
					"fecha": {"parte": "30/11/2026 8:37:05"},
					"tipo": {"id": "2"},
					"estado_estacion": {"id": "1", "nombre": "Abierta"},
					"km_esquiables": {"abiertos": "21", "totales": "50,5"},
					"espesores": {"minimo": "50", "maximo": "60"}
				}
			}
		}
	}`)
	rep, err := parseAstun(preOpeningForecast)
	if err != nil || rep.State != StateClosed || rep.OpenKM != nil || rep.DepthBaseCM != nil {
		t.Fatalf("tipo.id=2 pre-opening forecast must not report open, got %+v", rep)
	}

	liveOpen := []byte(`{
		"parte": {
			"astun": {
				"resumen": {
					"fecha": {"parte": "05/12/2026 9:00:00"},
					"tipo": {"id": "1"},
					"estado_estacion": {"id": "1", "nombre": "Abierta"},
					"km_esquiables": {"abiertos": "21,5", "totales": "50,5"},
					"espesores": {"minimo": "50", "maximo": "60"}
				}
			}
		}
	}`)
	rep, err = parseAstun(liveOpen)
	if err != nil || rep.State != StateOpen || *rep.OpenKM != 21.5 || *rep.DepthBaseCM != 50 || *rep.DepthTopCM != 60 {
		t.Fatalf("unexpected live astun report: %+v", rep)
	}
}

func TestParseSierraNevadaSentinelAndHoyRequired(t *testing.T) {
	payload := []byte(`{
		"Partes": [{
			"Name": "Hoy",
			"Parte": {
				"partenieve": {
					"general": {"fecha": "01/12/2026", "hora": "09:00"},
					"estadoestacion": "Abierta",
					"nieve": {"espesorminimo": "9999", "espesormaximo": "0", "calidadnieve": "CERRADA   "},
					"pistas": {"@totalpistasabiertas": "2", "@abiertas": "139", "@numkilometros": "112.54", "@kilometrosesquiables": "334 m"},
					"remontes": {"@totalremontesabiertos": "4", "@abiertos": "21"}
				}
			}
		}]
	}`)
	rep, err := parseSierraNevada(payload)
	if err != nil || rep.State != StateOpen || rep.DepthBaseCM != nil || *rep.OpenKM != 0.3 {
		t.Fatalf("unexpected sierra nevada report: %+v err=%v", rep, err)
	}

	forecastOnly := []byte(`{"Partes": [{"Name": "Previsión", "Parte": {"partenieve": {"estadoestacion": "Prevision"}}}]}`)
	if rep, err := parseSierraNevada(forecastOnly); err != nil || rep.State != StateNoReport {
		t.Fatalf("forecast-only Sierra Nevada must be no_report, got %+v", rep)
	}
}

func TestParseAramonBannerPrecedence(t *testing.T) {
	closedWithStrayKM := `
		<p class="item-stats__value">1,2</p><p class="item-stats__label">Kilómetros esquiables</p>
		<p class="item-stats__value">0/0</p><p class="item-stats__label">Espesor de nieve</p>
		<p>Estación cerrada</p>
	`
	rep := parseAramon(closedWithStrayKM)
	if rep.State != StateClosed || rep.DepthBaseCM != nil {
		t.Fatalf("closed banner must win over stray km, got %+v", rep)
	}

	emptyHTML := `<p class="item-stats__value"></p><p class="item-stats__label">Kilómetros esquiables</p>`
	if rep := parseAramon(emptyHTML); rep.State != StateNoReport {
		t.Fatalf("expected no_report, got %+v", rep)
	}
}

func TestParseGrandvaliraSummerLivignoBormio(t *testing.T) {
	summerGV := `
		<span>Last update: Mon, 01/08/2026 - 10:00</span>
		<span aria-label="Skiable kilometers"><svg><path/></svg><span class="badge__internal-text">0/215</span></span>
		<progress id="slopes-progress" max="142" value="0"> 0 / 142 </progress>
		<progress id="facilities-progress" max="3" value="2"> 2 / 3 </progress>
	`
	if rep := parseGrandvalira(summerGV); rep.State != StateClosed {
		t.Fatalf("summer open gondola with 0 ski slopes must remain closed, got %+v", rep)
	}

	livHTML := `
		<div class="snow-data-row"><div><p class="label">Snow in altitude</p></div><div><p class="data">38 cm</p></div></div>
		<div class="snow-data-row"><div><p class="label">Snow in the village</p></div><div><p class="data">20 cm</p></div></div>
		<div class="snow-data-row"><div><p class="label">Last snowfall 26.11.2026</p></div><div><p class="data"></p></div></div>
		<div class="snow-data-row"><div><p class="label">Fresh snow height</p></div><div><p class="data"></p></div></div>
		<div class="snow-data-row"><div><p class="label">Alpine skiing km</p></div><div><p class="data">75 km</p></div></div>
	`
	if rep := parseLivigno(livHTML); rep.State != StateOpen || *rep.DepthBaseCM != 20 || *rep.DepthTopCM != 38 || *rep.OpenKM != 75 || rep.RecentSnowCM != nil {
		t.Fatalf("unexpected livigno report: %+v", rep)
	}

	bormioHTML := `
		<span class="gp-impianti-counter" data-source="api">0/12</span>
		<table>
			<tr><td>#1 - 12 November </td><td> 20 cm</td><td> 05 cm</td><td> 00 cm</td></tr>
			<tr><td>#2 - 22 November </td><td> 10 cm</td><td> 15 cm</td><td> 05 cm</td></tr>
			<tr><td>#3 - 26 November </td><td> 0 cm</td><td> 0 cm</td><td> 0 cm</td></tr>
		</table>
		<table>
			<tr><td>#1 - 17 November 2025</td><td> 45 cm</td><td> 30 cm</td><td> 10 cm</td></tr>
		</table>
	`
	rep := parseBormio(bormioHTML)
	if rep.State != StateClosed || *rep.OpenLifts != 0 || *rep.TotalLifts != 12 || rep.LastSnowDate != "22 November" || *rep.RecentSnowCM != 15 {
		t.Fatalf("unexpected bormio report: %+v", rep)
	}
}

func TestParseLumiplanZonesLiftsAndDepthsOnly(t *testing.T) {
	openBulletin := `
		<span class="intro_maj">Mis à jour le 03/12/2026 à 11:18</span>
		<div class="meteo_card"><div class="bloc_title"><h2 class="bloc_title_text">Grande Motte</h2><h2>- 3032 m</h2></div>
		<div class="meteo_matin"><img class="image_weather" src="image/meteo/image_neige.svg"><span class="text">180 cm</span><span class="subtext">Douce</span></div>
		<div class="meteo_matin"><img class="image_weather" src="image/meteo/calendrier_neige.svg"><span class="text">4 cm</span><span class="text_italic">26/11/2026</span></div></div>
		<div class="meteo_card"><div class="bloc_title"><h2 class="bloc_title_text">Tignes Lac</h2><h2>- 2100 m</h2></div>
		<div class="meteo_matin"><img class="image_weather" src="image/meteo/image_neige.svg"><span class="text">80 cm</span><span class="subtext">Douce</span></div>
		<div class="meteo_matin"><img class="image_weather" src="image/meteo/calendrier_neige.svg"><span class="text">2 cm</span><span class="text_italic">26/11/2026</span></div></div>
		<div class="meteo_card"><div class="bloc_title"><h2 class="bloc_title_text">Flégère</h2><h2>- 2385 m</h2></div>
		<div class="meteo_matin"><img class="image_weather" src="image/meteo/image_neige.svg"><span class="text">120 cm</span><span class="subtext">Fraîche</span></div>
		<div class="meteo_matin"><img class="image_weather" src="image/meteo/calendrier_neige.svg"><span class="text">1 cm</span><span class="text_italic">30/11/2026</span></div></div>
		<div class="meteo_card"><div class="bloc_title"><h2 class="bloc_title_text">GRANDE MOTTE</h2></div>
		<div class="POI_title"><div class="title">Remontées Mécaniques</div></div>
		<div class="liaisons">
			<div class="POI_info"><img src="image/etats/lp_runway_trail_opened.svg"></div>
			<div class="POI_info"><img src="image/etats/lp_runway_trail_closed.svg"></div>
		</div>
		<div class="POI_title"><div class="title">Pistes et activités</div></div>
		<div class="liaisons">
			<div class="POI_info"><img src="image/type/DOWNHILL_SKIING_BLUE.svg"><img src="image/etats/lp_runway_trail_opened.svg"></div>
			<div class="POI_info"><img src="image/type/DOWNHILL_SKIING_RED.svg"><img src="image/etats/lp_runway_trail_closed.svg"></div>
			<div class="POI_info"><img src="image/type/FUN_ZONE.svg"><img src="image/etats/lp_runway_trail_opened.svg"></div>
		</div></div>
	`
	rep := parseLumiplan(openBulletin)
	if rep.State != StateOpen || rep.UpdatedAt != "03/12/2026 11:18" {
		t.Fatalf("unexpected lumiplan state/updated: %+v", rep)
	}
	if *rep.DepthBaseCM != 80 || *rep.DepthTopCM != 180 || *rep.RecentSnowCM != 1 || rep.LastSnowDate != "30/11/2026" || rep.SnowQuality != "Douce" {
		t.Fatalf("unexpected lumiplan snow fields: %+v", rep)
	}
	if *rep.OpenLifts != 1 || *rep.TotalLifts != 2 || *rep.OpenPistes != 1 || *rep.TotalPistes != 2 {
		t.Fatalf("fun zones must not count as pistes, got %+v", rep)
	}

	depthsOnly := `
		<span class="intro_maj">Mis à jour le 03/12/2026 à 11:17</span>
		<div class="meteo_card"><div class="bloc_title"><h2 class="bloc_title_text">Les Angles</h2><h2>- 1600 m</h2></div>
		<div class="meteo_matin"><img src="image/meteo/image_neige.svg"><span class="text">80 cm</span><span class="subtext">Fraîche</span></div>
		<div class="meteo_matin"><img src="image/meteo/calendrier_neige.svg"><span class="text">20 cm</span><span class="text_italic">02/04/2026</span></div></div>
	`
	rep = parseLumiplan(depthsOnly)
	if rep.State != StateNoReport || rep.DepthTopCM == nil || rep.Note != "snow depths only; opening data not published" {
		t.Fatalf("depth-only bulletin must stay no_report, got %+v", rep)
	}

	if rep := parseLumiplan(`<html></html>`); rep.State != StateNoReport || rep.DepthTopCM != nil || rep.UpdatedAt != "" {
		t.Fatalf("empty bulletin must be a bare no_report, got %+v", rep)
	}
}

func TestParseAltiserviceOpenClosedAndEmpty(t *testing.T) {
	openPage := `
		<div class="weather-item"><div class="title">Hauteur de neige</div>
			<div class="form-item icon-1"><label>En haut</label><p>220<em>cm</em></p></div>
			<div class="form-item icon-2"><label>En bas</label><p>150<em>cm</em></p></div></div>
		<div class="weather-item"><div class="title">Dernière chute</div>
			<div class="form-item icon-3"><label>22/03/2026</label><p>15<em>cm</em></p></div></div>
		<div class="value-wrpper"><label>Pistes ouvertes</label><p>41<em>/41</em></p></div>
		<div class="value-wrpper"><label>Remontées ouvertes</label><p>24<em>/24</em></p></div>
	`
	rep := parseAltiservice(openPage)
	if rep.State != StateOpen || *rep.DepthBaseCM != 150 || *rep.DepthTopCM != 220 || *rep.OpenPistes != 41 || *rep.TotalLifts != 24 {
		t.Fatalf("unexpected altiservice open report: %+v", rep)
	}
	if *rep.RecentSnowCM != 15 || rep.LastSnowDate != "22/03/2026" {
		t.Fatalf("unexpected altiservice last-snow fields: %+v", rep)
	}

	closedPage := `
		<div class="form-item icon-1"><label>En haut</label><p>2<em>cm</em></p></div>
		<div class="form-item icon-2"><label>En bas</label><p>0<em>cm</em></p></div>
		<div class="value-wrpper"><label>Pistes ouvertes</label><p>0<em>/59</em></p></div>
		<div class="value-wrpper"><label>Remontées ouvertes</label><p>0<em>/24</em></p></div>
	`
	rep = parseAltiservice(closedPage)
	if rep.State != StateClosed || *rep.OpenPistes != 0 || *rep.TotalPistes != 59 {
		t.Fatalf("unexpected altiservice closed report: %+v", rep)
	}

	if rep := parseAltiservice(`<html></html>`); rep.State != StateNoReport || rep.OpenLifts != nil {
		t.Fatalf("empty altiservice page must be no_report, got %+v", rep)
	}
}

func TestParseATENClosedAndOpen(t *testing.T) {
	closedPage := `
		<div class="divUpdate divUpdateBefore">Mise à jour :
			03/12/2026 11:15    </div>
		<b>0</b> / 0   <br>
		<div class="title">Remontées ouvertes</div>
		<b>0</b> / 0   <br>
		<div class="title">Pistes ouvertes</div>
		<div class="itemInfoRisque2"><div class="bloc">
			Hauteur de neige            <br>
			<img src="resources/images/ico-chute.png">
			<br>
			<span>64</span><span class="unit">cm</span>
		</div><div class="bloc">
			Dernière chute            <br>
			<img src="resources/images/ico-limite.png">
			<br>
			<span>0</span><span class="unit">cm</span>
			<div class="lastChute">26/11/2026 00:00</div>
		</div><div class="bloc">
			Qualité neige            <br>
			<img src="resources/images/ico-neige.png">
			<br>
			<span>Douce</span>
		</div></div>
	`
	rep := parseATEN(closedPage)
	if rep.State != StateClosed || *rep.DepthTopCM != 64 || *rep.OpenLifts != 0 || *rep.TotalPistes != 0 {
		t.Fatalf("unexpected aten closed report: %+v", rep)
	}
	if rep.UpdatedAt != "03/12/2026 11:15" || rep.LastSnowDate != "26/11/2026 00:00" || rep.SnowQuality != "Douce" {
		t.Fatalf("unexpected aten metadata: %+v", rep)
	}

	openPage := `
		<b>12</b> / 19   <br>
		<div class="title">Remontées ouvertes</div>
		<b>35</b> / 80   <br>
		<div class="title">Pistes ouvertes</div>
	`
	if rep := parseATEN(openPage); rep.State != StateOpen || *rep.OpenLifts != 12 || *rep.TotalPistes != 80 {
		t.Fatalf("unexpected aten open report: %+v", rep)
	}

	if rep := parseATEN(`<html></html>`); rep.State != StateNoReport {
		t.Fatalf("empty aten page must be no_report, got %+v", rep)
	}
}
