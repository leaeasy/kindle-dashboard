package weather

import (
	"elinkdashboard/internal/httpfetch"
	"encoding/json"
	"fmt"
	"net/url"
	"time"
)

type Config struct {
	Precipitation       bool `yaml:"show_precipitation"`
	Enabled             bool
	City                string
	Latitude, Longitude float64
	Refresh             int `yaml:"refresh_seconds"`
}
type Weather struct {
	Temp, Condition, Detail, Sunrise, Sunset string
	Hourly                                   PrecipitationForecast
}

const forecastTimeLayout = "2006-01-02T15:04"

type PrecipitationForecast struct {
	Times         []string `json:"time"`
	Probabilities []*int   `json:"precipitation_probability"`
}

type PrecipitationHour struct {
	Time        string
	Probability int
}

func (p PrecipitationForecast) NextSixHours(now time.Time) []PrecipitationHour {
	var hours []PrecipitationHour
	end := now.Add(6 * time.Hour)
	for i, stamp := range p.Times {
		if i >= len(p.Probabilities) {
			break
		}
		chance := p.Probabilities[i]
		if chance == nil || *chance < 0 || *chance > 100 {
			continue
		}
		at, err := time.ParseInLocation(forecastTimeLayout, stamp, now.Location())
		if err != nil || !at.After(now) || at.After(end) {
			continue
		}
		hours = append(hours, PrecipitationHour{Time: at.Format("15:04"), Probability: *chance})
	}
	return hours
}

func (c Config) Fetch(timezone string) (Weather, error) {
	q := url.Values{"latitude": {fmt.Sprint(c.Latitude)}, "longitude": {fmt.Sprint(c.Longitude)}, "timezone": {timezone}, "current": {"temperature_2m,relative_humidity_2m,weather_code"}, "daily": {"temperature_2m_max,temperature_2m_min,sunrise,sunset"}, "forecast_days": {"1"}}
	if c.Precipitation {
		q.Set("forecast_days", "2")
		q.Set("hourly", "precipitation_probability")
	}
	body, err := httpfetch.Get("https://api.open-meteo.com/v1/forecast?"+q.Encode(), "")
	if err != nil {
		return Weather{}, err
	}
	defer body.Close()
	var result struct {
		Hourly  PrecipitationForecast
		Current struct {
			Temp *float64 `json:"temperature_2m"`
			Hum  *int     `json:"relative_humidity_2m"`
			Code *int     `json:"weather_code"`
		}
		Daily struct {
			Sunrise []string   `json:"sunrise"`
			Sunset  []string   `json:"sunset"`
			Max     []*float64 `json:"temperature_2m_max"`
			Min     []*float64 `json:"temperature_2m_min"`
		}
	}
	if err = json.NewDecoder(body).Decode(&result); err != nil {
		return Weather{}, err
	}
	v, d := result.Current, result.Daily
	if v.Temp == nil || v.Hum == nil || v.Code == nil || len(d.Max) == 0 || len(d.Min) == 0 || d.Max[0] == nil || d.Min[0] == nil {
		return Weather{}, fmt.Errorf("天气数据缺失")
	}
	conditions := map[int]string{0: "晴", 1: "大部晴朗", 2: "多云", 3: "阴", 45: "雾", 48: "雾凇", 51: "毛毛雨", 53: "毛毛雨", 55: "毛毛雨", 56: "冻毛毛雨", 57: "冻毛毛雨", 61: "小雨", 63: "中雨", 65: "大雨", 66: "冻雨", 67: "冻雨", 71: "小雪", 73: "中雪", 75: "大雪", 77: "雪粒", 80: "阵雨", 81: "阵雨", 82: "强阵雨", 85: "阵雪", 86: "强阵雪", 95: "雷暴", 96: "雷暴伴冰雹", 99: "雷暴伴冰雹"}
	return Weather{Temp: fmt.Sprintf("%.0f°C", *v.Temp), Condition: conditions[*v.Code], Detail: fmt.Sprintf("最高 %.0f°C / 最低 %.0f°C · 湿度 %d%%", *d.Max[0], *d.Min[0], *v.Hum), Sunrise: solarTime(d.Sunrise), Sunset: solarTime(d.Sunset), Hourly: result.Hourly}, nil
}

// Open-Meteo returns local timestamps for the requested timezone.
func solarTime(events []string) string {
	if len(events) == 0 {
		return ""
	}
	t, err := time.Parse(forecastTimeLayout, events[0])
	if err != nil {
		return ""
	}
	return t.Format("15:04")
}
