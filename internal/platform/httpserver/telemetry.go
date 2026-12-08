package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"time"

	"github.com/MonkeyCodeUnama/mare-alerta-backend-go/internal/auth"
	"github.com/jackc/pgx/v5"
)

const (
	stationCode = "BELEM-CENTRO"
	stationName = "Estação Ponto de Referência Belém"
	belemOffset = -3 * 60 * 60
)

type telemetryReading struct {
	ID                 int64     `json:"id"`
	EstacaoCodigo      string    `json:"estacaoCodigo"`
	EstacaoNome        string    `json:"estacaoNome"`
	TipoRegistro       string    `json:"tipoRegistro"`
	NivelMare          *float64  `json:"nivelMare"`
	Precipitacao       *float64  `json:"precipitacao"`
	Temperatura        *float64  `json:"temperatura"`
	VentoVelocidade    *float64  `json:"ventoVelocidade"`
	VentoDirecao       *float64  `json:"ventoDirecao"`
	ProbabilidadeChuva *int      `json:"probabilidadeChuva"`
	DataHora           time.Time `json:"dataHora"`
	CreatedAt          time.Time `json:"createdAt"`
}

func (s *Server) telemetryHistory(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get("estacaoCodigo")
	if code == "" {
		code = stationCode
	}
	rows, err := s.db.Query(r.Context(), `
		SELECT id,estacao_codigo,COALESCE(estacao_nome,''),tipo_registro,nivel_mare,precipitacao,temperatura,vento_velocidade,vento_direcao,probabilidade_chuva,data_hora,created_at
		FROM leituras_telemetria WHERE estacao_codigo=$1 ORDER BY data_hora DESC LIMIT 10
	`, code)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Não foi possível obter o histórico.")
		return
	}
	defer rows.Close()
	items := make([]telemetryReading, 0)
	for rows.Next() {
		item, err := scanTelemetry(rows)
		if err != nil {
			writeError(w, r, http.StatusInternalServerError, "Não foi possível obter o histórico.")
			return
		}
		items = append(items, item)
	}
	responses := make([]map[string]any, 0, len(items))
	for _, item := range items {
		responses = append(responses, telemetryReadingResponse(item))
	}
	writeJSON(w, http.StatusOK, responses)
}

type telemetryScanner interface{ Scan(...any) error }

func scanTelemetry(row telemetryScanner) (telemetryReading, error) {
	var item telemetryReading
	err := row.Scan(&item.ID, &item.EstacaoCodigo, &item.EstacaoNome, &item.TipoRegistro, &item.NivelMare, &item.Precipitacao, &item.Temperatura, &item.VentoVelocidade, &item.VentoDirecao, &item.ProbabilidadeChuva, &item.DataHora, &item.CreatedAt)
	return item, err
}

func (s *Server) telemetryChart(w http.ResponseWriter, r *http.Request) {
	start, end := telemetryChartWindow(time.Now())
	rows, err := s.db.Query(r.Context(), `
		SELECT data_hora,nivel_mare,precipitacao,temperatura,vento_velocidade,probabilidade_chuva,tipo_registro
		FROM leituras_telemetria WHERE estacao_codigo=$1 AND data_hora BETWEEN $2::timestamp AND $3::timestamp
		ORDER BY data_hora ASC
	`, stationCode, start, end)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Não foi possível obter os pontos do gráfico.")
		return
	}
	defer rows.Close()
	points := make([]map[string]any, 0)
	for rows.Next() {
		var at time.Time
		var level, rain, temp, wind *float64
		var probability *int
		var kind string
		if err := rows.Scan(&at, &level, &rain, &temp, &wind, &probability, &kind); err != nil {
			writeError(w, r, http.StatusInternalServerError, "Não foi possível obter os pontos do gráfico.")
			return
		}
		points = append(points, map[string]any{"time": at.Format("15:04"), "hour": at.Hour(), "dataHora": formatLocalDateTime(at), "level": roundPtr(level, 2), "rain": roundPtr(rain, 1), "temperature": roundPtr(temp, 1), "wind": roundPtr(wind, 1), "rainProbability": probability, "tipoRegistro": kind})
	}
	writeJSON(w, http.StatusOK, points)
}

func telemetryChartWindow(now time.Time) (string, string) {
	localNow := now.In(time.FixedZone("America/Belem", belemOffset))
	return localNow.Add(-12 * time.Hour).Format("2006-01-02 15:04:05.000000"),
		localNow.Add(12 * time.Hour).Format("2006-01-02 15:04:05.000000")
}

func telemetryReadingResponse(item telemetryReading) map[string]any {
	return map[string]any{
		"id": item.ID, "estacaoCodigo": item.EstacaoCodigo, "estacaoNome": item.EstacaoNome, "tipoRegistro": item.TipoRegistro,
		"nivelMare": item.NivelMare, "precipitacao": item.Precipitacao, "temperatura": item.Temperatura,
		"ventoVelocidade": item.VentoVelocidade, "ventoDirecao": item.VentoDirecao,
		"probabilidadeChuva": item.ProbabilidadeChuva, "dataHora": formatLocalDateTime(item.DataHora),
		"createdAt": formatLocalDateTime(item.CreatedAt),
	}
}

func formatLocalDateTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.Format("2006-01-02T15:04:05")
}

func formatLocalDateTimePtr(value *time.Time) any {
	if value == nil {
		return nil
	}
	return formatLocalDateTime(*value)
}

func (s *Server) telemetryDashboard(w http.ResponseWriter, r *http.Request) {
	var row telemetryReading
	item, err := scanTelemetry(s.db.QueryRow(r.Context(), `
		SELECT id,estacao_codigo,COALESCE(estacao_nome,''),tipo_registro,nivel_mare,precipitacao,temperatura,vento_velocidade,vento_direcao,probabilidade_chuva,data_hora,created_at
		FROM leituras_telemetria WHERE estacao_codigo=$1 AND tipo_registro='OBSERVADO' ORDER BY data_hora DESC LIMIT 1
	`, stationCode))
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusInternalServerError, "Não foi possível carregar a telemetria.")
			return
		}
		writeError(w, r, http.StatusServiceUnavailable, "Não há leituras de telemetria disponíveis.")
		return
	}
	row = item
	level := round(value(row.NivelMare), 2)
	rain := round(value(row.Precipitacao), 1)
	temp := round(value(row.Temperatura), 1)
	wind := round(value(row.VentoVelocidade), 1)
	var tide time.Time
	var tideLevel *float64
	_ = s.db.QueryRow(r.Context(), `
		SELECT data_hora,nivel_mare FROM leituras_telemetria WHERE tipo_registro='PREVISAO' AND data_hora BETWEEN $1 AND $1 + INTERVAL '12 hours' AND nivel_mare IS NOT NULL ORDER BY nivel_mare DESC LIMIT 1
	`, row.DataHora).Scan(&tide, &tideLevel)
	trend := "ESTAVEL"
	var next *float64
	_ = s.db.QueryRow(r.Context(), `SELECT nivel_mare FROM leituras_telemetria WHERE tipo_registro='PREVISAO' AND data_hora BETWEEN $1 AND $1 + INTERVAL '3 hours' ORDER BY data_hora LIMIT 1`, row.DataHora).Scan(&next)
	if next != nil && row.NivelMare != nil {
		if *next-*row.NivelMare > 0.05 {
			trend = "SUBINDO"
		} else if *next-*row.NivelMare < -0.05 {
			trend = "DESCENDO"
		}
	}
	prob := row.ProbabilidadeChuva
	if prob == nil {
		_ = s.db.QueryRow(r.Context(), `SELECT probabilidade_chuva FROM leituras_telemetria WHERE tipo_registro='PREVISAO' AND data_hora >= $1 ORDER BY data_hora LIMIT 1`, row.DataHora).Scan(&prob)
	}
	risk := "BAIXO"
	if level >= 3.2 || rain >= 30 {
		risk = "ALTO"
	} else if level >= 2.8 || rain >= 10 {
		risk = "MEDIO"
	}
	tideAt := tide
	if tideAt.IsZero() {
		tideAt = row.DataHora
	}
	if tideLevel == nil {
		tideLevel = &level
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"estacaoCodigo": row.EstacaoCodigo, "estacaoNome": row.EstacaoNome, "nivelAtual": level,
		"nivelFormatado": fmt.Sprintf("%.2f m", level), "tendencia": trend,
		"preamarHorario": formatLocalDateTime(tideAt), "preamarHorarioFormatado": tideAt.Format("15:04"),
		"preamarNivelPrevisto": round(*tideLevel, 2), "probabilidadeChuvaAtual": prob,
		"chuvaAtual": rain, "chuvaFormatada": fmt.Sprintf("%.1f mm/h", rain),
		"temperatura": temp, "temperaturaFormatada": fmt.Sprintf("%.1f °C", temp),
		"ventoVelocidade": wind, "ventoFormatado": fmt.Sprintf("%.1f km/h", wind),
		"ventoDirecao": row.VentoDirecao, "nivelRisco": risk, "dataHora": formatLocalDateTime(row.DataHora),
		"unidadeNivel": "m", "unidadeChuva": "mm/h", "unidadeTemperatura": "°C", "unidadeVento": "km/h",
		"currentLevel": level, "level": level, "rain": rain, "wind": wind, "riskLevel": risk,
	})
}

func round(v float64, places int) float64 { p := math.Pow10(places); return math.Round(v*p) / p }
func roundPtr(v *float64, places int) any {
	if v == nil {
		return nil
	}
	return round(*v, places)
}
func value(v *float64) float64 {
	if v == nil {
		return 0
	}
	return *v
}

type openMeteoCurrent struct {
	Time          string   `json:"time"`
	Precipitation *float64 `json:"precipitation"`
	Temperature   *float64 `json:"temperature_2m"`
	WindSpeed     *float64 `json:"wind_speed_10m"`
	WindDirection *float64 `json:"wind_direction_10m"`
}
type openMeteoHourly struct {
	Time          []string  `json:"time"`
	Precipitation []float64 `json:"precipitation"`
	Probability   []int     `json:"precipitation_probability"`
	Temperature   []float64 `json:"temperature_2m"`
	WindSpeed     []float64 `json:"wind_speed_10m"`
	WindDirection []float64 `json:"wind_direction_10m"`
}
type openMeteoResponse struct {
	Current openMeteoCurrent `json:"current"`
	Hourly  openMeteoHourly  `json:"hourly"`
}
type marineCurrent struct {
	SeaLevel *float64 `json:"sea_level_height_msl"`
}
type marineHourly struct {
	Time     []string  `json:"time"`
	SeaLevel []float64 `json:"sea_level_height_msl"`
}
type marineResponse struct {
	Current marineCurrent `json:"current"`
	Hourly  marineHourly  `json:"hourly"`
}

func (s *Server) syncTelemetry(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	currentURL := url.Values{"latitude": {"-1.4558"}, "longitude": {"-48.5044"}, "current": {"precipitation,temperature_2m,wind_speed_10m,wind_direction_10m"}, "hourly": {"precipitation,precipitation_probability,temperature_2m,wind_speed_10m,wind_direction_10m"}, "timezone": {"America/Belem"}}
	var weather openMeteoResponse
	if err := getJSON(ctx, "https://api.open-meteo.com/v1/forecast?"+currentURL.Encode(), &weather); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "Falha ao obter dados meteorológicos da API Open-Meteo.")
		return
	}
	marineURL := url.Values{"latitude": {"-1.4558"}, "longitude": {"-48.5044"}, "current": {"sea_level_height_msl"}, "hourly": {"sea_level_height_msl"}, "timezone": {"America/Belem"}, "past_days": {"1"}, "forecast_days": {"2"}}
	var marine marineResponse
	_ = getJSON(ctx, "https://marine-api.open-meteo.com/v1/marine?"+marineURL.Encode(), &marine)
	at, err := time.ParseInLocation("2006-01-02T15:04", weather.Current.Time, time.FixedZone("America/Belem", -3*60*60))
	if err != nil {
		writeError(w, r, http.StatusBadGateway, "Resposta inválida da Open-Meteo.")
		return
	}
	level := marine.Current.SeaLevel
	if level == nil {
		zero := float64(0)
		level = &zero
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Não foi possível salvar a telemetria.")
		return
	}
	defer tx.Rollback(ctx)
	var result telemetryReading
	err = tx.QueryRow(ctx, `
		INSERT INTO leituras_telemetria(estacao_codigo,estacao_nome,tipo_registro,nivel_mare,precipitacao,temperatura,vento_velocidade,vento_direcao,probabilidade_chuva,data_hora,fonte)
		VALUES($1,$2,'OBSERVADO',$3,$4,$5,$6,$7,$8,$9,'OPEN_METEO')
		ON CONFLICT(estacao_codigo,fonte,tipo_registro,data_hora) DO UPDATE SET nivel_mare=EXCLUDED.nivel_mare,precipitacao=EXCLUDED.precipitacao,temperatura=EXCLUDED.temperatura,vento_velocidade=EXCLUDED.vento_velocidade,vento_direcao=EXCLUDED.vento_direcao,probabilidade_chuva=EXCLUDED.probabilidade_chuva
		RETURNING id,estacao_codigo,COALESCE(estacao_nome,''),tipo_registro,nivel_mare,precipitacao,temperatura,vento_velocidade,vento_direcao,probabilidade_chuva,data_hora,created_at
	`, stationCode, stationName, level, weather.Current.Precipitation, weather.Current.Temperature, weather.Current.WindSpeed, weather.Current.WindDirection, firstProbability(weather.Hourly, weather.Current.Time), at).Scan(&result.ID, &result.EstacaoCodigo, &result.EstacaoNome, &result.TipoRegistro, &result.NivelMare, &result.Precipitacao, &result.Temperatura, &result.VentoVelocidade, &result.VentoDirecao, &result.ProbabilidadeChuva, &result.DataHora, &result.CreatedAt)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "Não foi possível salvar a telemetria.")
		return
	}
	now := time.Now()
	for i, timeStr := range weather.Hourly.Time {
		forecastAt, e := time.ParseInLocation("2006-01-02T15:04", timeStr, time.FixedZone("America/Belem", -3*60*60))
		if e != nil || !forecastAt.After(now) {
			continue
		}
		marineLevel := float64(0)
		for j, mt := range marine.Hourly.Time {
			if mt == timeStr && j < len(marine.Hourly.SeaLevel) {
				marineLevel = marine.Hourly.SeaLevel[j]
				break
			}
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO leituras_telemetria(estacao_codigo,estacao_nome,tipo_registro,nivel_mare,precipitacao,temperatura,vento_velocidade,vento_direcao,probabilidade_chuva,data_hora,fonte)
			VALUES($1,$2,'PREVISAO',$3,$4,$5,$6,$7,$8,$9,'OPEN_METEO')
			ON CONFLICT(estacao_codigo,fonte,tipo_registro,data_hora) DO UPDATE SET nivel_mare=EXCLUDED.nivel_mare,precipitacao=EXCLUDED.precipitacao,temperatura=EXCLUDED.temperatura,vento_velocidade=EXCLUDED.vento_velocidade,vento_direcao=EXCLUDED.vento_direcao,probabilidade_chuva=EXCLUDED.probabilidade_chuva
		`, stationCode, stationName, marineLevel, arrayFloat(weather.Hourly.Precipitation, i), arrayFloat(weather.Hourly.Temperature, i), arrayFloat(weather.Hourly.WindSpeed, i), arrayFloat(weather.Hourly.WindDirection, i), arrayInt(weather.Hourly.Probability, i), forecastAt)
		if err != nil {
			writeError(w, r, http.StatusInternalServerError, "Não foi possível salvar a previsão.")
			return
		}
	}
	if err := tx.Commit(ctx); err != nil {
		writeError(w, r, http.StatusInternalServerError, "Não foi possível salvar a telemetria.")
		return
	}
	writeJSON(w, http.StatusOK, telemetryReadingResponse(result))
}

func getJSON(ctx context.Context, rawURL string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("upstream returned %d", res.StatusCode)
	}
	return json.NewDecoder(res.Body).Decode(out)
}
func firstProbability(hourly openMeteoHourly, timeString string) *int {
	for i, t := range hourly.Time {
		if len(t) >= 13 && len(timeString) >= 13 && t[:13] == timeString[:13] && i < len(hourly.Probability) {
			v := hourly.Probability[i]
			return &v
		}
	}
	if len(hourly.Probability) > 0 {
		v := hourly.Probability[0]
		return &v
	}
	return nil
}
func arrayFloat(values []float64, i int) float64 {
	if i >= 0 && i < len(values) {
		return values[i]
	}
	return 0
}
func arrayInt(values []int, i int) int {
	if i >= 0 && i < len(values) {
		return values[i]
	}
	return 0
}

func (s *Server) panelSummary(w http.ResponseWriter, r *http.Request) {
	user, _ := r.Context().Value(userContextKey{}).(auth.User)
	var neighborhood string
	if err := s.db.QueryRow(r.Context(), `SELECT bairro FROM estabelecimento WHERE id=$1`, user.EstabelecimentoID).Scan(&neighborhood); err != nil {
		writeError(w, r, http.StatusNotFound, "Estabelecimento não encontrado")
		return
	}
	profile := httptest.NewRecorder()
	s.writeEstablishment(profile, r, user.EstabelecimentoID, http.StatusOK)
	if profile.Code >= 300 {
		writeError(w, r, http.StatusServiceUnavailable, "Não foi possível carregar o estabelecimento.")
		return
	}
	profileData := decodeRecorder(profile)

	withLocality := r.Clone(r.Context())
	query := withLocality.URL.Query()
	query.Set("localidade", neighborhood)
	withLocality.URL.RawQuery = query.Encode()
	risk := httptest.NewRecorder()
	s.riskCurrent(risk, withLocality)
	telemetry := httptest.NewRecorder()
	s.telemetryDashboard(telemetry, r)
	if telemetry.Code >= 300 {
		syncResult := httptest.NewRecorder()
		s.syncTelemetry(syncResult, r)
		if syncResult.Code < 300 {
			telemetry = httptest.NewRecorder()
			s.telemetryDashboard(telemetry, r)
			risk = httptest.NewRecorder()
			s.riskCurrent(risk, withLocality)
		}
	}
	if risk.Code >= 300 || telemetry.Code >= 300 {
		writeError(w, r, http.StatusServiceUnavailable, "Não foi possível calcular o resumo do painel.")
		return
	}
	var summary struct {
		Total     int64  `json:"totalItens"`
		Done      int64  `json:"concluidos"`
		Pending   int64  `json:"pendentes"`
		Percent   int    `json:"percentualConcluido"`
		Formatted string `json:"progressoFormatado"`
		Ready     bool   `json:"prontoParaInundacao"`
	}
	_ = s.db.QueryRow(r.Context(), `SELECT count(*),count(*) FILTER(WHERE status='CONCLUIDO') FROM itens_checklist WHERE estabelecimento_id=$1`, user.EstabelecimentoID).Scan(&summary.Total, &summary.Done)
	summary.Pending = summary.Total - summary.Done
	if summary.Total > 0 {
		summary.Percent = int(float64(summary.Done)/float64(summary.Total)*100 + .5)
	}
	summary.Formatted = fmt.Sprintf("%d%%", summary.Percent)
	summary.Ready = summary.Total > 0 && summary.Total == summary.Done
	var lastAlert any
	var alert alertResponse
	if err := s.db.QueryRow(r.Context(), `SELECT a.id,a.estabelecimento_id,e.nome,a.nivel_risco,a.mensagem,a.tipo_alerta,a.origem_alerta,a.data_envio FROM alerta a JOIN estabelecimento e ON e.id=a.estabelecimento_id WHERE a.estabelecimento_id=$1 ORDER BY a.data_envio DESC LIMIT 1`, user.EstabelecimentoID).Scan(&alert.ID, &alert.EstabelecimentoID, &alert.EstabelecimentoNome, &alert.NivelRisco, &alert.Mensagem, &alert.TipoAlerta, &alert.OrigemAlerta, &alert.DataEnvio); err == nil {
		lastAlert = alert
	}
	writeJSON(w, http.StatusOK, map[string]any{"estabelecimento": profileData, "risco": decodeRecorder(risk), "telemetriaDashboard": decodeRecorder(telemetry), "checklistResumo": summary, "ultimoAlerta": lastAlert})
}

func decodeRecorder(recorder *httptest.ResponseRecorder) any {
	var value any
	if err := json.Unmarshal(recorder.Body.Bytes(), &value); err != nil {
		return nil
	}
	return value
}
