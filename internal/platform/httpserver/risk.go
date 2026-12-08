package httpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type neighborhood struct {
	Code, Name           string
	Lat, Lon, TideLine   float64
	Basin, Vulnerability string
}

var neighborhoods = []neighborhood{
	{"CAMPINA", "Campina", -1.4531, -48.4998, 2.8, "Estrada Nova", "CRITICO"},
	{"CIDADE_VELHA", "Cidade Velha", -1.4558, -48.5044, 2.7, "Estrada Nova", "CRITICO"},
	{"REDUTO", "Reduto", -1.4510, -48.4940, 2.9, "Estrada Nova", "ALTO"},
	{"UMARIZAL", "Umarizal", -1.4430, -48.4870, 3.4, "Estrada Nova", "MEDIO"},
	{"NAZARE", "Nazaré", -1.4520, -48.4820, 8.5, "Tucunduba", "BAIXO"},
	{"BATISTA_CAMPOS", "Batista Campos", -1.4600, -48.4900, 6.0, "Estrada Nova", "BAIXO"},
	{"JURUNAS", "Jurunas", -1.4700, -48.4950, 2.75, "Estrada Nova", "CRITICO"},
	{"CONDOR", "Condor", -1.4680, -48.4750, 2.85, "Estrada Nova", "CRITICO"},
	{"GUAMA", "Guamá", -1.4650, -48.4600, 2.9, "Tucunduba", "CRITICO"},
	{"CREMACAO", "Cremação", -1.4620, -48.4830, 3.5, "Estrada Nova", "MEDIO"},
	{"MARCO", "Marco", -1.4330, -48.4650, 12, "Una", "BAIXO"},
	{"PEDREIRA", "Pedreira", -1.4300, -48.4750, 4.5, "Una", "MEDIO"},
	{"TELEGRAFO", "Telégrafo", -1.4350, -48.4900, 3.2, "Una", "ALTO"},
	{"SAO_BRAS", "São Brás", -1.4500, -48.4680, 9, "Tucunduba", "BAIXO"},
	{"CANUDOS", "Canudos", -1.4530, -48.4570, 5.5, "Tucunduba", "MEDIO"},
	{"FATIMA", "Fátima", -1.4450, -48.4770, 6, "Una", "BAIXO"},
	{"SACRAMENTA", "Sacramenta", -1.4250, -48.4850, 3.3, "Una", "ALTO"},
	{"BARREIRO", "Barreiro", -1.4150, -48.4900, 3.1, "Una", "ALTO"},
	{"MARAMBAIA", "Marambaia", -1.3950, -48.4450, 8, "Una", "BAIXO"},
	{"CASTANHEIRA", "Castanheira", -1.3900, -48.4350, 9, "Murucutu", "BAIXO"},
	{"VAL_DE_CAES", "Val-de-Cães", -1.3980, -48.4800, 3.5, "Una", "MEDIO"},
	{"SOUSA", "Sousa", -1.4120, -48.4420, 7, "Murucutu", "BAIXO"},
	{"MANGUEIRAO", "Mangueirão", -1.3750, -48.4400, 8, "Una", "BAIXO"},
	{"COQUEIRO", "Coqueiro", -1.3450, -48.4300, 7.5, "Maguari", "BAIXO"},
	{"PARQUE_VERDE", "Parque Verde", -1.3650, -48.4550, 8, "Una", "BAIXO"},
	{"BENGUI", "Benguí", -1.3700, -48.4680, 6, "Una", "MEDIO"},
	{"TENONE", "Tenoné", -1.3150, -48.4600, 6.5, "Maguari", "BAIXO"},
	{"ICOARACI", "Icoaraci", -1.2980, -48.4800, 3.1, "Maguari", "ALTO"},
	{"OUTEIRO", "Outeiro", -1.2400, -48.4450, 3.3, "Ilhas", "MEDIO"},
	{"MOSQUEIRO", "Mosqueiro", -1.1350, -48.4100, 3.4, "Ilhas", "MEDIO"},
}

func (s *Server) riskNeighborhoods(w http.ResponseWriter, r *http.Request) {
	result := make([]map[string]any, 0, len(neighborhoods))
	for _, b := range neighborhoods {
		result = append(result, map[string]any{"codigo": b.Code, "descricao": b.Name, "latitude": b.Lat, "longitude": b.Lon, "cotaTransbordamentoMetros": b.TideLine, "cotaFormatada": fmt.Sprintf("%.2f m", b.TideLine), "bacia": b.Basin, "nivelVulnerabilidade": b.Vulnerability})
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) riskCurrent(w http.ResponseWriter, r *http.Request) {
	locality := r.URL.Query().Get("localidade")
	b := findNeighborhood(locality)
	if b == nil {
		b = &neighborhood{Code: "BELEM_CENTRO", Name: "Belém", TideLine: 3.0}
	}
	var current telemetryReading
	err := s.db.QueryRow(r.Context(), `
		SELECT id,estacao_codigo,COALESCE(estacao_nome,''),tipo_registro,nivel_mare,precipitacao,temperatura,vento_velocidade,vento_direcao,probabilidade_chuva,data_hora,created_at
		FROM leituras_telemetria WHERE tipo_registro='OBSERVADO' ORDER BY data_hora DESC LIMIT 1
	`).Scan(&current.ID, &current.EstacaoCodigo, &current.EstacaoNome, &current.TipoRegistro, &current.NivelMare, &current.Precipitacao, &current.Temperatura, &current.VentoVelocidade, &current.VentoDirecao, &current.ProbabilidadeChuva, &current.DataHora, &current.CreatedAt)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "Não há dados de telemetria disponíveis para calcular o risco.")
		return
	}
	level := value(current.NivelMare)
	rain := value(current.Precipitacao)
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	prediction, predictionErr := s.predictRain(ctx, *b)
	if predictionErr != nil {
		prediction = fallbackRainPrediction(rain)
	}
	if prediction.ModelVersion == "" {
		prediction.ModelVersion = "v1.0.0"
	}
	if prediction.HorizonHours <= 0 {
		prediction.HorizonHours = 1
	}
	if prediction.IssuedAt.IsZero() {
		prediction.IssuedAt = time.Now().UTC()
	}
	if prediction.TargetTime.IsZero() {
		prediction.TargetTime = prediction.IssuedAt.Add(time.Duration(prediction.HorizonHours) * time.Hour)
	}
	if prediction.QualityStatus == "" {
		prediction.QualityStatus = "OK"
	}
	prob := prediction.RainProbability
	if ensemble, ensembleErr := openMeteoEnsembleProbability(ctx, *b); ensembleErr == nil && ensemble != nil {
		prob = calibrateRainProbability(prob, ensemble)
	}
	prob = math.Max(0, math.Min(1, prob))
	prediction.RainProbability = prob
	s.persistRainPrediction(r, locality, prediction)
	var peak *float64
	var peakTime *time.Time
	_ = s.db.QueryRow(r.Context(), `SELECT nivel_mare,data_hora FROM leituras_telemetria WHERE tipo_registro='PREVISAO' AND data_hora BETWEEN $1 AND $1+INTERVAL '12 hours' AND nivel_mare IS NOT NULL ORDER BY nivel_mare DESC LIMIT 1`, current.DataHora).Scan(&peak, &peakTime)
	if peak == nil {
		peak = &level
	}
	if peakTime == nil {
		future := current.DataHora.Add(time.Hour)
		peakTime = &future
	}
	if prediction.ExpectedPrecipitationMM != nil {
		rain = math.Max(rain, *prediction.ExpectedPrecipitationMM)
	}
	tide := *peak
	cota := b.TideLine
	statusCota := "NORMAL"
	if tide >= cota {
		statusCota = "TRANSBORDAMENTO"
	} else if tide >= cota-.3 {
		statusCota = "ALERTA"
	}
	risk := "BAIXO"
	if cota < 6 {
		if tide >= cota+.4 || tide >= 3.5 || (tide >= cota && prob >= .7) {
			risk = "CRITICO"
		} else if tide >= cota || (tide >= cota-.25 && prob >= .3) || (tide >= 3 && prob >= .5) || prob >= .85 {
			risk = "ALTO"
		} else if tide >= cota-.55 || tide >= 2.5 || prob >= .4 {
			risk = "MEDIO"
		}
	} else if prob >= .85 {
		risk = "ALTO"
	} else if prob >= .4 {
		risk = "MEDIO"
	}
	prob = round(prob, 2)
	percent := int(prob*100 + .5)
	probability := fmt.Sprintf("%d%%", percent)
	name := b.Name
	desc := "Condições normais. Sem risco significativo de alagamento."
	if risk == "CRITICO" || risk == "ALTO" {
		if tide >= cota && cota < 6 {
			desc = fmt.Sprintf("ALERTA CRÍTICO: Nível da maré (%.2fm) atingiu a cota de transbordamento de %s (%.2fm). Risco iminente de alagamento.", tide, name, cota)
		} else {
			desc = fmt.Sprintf("ALERTA CRÍTICO: Combinação de maré elevada (%.2fm) com alta probabilidade de chuva (%.0f%%).", tide, prob*100)
		}
	} else if risk == "MEDIO" {
		desc = fmt.Sprintf("ATENÇÃO: Nível da maré em %.2fm e probabilidade de chuva em %.0f%%.", tide, prob*100)
	}
	willFlood := risk == "CRITICO" || (statusCota == "TRANSBORDAMENTO" && cota < 6)
	simple := "IMPROVAVEL"
	if willFlood {
		simple = "PROVAVEL"
	} else if risk == "MEDIO" || risk == "ALTO" {
		simple = "ATENCAO"
	}
	var rainSlots []time.Time
	maxRain := rain
	rows, e := s.db.Query(r.Context(), `SELECT data_hora,precipitacao,probabilidade_chuva FROM leituras_telemetria WHERE tipo_registro='PREVISAO' AND data_hora BETWEEN $1 AND $1+INTERVAL '12 hours' ORDER BY data_hora`, current.DataHora)
	if e == nil {
		for rows.Next() {
			var at time.Time
			var mm *float64
			var p *int
			if rows.Scan(&at, &mm, &p) == nil {
				m := value(mm)
				maxRain = math.Max(maxRain, m)
				if m >= .5 || (p != nil && *p >= 50) {
					rainSlots = append(rainSlots, at)
				}
			}
		}
		rows.Close()
	}
	willRain := percent >= 50 || len(rainSlots) > 0 || maxRain >= .5
	intensity := "SEM_CHUVA"
	if willRain || maxRain >= .2 {
		intensity = "FRACA"
		if maxRain >= 2.5 || prob >= .65 {
			intensity = "MODERADA"
		}
		if maxRain >= 10 || (prob >= .8 && maxRain >= 4) {
			intensity = "FORTE"
		}
	}
	var rainStart, rainEnd, criticalStart, criticalEnd any
	if len(rainSlots) > 0 {
		rainStart = rainSlots[0].Format("15:04")
		rainEnd = rainSlots[len(rainSlots)-1].Format("15:04")
	}
	significantTide := cota < 6 && tide >= math.Min(cota-.3, 3)
	overlap := make([]time.Time, 0)
	if significantTide && willRain {
		for _, at := range rainSlots {
			if !at.Before(peakTime.Add(-2*time.Hour)) && !at.After(peakTime.Add(2*time.Hour)) {
				overlap = append(overlap, at)
			}
		}
	}
	rainAndTide := len(overlap) > 0 || (significantTide && percent >= 65 && len(rainSlots) == 0)
	if len(overlap) > 0 {
		criticalStart = overlap[0].Format("15:04")
		criticalEnd = overlap[len(overlap)-1].Format("15:04")
	} else if rainAndTide {
		criticalStart = peakTime.Add(-time.Hour).Format("15:04")
		criticalEnd = peakTime.Add(time.Hour).Format("15:04")
	}
	peakClock := peakTime.Format("15:04")
	short := fmt.Sprintf("Sem previsão de chuva forte ou alagamento em %s nas próximas horas.", name)
	if willFlood && rainAndTide {
		short = fmt.Sprintf("Risco de alagamento em %s entre %s e %s (chuva + maré alta).", name, criticalStart, criticalEnd)
	} else if willFlood {
		short = fmt.Sprintf("Risco de água na rua em %s com pico da maré por volta das %s.", name, peakClock)
	} else if willRain {
		if rainAndTide {
			short = fmt.Sprintf("Atenção em %s: chuva (%d%%) coincide com maré alta entre %s e %s.", name, percent, criticalStart, criticalEnd)
		} else if rainStart != nil {
			short = fmt.Sprintf("Chuva prevista (%d%%) entre %s e %s em %s; acompanhe o nível.", percent, rainStart, rainEnd, name)
		} else {
			short = fmt.Sprintf("Atenção em %s: chance de chuva em %d%% com maré elevada.", name, percent)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"bairro": localityOr(b.Code, locality), "nivelRisco": risk, "probabilidadeChuva": prob, "probabilidadePercentual": percent, "probabilidadeFormatada": probability,
		"nivelMarePrevistoMetros": round(tide, 2), "nivelMareAtualMetros": round(level, 2), "cotaFormatada": fmt.Sprintf("%.2f m", tide), "cotaTransbordamentoMetros": cota, "statusCota": statusCota, "descricaoCenario": desc, "horarioPicoPrevisto": formatLocalDateTimePtr(peakTime), "alertaEmitido": risk == "ALTO" || risk == "CRITICO",
		"vaiAlagar": willFlood, "riscoAlagamentoSimples": simple, "vaiChover": willRain, "intensidadeChuvaPrevista": intensity, "horarioChuvaInicio": rainStart, "horarioChuvaFim": rainEnd, "chuvaComMareAlta": rainAndTide, "janelaCriticaInicio": criticalStart, "janelaCriticaFim": criticalEnd, "mensagemCurta": short,
		"rainProbability": prob, "riskLevel": risk, "scenarioDescription": desc,
	})
}

const (
	gfsForecastURL     = "https://api.open-meteo.com/v1/forecast"
	weatherForecastURL = "https://api.open-meteo.com/v1/forecast"
)

type rainPredictionRequest struct {
	SchemaVersion string             `json:"schema_version"`
	Latitude      float64            `json:"latitude"`
	Longitude     float64            `json:"longitude"`
	FeatureTime   string             `json:"feature_time"`
	HorizonHours  int                `json:"horizon_hours"`
	Features      map[string]float64 `json:"features"`
	Units         map[string]string  `json:"units"`
}

type rainPrediction struct {
	ModelVersion            string    `json:"model_version"`
	IssuedAt                time.Time `json:"issued_at"`
	TargetTime              time.Time `json:"window_end"`
	HorizonHours            int       `json:"horizon_hours"`
	RainProbability         float64   `json:"rain_probability"`
	RainExpected            *bool     `json:"rain_expected"`
	ExpectedPrecipitationMM *float64  `json:"expected_precipitation_mm"`
	QualityStatus           string    `json:"quality_status"`
}

type gfsHourly struct {
	Time                     []string   `json:"time"`
	Temperature2m            []*float64 `json:"temperature_2m"`
	RelativeHumidity2m       []*float64 `json:"relative_humidity_2m"`
	DewPoint2m               []*float64 `json:"dew_point_2m"`
	PressureMSL              []*float64 `json:"pressure_msl"`
	SurfacePressure          []*float64 `json:"surface_pressure"`
	CloudCover               []*float64 `json:"cloud_cover"`
	CloudCoverLow            []*float64 `json:"cloud_cover_low"`
	CloudCoverMid            []*float64 `json:"cloud_cover_mid"`
	CloudCoverHigh           []*float64 `json:"cloud_cover_high"`
	WindSpeed10m             []*float64 `json:"wind_speed_10m"`
	WindDirection10m         []*float64 `json:"wind_direction_10m"`
	WindGusts10m             []*float64 `json:"wind_gusts_10m"`
	CAPE                     []*float64 `json:"cape"`
	RelativeHumidity850hPa   []*float64 `json:"relative_humidity_850hPa"`
	RelativeHumidity700hPa   []*float64 `json:"relative_humidity_700hPa"`
	RelativeHumidity500hPa   []*float64 `json:"relative_humidity_500hPa"`
	Temperature850hPa        []*float64 `json:"temperature_850hPa"`
	Temperature700hPa        []*float64 `json:"temperature_700hPa"`
	GeopotentialHeight500hPa []*float64 `json:"geopotential_height_500hPa"`
	Precipitation            []*float64 `json:"precipitation"`
}

type gfsResponse struct {
	Hourly gfsHourly `json:"hourly"`
}

type ensembleResponse struct {
	Hourly struct {
		Probability []*float64 `json:"precipitation_probability"`
	} `json:"hourly"`
}

var gfsFeatureUnits = map[string]string{
	"temperature_2m": "°C", "relative_humidity_2m": "%", "dew_point_2m": "°C",
	"pressure_msl": "hPa", "surface_pressure": "hPa", "cloud_cover": "%",
	"cloud_cover_low": "%", "cloud_cover_mid": "%", "cloud_cover_high": "%",
	"wind_speed_10m": "km/h", "wind_direction_10m": "°", "wind_gusts_10m": "km/h",
	"cape": "J/kg", "relative_humidity_850hPa": "%", "relative_humidity_700hPa": "%",
	"relative_humidity_500hPa": "%", "temperature_850hPa": "°C", "temperature_700hPa": "°C",
	"geopotential_height_500hPa": "m", "precipitation": "mm",
}

func (s *Server) predictRain(ctx context.Context, b neighborhood) (rainPrediction, error) {
	request, err := fetchGFSFeatures(ctx, gfsForecastURL, b.Lat, b.Lon, time.Now())
	if err != nil {
		return rainPrediction{}, err
	}
	body, err := json.Marshal(request)
	if err != nil {
		return rainPrediction{}, err
	}
	return callRainModel(ctx, (&http.Client{Timeout: 10 * time.Second}), s.cfg.MLURL, s.cfg.MLAPIKey, body)
}

func callRainModel(ctx context.Context, client *http.Client, endpoint, apiKey string, body []byte) (rainPrediction, error) {
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return rainPrediction{}, err
	}
	httpRequest.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		httpRequest.Header.Set("X-API-Key", apiKey)
	}
	response, err := client.Do(httpRequest)
	if err != nil {
		return rainPrediction{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return rainPrediction{}, fmt.Errorf("serviço ML respondeu HTTP %d", response.StatusCode)
	}
	var prediction rainPrediction
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&prediction); err != nil {
		return rainPrediction{}, err
	}
	if prediction.RainProbability < 0 || prediction.RainProbability > 1 || math.IsNaN(prediction.RainProbability) {
		return rainPrediction{}, fmt.Errorf("serviço ML retornou probabilidade inválida")
	}
	if prediction.ModelVersion == "" {
		prediction.ModelVersion = "v1.0.0"
	}
	return prediction, nil
}

func calibrateRainProbability(modelProbability float64, ensembleProbability *float64) float64 {
	if ensembleProbability == nil {
		return modelProbability
	}
	return .70**ensembleProbability + .30*modelProbability
}

func fetchGFSFeatures(ctx context.Context, endpoint string, latitude, longitude float64, now time.Time) (rainPredictionRequest, error) {
	query := url.Values{
		"latitude":       {fmt.Sprintf("%.4f", latitude)},
		"longitude":      {fmt.Sprintf("%.4f", longitude)},
		"models":         {"gfs_global"},
		"timezone":       {"UTC"},
		"past_hours":     {"1"},
		"forecast_hours": {"1"},
		"hourly":         {"temperature_2m,relative_humidity_2m,dew_point_2m,pressure_msl,surface_pressure,cloud_cover,cloud_cover_low,cloud_cover_mid,cloud_cover_high,wind_speed_10m,wind_direction_10m,wind_gusts_10m,cape,relative_humidity_850hPa,relative_humidity_700hPa,relative_humidity_500hPa,temperature_850hPa,temperature_700hPa,geopotential_height_500hPa,precipitation"},
	}
	var data gfsResponse
	if err := getExternalJSON(ctx, endpoint, query, &data); err != nil {
		return rainPredictionRequest{}, err
	}
	if len(data.Hourly.Time) == 0 {
		return rainPredictionRequest{}, fmt.Errorf("Open-Meteo GFS não retornou horários")
	}
	index := len(data.Hourly.Time) - 1
	currentHour := now.UTC().Truncate(time.Hour)
	for i, raw := range data.Hourly.Time {
		if parsed, err := parseGFSHour(raw); err == nil && parsed.Equal(currentHour) {
			index = i
			break
		}
	}
	featureTime, err := parseGFSHour(data.Hourly.Time[index])
	if err != nil {
		return rainPredictionRequest{}, err
	}
	features := map[string]float64{
		"temperature_2m":             gfsValue(data.Hourly.Temperature2m, index),
		"relative_humidity_2m":       gfsValue(data.Hourly.RelativeHumidity2m, index),
		"dew_point_2m":               gfsValue(data.Hourly.DewPoint2m, index),
		"pressure_msl":               gfsValue(data.Hourly.PressureMSL, index),
		"surface_pressure":           gfsValue(data.Hourly.SurfacePressure, index),
		"cloud_cover":                gfsValue(data.Hourly.CloudCover, index),
		"cloud_cover_low":            gfsValue(data.Hourly.CloudCoverLow, index),
		"cloud_cover_mid":            gfsValue(data.Hourly.CloudCoverMid, index),
		"cloud_cover_high":           gfsValue(data.Hourly.CloudCoverHigh, index),
		"wind_speed_10m":             gfsValue(data.Hourly.WindSpeed10m, index),
		"wind_direction_10m":         gfsValue(data.Hourly.WindDirection10m, index),
		"wind_gusts_10m":             gfsValue(data.Hourly.WindGusts10m, index),
		"cape":                       gfsValue(data.Hourly.CAPE, index),
		"relative_humidity_850hPa":   gfsValue(data.Hourly.RelativeHumidity850hPa, index),
		"relative_humidity_700hPa":   gfsValue(data.Hourly.RelativeHumidity700hPa, index),
		"relative_humidity_500hPa":   gfsValue(data.Hourly.RelativeHumidity500hPa, index),
		"temperature_850hPa":         gfsValue(data.Hourly.Temperature850hPa, index),
		"temperature_700hPa":         gfsValue(data.Hourly.Temperature700hPa, index),
		"geopotential_height_500hPa": gfsValue(data.Hourly.GeopotentialHeight500hPa, index),
		"precipitation":              gfsValue(data.Hourly.Precipitation, index),
	}
	return rainPredictionRequest{
		SchemaVersion: "rain-hourly-v1",
		Latitude:      latitude,
		Longitude:     longitude,
		FeatureTime:   featureTime.Format(time.RFC3339),
		HorizonHours:  1,
		Features:      features,
		Units:         gfsFeatureUnits,
	}, nil
}

func openMeteoEnsembleProbability(ctx context.Context, b neighborhood) (*float64, error) {
	query := url.Values{
		"latitude":  {fmt.Sprintf("%.4f", b.Lat)},
		"longitude": {fmt.Sprintf("%.4f", b.Lon)},
		"hourly":    {"precipitation_probability"},
		"timezone":  {"America/Belem"},
	}
	var response ensembleResponse
	if err := getExternalJSON(ctx, weatherForecastURL, query, &response); err != nil {
		return nil, err
	}
	if len(response.Hourly.Probability) == 0 || response.Hourly.Probability[0] == nil {
		return nil, fmt.Errorf("Open-Meteo não retornou probabilidade de precipitação")
	}
	probability := *response.Hourly.Probability[0] / 100
	return &probability, nil
}

func getExternalJSON(ctx context.Context, endpoint string, query url.Values, output any) error {
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return err
	}
	parsed.RawQuery = query.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return err
	}
	response, err := (&http.Client{Timeout: 10 * time.Second}).Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("Open-Meteo respondeu HTTP %d", response.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(response.Body, 2<<20)).Decode(output)
}

func parseGFSHour(value string) (time.Time, error) {
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04"} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed.UTC().Truncate(time.Hour), nil
		}
	}
	return time.Time{}, fmt.Errorf("horário GFS inválido: %q", value)
}

func gfsValue(values []*float64, index int) float64 {
	if index < 0 || index >= len(values) || values[index] == nil {
		return 0
	}
	return *values[index]
}

func fallbackRainPrediction(currentRain float64) rainPrediction {
	probability := .15
	if currentRain >= 20 {
		probability = .85
	} else if currentRain > 0 {
		probability = .50
	}
	now := time.Now().UTC()
	return rainPrediction{
		ModelVersion:            "fallback-heuristic-v1",
		IssuedAt:                now,
		TargetTime:              now.Add(time.Hour),
		HorizonHours:            1,
		RainProbability:         probability,
		ExpectedPrecipitationMM: &currentRain,
		QualityStatus:           "DEGRADADO",
	}
}

func (s *Server) persistRainPrediction(r *http.Request, locality string, prediction rainPrediction) {
	station := locality
	if strings.TrimSpace(station) == "" {
		station = "BELEM_CENTRO"
	}
	expected := prediction.RainProbability >= .5
	if prediction.RainExpected != nil {
		expected = *prediction.RainExpected
	}
	_, _ = s.db.Exec(r.Context(), `
		INSERT INTO previsoes_chuva_ml(estacao_codigo,instante_emissao,instante_alvo,horizonte_horas,probabilidade_chuva,chuva_esperada,precipitacao_estimada_mm,versao_modelo,status_qualidade,criado_em)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,CURRENT_TIMESTAMP)
		ON CONFLICT(estacao_codigo,versao_modelo,instante_emissao,instante_alvo) DO NOTHING
	`, station, prediction.IssuedAt, prediction.TargetTime, prediction.HorizonHours, prediction.RainProbability, expected, prediction.ExpectedPrecipitationMM, prediction.ModelVersion, prediction.QualityStatus)
}

func findNeighborhood(value string) *neighborhood {
	for i := range neighborhoods {
		b := &neighborhoods[i]
		if strings.EqualFold(value, b.Code) || strings.EqualFold(value, b.Name) || strings.EqualFold(strings.ReplaceAll(value, " ", "_"), b.Code) {
			return b
		}
	}
	return nil
}
func localityOr(code, locality string) string {
	if strings.TrimSpace(locality) != "" {
		return locality
	}
	return code
}
