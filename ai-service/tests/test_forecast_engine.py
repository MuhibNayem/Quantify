import os
import sys
from datetime import date, timedelta

sys.path.append(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from analytics import ForecastEngine  # noqa: E402
from forecasting import _anchor  # noqa: E402

TODAY = date(2026, 12, 4)


def rows(pairs):
    """pairs: [(days_ago, qty)] -> backend-shaped rows."""
    return [{"Date": (TODAY - timedelta(days=a)).isoformat() + "T00:00:00Z", "TotalSales": q} for a, q in pairs]


def sf(result):
    return result["statistical_forecast"]


def test_sparse_recent_sales_do_not_forecast_zero():
    # The real-world case that used to forecast 0: a few sale days in the last two weeks.
    r = ForecastEngine().predict(rows([(9, 3), (7, 4), (1, 1), (0, 1)]), 14, today=TODAY)
    s = sf(r)
    assert s["predicted_total_for_period"] > 0
    assert s["confidence"] < 0.7  # little history -> modest confidence


def test_steady_seller_scales_with_period_and_is_confident():
    hist = rows([(a, 2) for a in range(90)])
    week = sf(ForecastEngine().predict(hist, 7, today=TODAY))
    month = sf(ForecastEngine().predict(hist, 28, today=TODAY))
    assert week["predicted_total_for_period"] == 14
    assert month["predicted_total_for_period"] == 56
    assert month["trend"] == "stable"
    assert month["confidence"] >= 0.8


def test_trend_detection():
    rising = rows([(a, 1 if a > 45 else 4) for a in range(90)])
    falling = rows([(a, 4 if a > 45 else 1) for a in range(90)])
    assert sf(ForecastEngine().predict(rising, 30, today=TODAY))["trend"] == "increasing"
    assert sf(ForecastEngine().predict(falling, 30, today=TODAY))["trend"] == "decreasing"


def test_recent_weeks_weigh_more():
    # Quiet for months, busy for the last two weeks.
    hist = rows([(a, 5) for a in range(14)])
    s = sf(ForecastEngine().predict(hist + rows([(80, 1)]), 14, today=TODAY))
    assert s["forecast_daily_rate"] > s["historical_daily_average"]


def test_accepts_lowercase_keys_and_daily_series():
    r = ForecastEngine().predict([{"date": TODAY.isoformat(), "quantity": 3}], 5, today=TODAY)
    assert len(r["daily_forecast"]) == 5


def test_no_history_is_an_error():
    assert "error" in ForecastEngine().predict([], 30)


def test_ai_estimate_is_anchored_to_baseline():
    assert _anchor(0, 12) == (12, True)  # "0 units" with real sales is rejected
    assert _anchor(15, 12) == (15, False)
    assert _anchor(60, 12) == (12, True)
    assert _anchor(3, 0) == (3, False)
