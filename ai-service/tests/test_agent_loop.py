import asyncio
import json
import os
import sys
from unittest.mock import AsyncMock, MagicMock, patch

sys.path.append(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
# main builds a BackendClient at import; give it credentials without touching
# sys.modules (replacing modules globally breaks the other test files).
os.environ.setdefault("AI_CLIENT_SECRET", "test-secret")

import main  # noqa: E402


def _tool_call(name: str, args: dict):
    call = MagicMock()
    call.id = "call_1"
    call.function.name = name
    call.function.arguments = json.dumps(args)
    return call


def test_agent_runs_tools_then_answers():
    first = MagicMock(tool_calls=[_tool_call("get_product_performance", {"start_date": "2026-01-01", "end_date": "2026-01-31"})], content=None)
    final = MagicMock(tool_calls=[], content="The top product is Widget A.")
    chat = AsyncMock(side_effect=[(first, "zai:glm"), (final, "zai:glm")])
    backend = MagicMock()
    backend.get_product_performance = AsyncMock(return_value=[{"product_name": "Widget A", "profit": 100}])

    with patch.object(main.llm, "chat", chat), patch.object(main, "backend_client", backend):
        result = asyncio.run(main.run_agent(main.AgentRequest(instruction="Find top product")))

    assert result == {"result": "The top product is Widget A.", "provider": "zai:glm"}
    assert chat.await_count == 2
    backend.get_product_performance.assert_awaited_once_with(start_date="2026-01-01", end_date="2026-01-31")
    # The tool output is fed back to the model on the second turn. (The list is
    # shared and later gets the final reply appended, so find the tool turn.)
    messages = chat.await_args_list[1].args[1]
    tool_turns = [m for m in messages if isinstance(m, dict) and m.get("role") == "tool"]
    assert len(tool_turns) == 1
    assert "Widget A" in tool_turns[0]["content"]


def test_agent_reports_tool_errors_to_the_model():
    first = MagicMock(tool_calls=[_tool_call("get_supplier_by_name", {"name": "Acme"})], content=None)
    final = MagicMock(tool_calls=[], content="Supplier not found.")
    chat = AsyncMock(side_effect=[(first, "p"), (final, "p")])
    backend = MagicMock()
    backend.get_supplier_by_name = AsyncMock(side_effect=RuntimeError("boom"))

    with patch.object(main.llm, "chat", chat), patch.object(main, "backend_client", backend):
        result = asyncio.run(main.run_agent(main.AgentRequest(instruction="Find Acme")))

    assert result["result"] == "Supplier not found."
    tool_turns = [m for m in chat.await_args_list[1].args[1] if isinstance(m, dict) and m.get("role") == "tool"]
    assert "boom" in tool_turns[0]["content"]


def test_agent_unavailable_when_ai_is_off():
    chat = AsyncMock(side_effect=main.llm.AIUnavailable("AI is turned off in Settings"))
    with patch.object(main.llm, "chat", chat):
        try:
            asyncio.run(main.run_agent(main.AgentRequest(instruction="anything")))
        except main.HTTPException as exc:
            assert exc.status_code == 503
        else:
            raise AssertionError("expected HTTP 503")
