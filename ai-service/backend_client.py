import asyncio
import os
import time
from typing import Optional, Dict, Any

from dotenv import load_dotenv

load_dotenv()

import httpx


class BackendClient:
    def __init__(self, base_url: Optional[str] = None):
        self.base_url = base_url or os.getenv("BACKEND_URL", "http://localhost:8080")
        self.keycloak_url = os.getenv("KEYCLOAK_URL", "http://keycloak:8080").rstrip("/")
        self.realm = os.getenv("KEYCLOAK_REALM", "quantify")
        self.client_id = os.getenv("AI_CLIENT_ID", "quantify-ai-service")
        self.client_secret = os.getenv("AI_CLIENT_SECRET")
        if not self.client_secret:
            raise RuntimeError("AI_CLIENT_SECRET must be set for client-credentials authentication")
        self.token: Optional[str] = None
        self.token_expires_at = 0.0
        self.client = httpx.AsyncClient(timeout=30.0)
        self._auth_lock = asyncio.Lock()

    async def _fetch_token(self):
        url = f"{self.keycloak_url}/realms/{self.realm}/protocol/openid-connect/token"
        response = await self.client.post(
            url,
            data={
                "grant_type": "client_credentials",
                "client_id": self.client_id,
                "client_secret": self.client_secret,
            },
        )
        response.raise_for_status()
        data = response.json()
        self.token = data["access_token"]
        expires_in = int(data.get("expires_in", 60))
        self.token_expires_at = time.monotonic() + max(expires_in - 30, 1)

    def _get_headers(self) -> Dict[str, str]:
        headers = {"Content-Type": "application/json"}
        if self.token:
            headers["Authorization"] = f"Bearer {self.token}"
        return headers

    async def ensure_auth(self):
        if self.token and time.monotonic() < self.token_expires_at:
            return
        async with self._auth_lock:
            if self.token and time.monotonic() < self.token_expires_at:
                return
            await self._fetch_token()

    async def get_inventory_status(self, product_id: Optional[int] = None) -> Dict[str, Any]:
        """Fetch inventory status for a product or all products."""
        await self.ensure_auth()
        url = f"{self.base_url}/api/v1/products"
        if product_id:
            url = f"{self.base_url}/api/v1/products/{product_id}"
        
        response = await self.client.get(url, headers=self._get_headers())
        response.raise_for_status()
        return response.json()

    async def create_purchase_order(self, product_id: int, quantity: int, supplier_id: int) -> Dict[str, Any]:
        """Create a draft purchase order."""
        await self.ensure_auth()
        url = f"{self.base_url}/api/v1/replenishment/purchase-orders"
        
        # We need to fetch product price first to populate unit price
        product_url = f"{self.base_url}/api/v1/products/{product_id}"
        prod_resp = await self.client.get(product_url, headers=self._get_headers())
        prod_resp.raise_for_status()
        product = prod_resp.json()
        unit_price = product.get("purchasePrice", 0)

        import datetime
        payload = {
            "supplierId": supplier_id,
            "orderDate": datetime.datetime.now().isoformat(),
            "items": [
                {
                    "productId": product_id,
                    "orderedQuantity": quantity,
                    "unitPrice": unit_price
                }
            ]
        }
        
        response = await self.client.post(url, json=payload, headers=self._get_headers())
        response.raise_for_status()
        return response.json()

    async def get_sales_report(self, start_date: str, end_date: str, product_id: Optional[int] = None) -> Dict[str, Any]:
        """Get sales report for a specific date range."""
        await self.ensure_auth()
        url = f"{self.base_url}/api/v1/reports/sales-trends"
        payload = {
            "startDate": f"{start_date}T00:00:00Z",
            "endDate": f"{end_date}T23:59:59Z",
            "groupBy": "daily"
        }
        if product_id:
            payload["productId"] = product_id
            
        response = await self.client.post(url, json=payload, headers=self._get_headers())
        response.raise_for_status()
        return response.json()

    async def trigger_alert_check(self) -> Dict[str, Any]:
        """Trigger the backend to check for alerts."""
        await self.ensure_auth()
        url = f"{self.base_url}/api/v1/alerts/check"
        response = await self.client.post(url, headers=self._get_headers())
        response.raise_for_status()
        return response.json()

    async def get_active_alerts(self) -> Dict[str, Any]:
        """Get all active alerts."""
        await self.ensure_auth()
        url = f"{self.base_url}/api/v1/alerts?status=ACTIVE"
        response = await self.client.get(url, headers=self._get_headers())
        response.raise_for_status()
        return response.json()

    async def broadcast_notification(self, title: str, message: str, type: str = "INFO", permission: str = "dashboard.view") -> Dict[str, Any]:
        """Broadcast a notification to users with a specific permission."""
        await self.ensure_auth()
        url = f"{self.base_url}/api/v1/notifications/broadcast"
        payload = {
            "title": title,
            "message": message,
            "type": type,
            "permission": permission,
            # Opening the briefing goes to the business overview.
            "payload": '{"route":"/reports?view=overview","entity":"briefing"}',
        }
        response = await self.client.post(url, json=payload, headers=self._get_headers())
        response.raise_for_status()
        return response.json()

    async def get_product_performance(self, start_date: str, end_date: str, supplier_name: Optional[str] = None, min_stock: Optional[int] = None) -> list[Dict[str, Any]]:
        """Get product performance analytics."""
        await self.ensure_auth()
        url = f"{self.base_url}/api/v1/reports/product-performance"
        params = {
            "startDate": f"{start_date}T00:00:00Z",
            "endDate": f"{end_date}T23:59:59Z"
        }
        if supplier_name:
            params["supplierName"] = supplier_name
        if min_stock is not None:
            params["minStock"] = min_stock
            
        response = await self.client.get(url, params=params, headers=self._get_headers())
        response.raise_for_status()
        return response.json()

    async def get_supplier_by_name(self, name: str) -> Dict[str, Any]:
        """Get supplier details by name."""
        await self.ensure_auth()
        # URL encode the name
        import urllib.parse
        encoded_name = urllib.parse.quote(name)
        url = f"{self.base_url}/api/v1/suppliers/name/{encoded_name}"
        
        response = await self.client.get(url, headers=self._get_headers())
        if response.status_code == 404:
            return {"error": "Supplier not found"}
        response.raise_for_status()
        return response.json()

    async def get_ai_runtime_config(self) -> Dict[str, Any]:
        """AI provider configuration saved in Settings (decrypted for this service only)."""
        await self.ensure_auth()
        url = f"{self.base_url}/api/v1/settings/ai/runtime"
        response = await self.client.get(url, headers=self._get_headers())
        response.raise_for_status()
        return response.json()

    async def get_system_settings(self) -> Dict[str, str]:
        """Fetch system settings."""
        await self.ensure_auth()
        url = f"{self.base_url}/api/v1/settings/configurations"
        try:
            response = await self.client.get(url, headers=self._get_headers())
            response.raise_for_status()
            return response.json()
        except Exception as e:
            print(f"Failed to fetch settings: {e}")
            return {}

    async def close(self):
        await self.client.aclose()
