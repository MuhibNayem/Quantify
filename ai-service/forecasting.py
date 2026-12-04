import json
from datetime import datetime, timedelta
from typing import Any, Dict

import llm
from analytics import ForecastEngine

forecast_engine = ForecastEngine()


def _statistical_result(stats: Dict[str, Any], days: int, reason: str) -> Dict[str, Any]:
    """Forecast built only from the statistical baseline (AI off or failed)."""
    sf = stats.get("statistical_forecast", {})
    total = int(sf.get("predicted_total_for_period", 0))
    return {
        "predicted_demand": total,
        "confidence_score": float(sf.get("confidence", 0.5)),
        "reasoning": (
            f"About {sf.get('forecast_daily_rate', 0):g} units a day "
            f"({sf.get('units_in_history', 0):g} sold over the last {sf.get('history_days', 0)} days, "
            f"{sf.get('recent_daily_average', 0):g}/day recently), so roughly {total} units over {days} days. "
            f"Trend: {sf.get('trend', 'stable')}. {reason}"
        ).strip(),
        "daily_forecast": stats.get("daily_forecast", []),
        "statistical_baseline": stats,
        "source": "statistical",
    }


def _anchor(ai_total: int, baseline: int) -> tuple[int, bool]:
    """Keep the model within a sane band around the statistical baseline."""
    if baseline <= 0:
        return max(0, ai_total), False
    lo, hi = int(baseline * 0.5), int(round(baseline * 2 + 1))
    if ai_total < lo or ai_total > hi:
        return baseline, True
    return ai_total, False


async def generate_demand_forecast(backend_client, product_id: int, days_to_forecast: int = 30) -> Dict[str, Any]:
    """Demand forecast for one product: regression baseline, refined by the LLM when enabled.

    Raises LookupError when there is no sales history to forecast from.
    """
    end_date = datetime.now()
    start_date = end_date - timedelta(days=90)
    sales_report = await backend_client.get_sales_report(
        start_date.strftime("%Y-%m-%d"), end_date.strftime("%Y-%m-%d"), product_id=product_id
    )
    product = await backend_client.get_inventory_status(product_id=product_id)

    sales_trends = sales_report.get("salesTrends", []) or []
    product_name = product.get("name") or product.get("Name") or "Unknown product"
    current_stock = product.get("quantity", product.get("Quantity", 0))

    stats = forecast_engine.predict(sales_trends, days_to_forecast)
    if "error" in stats:
        raise LookupError(f"Not enough sales history to forecast: {stats['error']}")

    prompt = f"""
Product: {product_name}
Current stock: {current_stock}

Historical sales (last 90 days):
{json.dumps(sales_trends, indent=2)}

Statistical baseline (zero-sales days included; recent 14 days weighted 60%):
{json.dumps(stats.get("statistical_forecast", {}), indent=2)}

Predict demand for the next {days_to_forecast} days. Anchor on the baseline's
predicted_total_for_period and only adjust for clear seasonality, an obvious
trend, or a recent change in velocity. Do not report more confidence than the
history supports (baseline confidence: {stats.get("statistical_forecast", {}).get("confidence")}).

JSON format:
{{"predicted_demand": <integer>, "confidence_score": <0-1>, "reasoning": "<one or two sentences>",
  "daily_forecast": [{{"date": "YYYY-MM-DD", "quantity": <integer>}}]}}
"""
    try:
        message, provider = await llm.chat(
            backend_client,
            [
                {"role": "system", "content": "You are an expert demand planner for a retail business."},
                {"role": "user", "content": prompt},
            ],
            feature="forecasting",
            json_mode=True,
            temperature=0.2,
        )
        data = llm.parse_json(message.content)
        sf = stats["statistical_forecast"]
        baseline = int(sf.get("predicted_total_for_period", 0))
        ai_total = int(round(float(data.get("predicted_demand", baseline))))
        total, overridden = _anchor(ai_total, baseline)
        # The model can't know more than the data: cap its confidence.
        data_conf = float(sf.get("confidence", 0.5))
        conf = min(1.0, max(0.0, float(data.get("confidence_score", data_conf))))
        data["confidence_score"] = round(min(conf, data_conf + 0.1), 2)
        data["predicted_demand"] = total
        if overridden:
            data["reasoning"] = (
                f"The AI estimate ({ai_total}) was far from the sales history, so the statistical "
                f"baseline of {baseline} units is used. " + str(data.get("reasoning", ""))
            ).strip()
        if not isinstance(data.get("daily_forecast"), list) or not data["daily_forecast"]:
            data["daily_forecast"] = stats.get("daily_forecast", [])
        data["statistical_baseline"] = stats
        data["source"] = provider
        return data
    except llm.AIUnavailable as exc:
        return _statistical_result(stats, days_to_forecast, f"({exc})")
    except Exception as exc:
        print(f"LLM forecast failed, using statistical baseline: {exc}")
        return _statistical_result(stats, days_to_forecast, "(AI provider unavailable)")
