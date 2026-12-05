import json
from contextlib import asynccontextmanager
from datetime import datetime, timedelta
from typing import Optional
from zoneinfo import ZoneInfo

from apscheduler.schedulers.asyncio import AsyncIOScheduler
from apscheduler.triggers.cron import CronTrigger
from dotenv import load_dotenv
from fastapi import FastAPI, HTTPException
from pydantic import BaseModel, Field

load_dotenv()

import llm  # noqa: E402
from service_auth import check_startup, require_service_key  # noqa: E402
from backend_client import BackendClient  # noqa: E402
from churn_prediction import analyze_churn_risk  # noqa: E402
from forecasting import generate_demand_forecast  # noqa: E402

backend_client = BackendClient()
scheduler = AsyncIOScheduler()
_scheduled_wake_time: Optional[str] = None


def _schedule_briefing(wake_up_time: str, tz: str) -> None:
    """(Re)schedule the morning briefing when its time or the business timezone changes."""
    global _scheduled_wake_time
    key = f"{wake_up_time}@{tz}"
    if key == _scheduled_wake_time:
        return
    try:
        zone = ZoneInfo(tz)
    except Exception:
        zone, tz = ZoneInfo("UTC"), "UTC"
    try:
        hour, minute = wake_up_time.split(":")
        trigger = CronTrigger(hour=int(hour), minute=int(minute), timezone=zone)
    except (ValueError, TypeError):
        trigger, wake_up_time = CronTrigger(hour=7, minute=0, timezone=zone), "07:00"
    scheduler.add_job(daily_morning_check, trigger, id="daily_morning_check", replace_existing=True)
    _scheduled_wake_time = f"{wake_up_time}@{tz}"
    print(f"Daily morning briefing scheduled for {wake_up_time} ({tz})")


async def refresh_config() -> None:
    cfg = await llm.get_config(backend_client, force=True)
    _schedule_briefing(cfg.wake_up_time, cfg.timezone)


@asynccontextmanager
async def lifespan(app: FastAPI):
    print("AI Service starting up...")
    scheduler.start()
    await refresh_config()
    # Pick up changes saved in Settings without restarting the service.
    scheduler.add_job(refresh_config, "interval", seconds=60, id="refresh_config", replace_existing=True)
    yield
    print("AI Service shutting down...")
    scheduler.shutdown()
    await backend_client.close()
    await llm.close()


check_startup()
app = FastAPI(title="Quantify AI Service", lifespan=lifespan)
# Every endpoint except /health requires the backend's shared key.
app.middleware("http")(require_service_key)


def _unavailable(exc: Exception) -> HTTPException:
    return HTTPException(status_code=503, detail=str(exc))


class InsightRequest(BaseModel):
    query: str


class ForecastAnalysisRequest(BaseModel):
    dashboard_data: dict


@app.get("/health")
async def health_check():
    return {"status": "ok"}


@app.get("/status")
async def service_status():
    """Which provider is active and how the last call went (no secrets)."""
    await llm.get_config(backend_client)
    info = llm.status()
    job = scheduler.get_job("daily_morning_check")
    info["nextBriefing"] = job.next_run_time.isoformat() if job and job.next_run_time else None
    return info


@app.post("/reload")
async def reload_config():
    """Re-read AI settings now (the backend calls this after they are saved)."""
    await refresh_config()
    return {"status": "reloaded"}


@app.post("/selftest")
async def selftest():
    """Send a tiny prompt through the configured route (primary, then fallback)."""
    import time

    started = time.monotonic()
    try:
        message, provider = await llm.chat(
            backend_client,
            [{"role": "user", "content": "Reply with the single word: ready"}],
            feature="selftest",
            temperature=0,
        )
        return {
            "ok": True,
            "provider": provider,
            "latencyMs": int((time.monotonic() - started) * 1000),
            "reply": (message.content or "").strip()[:200],
        }
    except Exception as exc:
        return {"ok": False, "latencyMs": int((time.monotonic() - started) * 1000), "error": str(exc)[:400]}


@app.post("/insight")
async def generate_business_insight(request: InsightRequest):
    try:
        message, provider = await llm.chat(
            backend_client,
            [
                {"role": "system", "content": "You are an expert business analyst for a retail chain. Provide concise, actionable insights."},
                {"role": "user", "content": request.query},
            ],
            feature="insights",
        )
        return {"insight": message.content, "provider": provider}
    except llm.AIUnavailable as exc:
        raise _unavailable(exc)
    except Exception as exc:
        raise HTTPException(status_code=502, detail=f"AI provider error: {exc}")


@app.post("/analyze-forecast")
async def analyze_forecast(request: ForecastAnalysisRequest):
    prompt = (
        "Analyse this inventory forecast data and give a strategic summary. "
        "Highlight critical low-stock items and suggest an action plan.\n\n"
        + json.dumps(request.dashboard_data, indent=2)
    )
    try:
        message, provider = await llm.chat(
            backend_client,
            [
                {"role": "system", "content": "You are an inventory management expert."},
                {"role": "user", "content": prompt},
            ],
            feature="insights",
        )
        return {"analysis": message.content, "provider": provider}
    except llm.AIUnavailable as exc:
        raise _unavailable(exc)
    except Exception as exc:
        raise HTTPException(status_code=502, detail=f"AI provider error: {exc}")


class ForecastRequest(BaseModel):
    product_id: int
    # The backend sends "days"; older clients sent "period_days".
    period_days: int = Field(default=30, ge=1, le=365)
    days: Optional[int] = Field(default=None, ge=1, le=365)


@app.post("/forecast")
async def generate_forecast(request: ForecastRequest):
    days = request.days or request.period_days
    try:
        return await generate_demand_forecast(backend_client, request.product_id, days)
    except LookupError as exc:
        raise HTTPException(status_code=422, detail=str(exc))
    except Exception as exc:
        raise HTTPException(status_code=502, detail=f"Forecast failed: {exc}")


class ChurnAnalysisRequest(BaseModel):
    customer_data: dict
    purchase_history: list[dict] = []


@app.post("/predict-churn")
async def predict_churn(request: ChurnAnalysisRequest):
    return await analyze_churn_risk(backend_client, request.customer_data, request.purchase_history)


tools = [
    {
        "type": "function",
        "function": {
            "name": "get_inventory_status",
            "description": "Get inventory status for a specific product or all products.",
            "parameters": {
                "type": "object",
                "properties": {
                    "product_id": {
                        "type": "integer",
                        "description": "The ID of the product to check. If omitted, returns all products."
                    }
                },
                "required": []
            }
        }
    },
    {
        "type": "function",
        "function": {
            "name": "create_purchase_order",
            "description": "Create a new purchase order for a product.",
            "parameters": {
                "type": "object",
                "properties": {
                    "product_id": {
                        "type": "integer",
                        "description": "The ID of the product to order."
                    },
                    "quantity": {
                        "type": "integer",
                        "description": "The quantity to order."
                    },
                    "supplier_id": {
                        "type": "integer",
                        "description": "The ID of the supplier."
                    }
                },
                "required": ["product_id", "quantity", "supplier_id"]
            }
        }
    },
    {
        "type": "function",
        "function": {
            "name": "get_sales_report",
            "description": "Get sales report for a specific date range.",
            "parameters": {
                "type": "object",
                "properties": {
                    "start_date": {
                        "type": "string",
                        "description": "Start date in YYYY-MM-DD format."
                    },
                    "end_date": {
                        "type": "string",
                        "description": "End date in YYYY-MM-DD format."
                    }
                },
                "required": ["start_date", "end_date"]
            }
        }
    },
    {
        "type": "function",
        "function": {
            "name": "get_product_performance",
            "description": "Get product performance analytics (profit, revenue, stock coverage). Useful for finding top products or low stock items.",
            "parameters": {
                "type": "object",
                "properties": {
                    "start_date": {
                        "type": "string",
                        "description": "Start date in YYYY-MM-DD format."
                    },
                    "end_date": {
                        "type": "string",
                        "description": "End date in YYYY-MM-DD format."
                    },
                    "supplier_name": {
                        "type": "string",
                        "description": "Filter by supplier name (optional)."
                    },
                    "min_stock": {
                        "type": "integer",
                        "description": "Filter by minimum stock level (optional)."
                    }
                },
                "required": ["start_date", "end_date"]
            }
        }
    },
    {
        "type": "function",
        "function": {
            "name": "get_supplier_by_name",
            "description": "Get supplier details by name. Useful for finding supplier ID.",
            "parameters": {
                "type": "object",
                "properties": {
                    "name": {
                        "type": "string",
                        "description": "Name of the supplier."
                    }
                },
                "required": ["name"]
            }
        }
    }
]

class AgentRequest(BaseModel):
    instruction: str


TOOL_HANDLERS = {
    "get_inventory_status": lambda a: backend_client.get_inventory_status(**a),
    "create_purchase_order": lambda a: backend_client.create_purchase_order(**a),
    "get_sales_report": lambda a: backend_client.get_sales_report(**a),
    "get_product_performance": lambda a: backend_client.get_product_performance(**a),
    "get_supplier_by_name": lambda a: backend_client.get_supplier_by_name(**a),
}


@app.post("/agent/run")
async def run_agent(request: AgentRequest):
    messages: list = [
        {
            "role": "system",
            "content": "You are an autonomous agent managing a retail inventory system. Use the available tools to "
            "fulfil the user's request, chaining them when needed. Always confirm IDs (such as supplier_id) before "
            "creating orders.",
        },
        {"role": "user", "content": request.instruction},
    ]
    try:
        for _ in range(5):
            message, provider = await llm.chat(backend_client, messages, feature="agent", tools=tools)
            messages.append(message)
            if not message.tool_calls:
                return {"result": message.content, "provider": provider}
            for call in message.tool_calls:
                handler = TOOL_HANDLERS.get(call.function.name)
                try:
                    args = json.loads(call.function.arguments or "{}")
                    output = await handler(args) if handler else {"error": "Unknown function"}
                except Exception as exc:
                    output = {"error": str(exc)}
                messages.append(
                    {"tool_call_id": call.id, "role": "tool", "name": call.function.name, "content": json.dumps(output, default=str)}
                )
        return {"result": "The agent stopped after 5 steps without a final answer."}
    except llm.AIUnavailable as exc:
        raise _unavailable(exc)
    except Exception as exc:
        raise HTTPException(status_code=502, detail=f"AI provider error: {exc}")


async def daily_morning_check():
    """Proactive routine: check alerts, review yesterday's sales, broadcast a briefing."""
    print("Running daily morning check...")
    try:
        await backend_client.trigger_alert_check()
        alerts = await backend_client.get_active_alerts()
        yesterday = (datetime.now() - timedelta(days=1)).strftime("%Y-%m-%d")
        sales_report = await backend_client.get_sales_report(yesterday, yesterday)
        if not alerts and not sales_report:
            print("No active alerts and no sales data; nothing to brief.")
            return
        prompt = f"""
Daily morning check.

Yesterday's sales ({yesterday}):
{json.dumps(sales_report, indent=2)}

Active alerts:
{json.dumps(alerts, indent=2)}

1. Summarise yesterday's sales in two sentences.
2. Summarise critical inventory alerts.
3. Recommend concrete actions (e.g. "Draft a PO for Product X").
Keep the briefing short.
"""
        message, _ = await llm.chat(
            backend_client,
            [{"role": "system", "content": "You are a proactive retail assistant."}, {"role": "user", "content": prompt}],
            feature="briefing",
        )
        await backend_client.broadcast_notification(
            title="Daily Morning Briefing", message=message.content, type="INFO", permission="dashboard.view"
        )
        print("Morning briefing broadcast to dashboard users.")
    except llm.AIUnavailable as exc:
        print(f"Morning briefing skipped: {exc}")
    except Exception as exc:
        print(f"Error in daily morning check: {exc}")


if __name__ == "__main__":
    import uvicorn

    uvicorn.run(app, host="0.0.0.0", port=8001)
