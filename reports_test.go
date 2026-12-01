package main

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

	// All-null lengths (Cauterets) must not fabricate 0 km.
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
