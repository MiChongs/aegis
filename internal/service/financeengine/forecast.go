package financeengine

import (
	"math"
	"time"

	financedomain "aegis/internal/domain/finance"
	"aegis/internal/service/reportengine"

	"gonum.org/v1/gonum/stat"
	"gonum.org/v1/gonum/stat/distuv"
)

const (
	forecastMinDays  = 21
	forecastBacktest = 7
)

// model 线性趋势 × 星期因子。斜率按拟合优度收缩：噪声里拟合出来的趋势不往外推
type model struct {
	alpha, beta float64
	factor      [7]float64
	sigma       float64
	meanX, sxx  float64
	n           int
}

func fit(series []float64) (*model, bool) {
	n := len(series)
	mean := stat.Mean(series, nil)
	if n < 14 || mean <= 0 {
		return nil, false
	}
	m := &model{n: n}
	var total, count [7]float64
	for i, v := range series {
		total[i%7] += v
		count[i%7]++
	}
	for d := range m.factor {
		m.factor[d] = min(max(total[d]/count[d]/mean, 0.2), 3)
	}
	xs, ys := make([]float64, n), make([]float64, n)
	for i, v := range series {
		xs[i], ys[i] = float64(i), v/m.factor[i%7]
	}
	alpha, beta := stat.LinearRegression(xs, ys, nil, false)
	r2 := stat.RSquared(xs, ys, nil, alpha, beta)
	if math.IsNaN(r2) || r2 < 0 {
		r2 = 0
	}
	m.meanX = stat.Mean(xs, nil)
	m.beta = beta * r2
	m.alpha = stat.Mean(ys, nil) - m.beta*m.meanX
	var sse float64
	for i, v := range series {
		e := v - m.at(i)
		sse += e * e
		m.sxx += (xs[i] - m.meanX) * (xs[i] - m.meanX)
	}
	m.sigma = math.Sqrt(sse / float64(n-2))
	return m, true
}

func (m *model) at(i int) float64 { return (m.alpha + m.beta*float64(i)) * m.factor[i%7] }

func (m *model) stderr(i int) float64 {
	d := float64(i) - m.meanX
	return m.sigma * math.Sqrt(1+1/float64(m.n)+d*d/m.sxx)
}

// Predict 用区间里已经过完的天预测之后的净收入。不足 21 天或没有正收入时不预测
func Predict(w *reportengine.Window, net []financedomain.Cents) *financedomain.Forecast {
	if len(net) < forecastMinDays {
		return nil
	}
	series := toFloats(net)
	m, ok := fit(series)
	if !ok {
		return nil
	}
	horizon := 14
	if len(series) >= 60 {
		horizon = 30
	}
	lowest := 0.0
	for _, v := range series {
		lowest = min(lowest, v)
	}
	z := distuv.UnitNormal.Quantile(0.9) // 双侧 80%
	out := &financedomain.Forecast{Horizon: horizon, Points: make([]financedomain.ForecastPoint, 0, horizon)}
	var variance float64
	for i := len(series); i < len(series)+horizon; i++ {
		// 历史上没出现过负净收入，就不预测出负数
		v, se := max(m.at(i), lowest), m.stderr(i)
		variance += se * se
		p := financedomain.ForecastPoint{Date: w.DayLabel(i), Value: financedomain.FromFloat(v),
			Low: financedomain.FromFloat(max(v-z*se, lowest)), High: financedomain.FromFloat(v + z*se)}
		out.Total += p.Value
		out.Points = append(out.Points, p)
	}
	spread := financedomain.FromFloat(z * math.Sqrt(variance))
	out.Low, out.High = out.Total-spread, out.Total+spread
	if lowest == 0 {
		out.Low = max(out.Low, 0)
	}
	cut := len(series) - forecastBacktest
	if back, ok := fit(series[:cut]); ok {
		var miss, actual float64
		for i := cut; i < len(series); i++ {
			miss += math.Abs(series[i] - max(back.at(i), lowest))
			actual += math.Abs(series[i])
		}
		if actual > 0 {
			out.Error = reportengine.Ptr(reportengine.Round(miss/actual, 8))
		}
	}
	return out
}

// Progress 当月目标的完成进度。net 为当月每天的净收入
func Progress(w *reportengine.Window, net []financedomain.Cents, target financedomain.Cents, now time.Time) *financedomain.Target {
	done := completeDays(w, now)
	t := &financedomain.Target{Month: w.DayLabel(0)[:7], Target: target, Achieved: sum(net), DaysLeft: w.Days - done}
	if target > 0 {
		t.Progress = reportengine.Round(float64(t.Achieved)/float64(target), 8)
	}
	t.Projected = t.Achieved
	if done > 0 {
		// 用已过完的天的日均推到月底，今天已有的收入高于日均时按实际算
		past := sum(net[:done])
		perDay := float64(past) / float64(done)
		rest := math.Max(perDay, float64(t.Achieved-past)) + perDay*float64(t.DaysLeft-1)
		t.Projected = past + cents(math.Round(rest))
	}
	if gap := target - t.Achieved; gap > 0 && t.DaysLeft > 0 {
		t.DailyNeeded = divide(gap, int64(t.DaysLeft))
	}
	return t
}
