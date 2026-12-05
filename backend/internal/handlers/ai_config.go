package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"inventory/backend/internal/aiclient"
	appErrors "inventory/backend/internal/errors"
	"inventory/backend/internal/services"

	"github.com/gin-gonic/gin"
)

// AIConfigHandler serves the AI & Automation settings screen and the AI
// service's runtime configuration.
type AIConfigHandler struct {
	svc *services.AIConfigService
	// Short timeout for status/reload; long one for the live model check.
	fast *aiclient.Client
	slow *aiclient.Client
}

func NewAIConfigHandler(svc *services.AIConfigService, aiServiceURL, aiServiceKey string) *AIConfigHandler {
	return &AIConfigHandler{
		svc:  svc,
		fast: aiclient.New(aiServiceURL, aiServiceKey, 3*time.Second),
		slow: aiclient.New(aiServiceURL, aiServiceKey, 120*time.Second),
	}
}

// aiServiceStatus is what the AI service reports about the provider it is using.
type aiServiceStatus struct {
	Reachable bool           `json:"reachable"`
	Details   map[string]any `json:"details,omitempty"`
	Error     string         `json:"error,omitempty"`
}

func (h *AIConfigHandler) serviceStatus(ctx context.Context) aiServiceStatus {
	if !h.fast.Configured() {
		return aiServiceStatus{Error: "AI_SERVICE_URL is not configured"}
	}
	resp, err := h.fast.Do(ctx, http.MethodGet, "/status", nil)
	if err != nil {
		return aiServiceStatus{Error: "AI service is not reachable"}
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return aiServiceStatus{Error: "AI service rejected the backend's key (check AI_SERVICE_SHARED_KEY on both services)"}
	case http.StatusServiceUnavailable:
		return aiServiceStatus{Error: "AI service has no AI_SERVICE_SHARED_KEY configured"}
	}
	var details map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&details)
	return aiServiceStatus{Reachable: resp.StatusCode == http.StatusOK, Details: details}
}

// GetAIConfig godoc
// @Summary Get AI configuration
// @Description Returns AI provider settings (API keys are never returned), available provider presets, and the AI service's live status.
// @Tags settings
// @Produce json
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Router /settings/ai [get]
func (h *AIConfigHandler) GetAIConfig(c *gin.Context) {
	cfg, err := h.svc.Get()
	if err != nil {
		c.Error(appErrors.NewAppError("Failed to load AI settings", http.StatusInternalServerError, err))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"config":  cfg,
		"presets": services.AIProviderPresets(),
		"service": h.serviceStatus(c.Request.Context()),
	})
}

// UpdateAIConfig godoc
// @Summary Update AI configuration
// @Description Saves AI providers, feature switches and (write-only) API keys. Keys are encrypted at rest.
// @Tags settings
// @Accept json
// @Produce json
// @Param config body object true "AI configuration"
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} map[string]interface{}
// @Router /settings/ai [put]
func (h *AIConfigHandler) UpdateAIConfig(c *gin.Context) {
	var req services.AIConfigUpdate
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid payload", http.StatusBadRequest, err))
		return
	}
	userID, _ := c.Get("user_id")
	uid, _ := userID.(uint)
	cfg, err := h.svc.Save(req, uid)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, services.ErrAIValidation) {
			status = http.StatusBadRequest
		}
		c.Error(appErrors.NewAppError(err.Error(), status, err))
		return
	}
	h.notifyReload()
	c.JSON(http.StatusOK, gin.H{"config": cfg})
}

// notifyReload asks the AI service to pick up new settings immediately. Best
// effort: the service also refreshes on its own every minute.
func (h *AIConfigHandler) notifyReload() {
	if !h.fast.Configured() {
		return
	}
	if resp, err := h.fast.Do(context.Background(), http.MethodPost, "/reload", nil); err == nil {
		resp.Body.Close()
	}
}

type aiProviderProbe struct {
	Provider services.AIProviderConfig `json:"provider"`
	APIKey   string                    `json:"apiKey"`
}

// TestAIProvider godoc
// @Summary Test an AI provider
// @Description Sends a tiny prompt to the provider and reports latency and the reply. Uses the stored key when apiKey is empty.
// @Tags settings
// @Accept json
// @Produce json
// @Param probe body object true "Provider and optional API key"
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Router /settings/ai/test [post]
func (h *AIConfigHandler) TestAIProvider(c *gin.Context) {
	var req aiProviderProbe
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid payload", http.StatusBadRequest, err))
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 60*time.Second)
	defer cancel()
	c.JSON(http.StatusOK, h.svc.TestProvider(ctx, req.Provider, req.APIKey))
}

// ListAIModels godoc
// @Summary List a provider's models
// @Description Reads the model list from an OpenAI-compatible /models endpoint (works for local Ollama and LM Studio too).
// @Tags settings
// @Accept json
// @Produce json
// @Param probe body object true "Provider and optional API key"
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Router /settings/ai/models [post]
func (h *AIConfigHandler) ListAIModels(c *gin.Context) {
	var req aiProviderProbe
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid payload", http.StatusBadRequest, err))
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()
	models, err := h.svc.ListModels(ctx, req.Provider, req.APIKey)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"models": []string{}, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"models": models})
}

// GetAIRuntimeConfig godoc
// @Summary AI service runtime configuration
// @Description Decrypted provider configuration for the AI service. Only the AIService identity may call this.
// @Tags settings
// @Produce json
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Failure 403 {object} map[string]interface{}
// @Router /settings/ai/runtime [get]
func (h *AIConfigHandler) GetAIRuntimeConfig(c *gin.Context) {
	role, _ := c.Get("role")
	if role != "AIService" {
		c.Error(appErrors.NewAppError("Only the AI service may read runtime AI configuration", http.StatusForbidden, nil))
		return
	}
	rt, err := h.svc.Runtime()
	if err != nil {
		c.Error(appErrors.NewAppError("Failed to load AI runtime configuration", http.StatusInternalServerError, err))
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, rt)
}

// CheckAIService godoc
// @Summary Live AI check
// @Description Asks the AI service to send a tiny prompt through the configured primary/fallback route.
// @Tags settings
// @Produce json
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Router /settings/ai/check [post]
func (h *AIConfigHandler) CheckAIService(c *gin.Context) {
	if !h.slow.Configured() {
		c.JSON(http.StatusOK, gin.H{"ok": false, "error": "AI_SERVICE_URL is not configured"})
		return
	}
	resp, err := h.slow.Do(c.Request.Context(), http.MethodPost, "/selftest", nil)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"ok": false, "error": "AI service is not reachable"})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusServiceUnavailable {
		c.JSON(http.StatusOK, gin.H{"ok": false, "error": "The AI service rejected the backend's key. Set the same AI_SERVICE_SHARED_KEY for the backend and AI service."})
		return
	}
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		c.JSON(http.StatusOK, gin.H{"ok": false, "error": "AI service returned an unexpected response"})
		return
	}
	c.JSON(http.StatusOK, out)
}
