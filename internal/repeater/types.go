package repeater

// Sample records one polled telemetry reading from a remote solar repeater.
type Sample struct {
	Timestamp    string   `json:"ts"`
	RepeaterID   string   `json:"repeater_id"`
	OK           bool     `json:"ok"`
	Error        string   `json:"error,omitempty"`
	BatteryMV    int      `json:"battery_mv,omitempty"`
	SoCPct       float64  `json:"soc_pct,omitempty"`
	TempC        *float64 `json:"temp_c,omitempty"`
	HumidityPct  *float64 `json:"humidity_pct,omitempty"`
	PressureHPa  *float64 `json:"pressure_hpa,omitempty"`
	UptimeSec    uint32   `json:"uptime_sec,omitempty"`
	NoiseFloor   int      `json:"noise_floor,omitempty"`
	LastRSSI     int      `json:"last_rssi,omitempty"`
	LastSNR      float64  `json:"last_snr,omitempty"`
	TxQueueLen   int      `json:"tx_queue_len,omitempty"`
	NbRecv       uint32   `json:"nb_recv,omitempty"`
	NbSent       uint32   `json:"nb_sent,omitempty"`
	AirtimeSec   uint32   `json:"airtime_sec,omitempty"`
	RxAirtimeSec uint32   `json:"rx_airtime_sec,omitempty"`
	RouteMode    string   `json:"route_mode,omitempty"`
	RoutePath    string   `json:"route_path,omitempty"`
}

// Forecast summarizes battery health, diurnal solar sufficiency, and predicted depletion time.
type Forecast struct {
	Status               string   `json:"status"`
	Summary              string   `json:"summary"`
	CurrentMV            int      `json:"current_mv,omitempty"`
	CurrentSoCPct        float64  `json:"current_soc_pct,omitempty"`
	Delta24hMV           int      `json:"delta_24h_mv,omitempty"`
	Delta24hSoC          float64  `json:"delta_24h_soc,omitempty"`
	HasDelta24h          bool     `json:"has_delta_24h,omitempty"`
	DeltaSpanMV          int      `json:"delta_span_mv,omitempty"`
	DeltaSpanSoC         float64  `json:"delta_span_soc,omitempty"`
	HasDeltaSpan         bool     `json:"has_delta_span,omitempty"`
	NetMVPerDay          float64  `json:"net_mv_per_day,omitempty"`
	NetSoCPerDay         float64  `json:"net_soc_per_day,omitempty"`
	NightDrainSoCPerHr   float64  `json:"night_drain_soc_per_hr,omitempty"`
	NightDrainMVPerHr    float64  `json:"night_drain_mv_per_hr,omitempty"`
	EstLoadMA            float64  `json:"est_load_ma,omitempty"`
	EstLoadMW            float64  `json:"est_load_mw,omitempty"`
	DayGainSoCPerDay     float64  `json:"day_gain_soc_per_day,omitempty"`
	DayGainMAhPerDay     float64  `json:"day_gain_mah_per_day,omitempty"`
	ZeroSunAutonomyHours *float64 `json:"zero_sun_autonomy_hours,omitempty"`
	EstimatedEmptyHours  *float64 `json:"estimated_empty_hours,omitempty"`
	PredictedEmptyAt     string   `json:"predicted_empty_at,omitempty"`
	FreezingChargeRisk   bool     `json:"freezing_charge_risk,omitempty"`
	TempCurrentC         *float64 `json:"temp_current_c,omitempty"`
	TempMin24hC          *float64 `json:"temp_min_24h_c,omitempty"`
	TempMax24hC          *float64 `json:"temp_max_24h_c,omitempty"`
	SampleCount          int      `json:"sample_count"`
	SpanHours            float64  `json:"span_hours"`
	EmptyMV              int      `json:"empty_mv"`
	FullMV               int      `json:"full_mv"`
	CapacityMAh          int      `json:"capacity_mah"`
}

// Overview combines masked repeater configuration with its latest sample and solar forecast.
type Overview struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	PubKey          string   `json:"pubkey"`
	AuthMode        string   `json:"auth_mode,omitempty"`
	HasPassword     bool     `json:"has_password"`
	Enabled         bool     `json:"enabled"`
	PollIntervalSec int      `json:"poll_interval_sec"`
	PathMode        string   `json:"path_mode,omitempty"`
	Path            string   `json:"path,omitempty"`
	CapacityMAh     int      `json:"capacity_mah"`
	EmptyMV         int      `json:"empty_mv"`
	FullMV          int      `json:"full_mv"`
	RetentionDays   int      `json:"retention_days"`
	Latest          *Sample  `json:"latest,omitempty"`
	Forecast        Forecast `json:"forecast"`
	LastPollAt      string   `json:"last_poll_at,omitempty"`
	NextPollAt      string   `json:"next_poll_at,omitempty"`
	LastError       string   `json:"last_error,omitempty"`
}
