package handlers

import "encoding/json"

// notificationRoute builds a Notification.Payload that tells the client
// exactly where to go when the notification is opened.
func notificationRoute(route, entity string, id uint) string {
	b, _ := json.Marshal(map[string]any{"route": route, "entity": entity, "id": id})
	return string(b)
}
