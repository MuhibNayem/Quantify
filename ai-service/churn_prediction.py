import json
from typing import Any, Dict, List

import llm


def heuristic_churn(purchase_history: List[Dict[str, Any]], note: str) -> Dict[str, Any]:
    history = purchase_history or []
    if not history:
        return {
            "churn_risk_score": 0.35,
            "risk_level": "Medium",
            "primary_factors": ["No purchase history recorded yet", note],
            "retention_strategy": "Offer a welcome discount to encourage the first order.",
            "suggested_discount": 5,
        }
    total_spend = sum(float(h.get("total", 0) or 0) for h in history)
    low = len(history) >= 3
    return {
        "churn_risk_score": 0.2 if low else 0.45,
        "risk_level": "Low" if low else "Medium",
        "primary_factors": [
            f"{len(history)} recent order(s) analysed",
            f"Recent spend total: {total_spend:.2f}",
            note,
        ],
        "retention_strategy": "Reward repeat purchases with targeted loyalty points."
        if low
        else "Offer a 10% loyalty voucher to encourage repeat visits.",
        "suggested_discount": 0 if low else 10,
    }


async def analyze_churn_risk(backend_client, customer_data: Dict[str, Any], purchase_history: List[Dict[str, Any]]) -> Dict[str, Any]:
    prompt = f"""
Analyse this customer's churn risk using Recency, Frequency and Monetary value (RFM).
Risk is higher when the time since the last purchase is long compared with their usual gap.

Customer profile:
{json.dumps(customer_data, indent=2)}

Recent purchases (newest first, up to 5):
{json.dumps(purchase_history[:5], indent=2)}

JSON format:
{{"churn_risk_score": <0.0-1.0>, "risk_level": "Low"|"Medium"|"High",
  "primary_factors": [<short strings>], "retention_strategy": "<one concrete action>",
  "suggested_discount": <integer percent, 0 if none>}}
"""
    try:
        message, _ = await llm.chat(
            backend_client,
            [
                {"role": "system", "content": "You are a CRM analyst for a retail business."},
                {"role": "user", "content": prompt},
            ],
            feature="churn",
            json_mode=True,
            temperature=0.2,
        )
        data = llm.parse_json(message.content)
        data["churn_risk_score"] = min(1.0, max(0.0, float(data.get("churn_risk_score", 0.5))))
        if data.get("risk_level") not in ("Low", "Medium", "High"):
            score = data["churn_risk_score"]
            data["risk_level"] = "High" if score >= 0.66 else "Medium" if score >= 0.33 else "Low"
        data["suggested_discount"] = int(data.get("suggested_discount", 0) or 0)
        data.setdefault("primary_factors", [])
        data.setdefault("retention_strategy", "")
        return data
    except llm.AIUnavailable as exc:
        return heuristic_churn(purchase_history, f"Heuristic RFM model ({exc})")
    except Exception as exc:
        print(f"LLM churn analysis failed, using heuristic: {exc}")
        return heuristic_churn(purchase_history, "Heuristic RFM model (AI provider unavailable)")
