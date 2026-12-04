"""Statistical demand baseline for the forecaster.

Retail sales per product are sparse: most days sell nothing. Fitting a line
through only the days that had sales (the previous approach) produced steep
fake trends and often forecast zero for products that sell every week.

This baseline instead:
  * counts every day of the look-back window, including days with no sales;
  * blends the long-run daily rate with the recent (last 14 days) rate, so a
    product that has started selling is not drowned out by older quiet weeks;
  * measures trend by comparing the two halves of the window;
  * reports a confidence based on how much history there is.
"""

from __future__ import annotations

from datetime import date, datetime, timedelta
from typing import Any, Dict, List, Optional

RECENT_DAYS = 14


def _parse_day(value: Any) -> Optional[date]:
    if isinstance(value, datetime):
        return value.date()
    if isinstance(value, date):
        return value
    if isinstance(value, str) and len(value) >= 10:
        try:
            return date.fromisoformat(value[:10])
        except ValueError:
            return None
    return None


class ForecastEngine:
    def predict(
        self,
        sales_data: List[Dict[str, Any]],
        days_to_forecast: int = 30,
        window_days: int = 90,
        today: Optional[date] = None,
    ) -> Dict[str, Any]:
        """Forecast total units for the next `days_to_forecast` days.

        `sales_data` items look like {"date"|"Date": "YYYY-MM-DD…", "quantity"|"TotalSales": n}.
        """
        if not sales_data:
            return {"error": "No historical data provided"}

        per_day: Dict[date, float] = {}
        for item in sales_data:
            d = _parse_day(item.get("date", item.get("Date")))
            q = item.get("quantity", item.get("TotalSales"))
            if d is None or q is None:
                continue
            try:
                per_day[d] = per_day.get(d, 0.0) + max(0.0, float(q))
            except (TypeError, ValueError):
                continue
        if not per_day:
            return {"error": "No valid sales data found (check keys)"}

        today = today or date.today()
        window_days = max(7, int(window_days))
        start = today - timedelta(days=window_days - 1)
        # Only count days the product could have sold: from its first sale.
        first_sale = min(per_day)
        start = max(start, first_sale)
        if start > today:
            start = today
        span = (today - start).days + 1
        series = [per_day.get(start + timedelta(days=i), 0.0) for i in range(span)]

        total = sum(series)
        long_rate = total / span
        recent = series[-RECENT_DAYS:]
        recent_rate = sum(recent) / len(recent)
        # Recent demand matters more, but not entirely: one busy day should not
        # triple the forecast.
        blended = 0.6 * recent_rate + 0.4 * long_rate if span > RECENT_DAYS else long_rate

        half = span // 2
        trend = "stable"
        if half >= 7:
            first, second = sum(series[:half]) / half, sum(series[-half:]) / half
            if first == 0 and second > 0:
                trend = "increasing"
            elif first > 0:
                change = (second - first) / first
                trend = "increasing" if change > 0.2 else "decreasing" if change < -0.2 else "stable"

        sale_days = sum(1 for v in series if v > 0)
        # Confidence grows with history length and with how regularly it sells.
        coverage = min(1.0, span / 60)
        regularity = min(1.0, sale_days / max(1.0, span / 7))  # ~1 sale-day a week = 1.0
        confidence = round(max(0.15, min(0.9, 0.25 + 0.4 * coverage + 0.25 * regularity)), 2)

        predicted_total = int(round(blended * days_to_forecast))
        daily = [
            {"date": (today + timedelta(days=i + 1)).isoformat(), "quantity": round(blended, 2)}
            for i in range(days_to_forecast)
        ]
        return {
            "statistical_forecast": {
                "method": "Blended daily rate (90-day history, recent 14 days weighted 60%)",
                "trend": trend,
                "forecast_days": days_to_forecast,
                "predicted_total_for_period": predicted_total,
                "historical_daily_average": round(long_rate, 3),
                "recent_daily_average": round(recent_rate, 3),
                "forecast_daily_rate": round(blended, 3),
                "history_days": span,
                "days_with_sales": sale_days,
                "units_in_history": total,
                "confidence": confidence,
            },
            "daily_forecast": daily,
        }
