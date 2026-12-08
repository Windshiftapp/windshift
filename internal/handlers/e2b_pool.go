package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/services"
	"windshift/internal/sso"
)

// SetE2BSecrets stores pool API keys outside the capability JSON.
func (h *ActionsHandler) SetE2BSecrets(store *repository.E2BRepository, sessionSecret string) {
	h.e2bStore = store
	if sessionSecret == "" {
		h.e2bKeys = nil
		return
	}
	h.e2bKeys = sso.NewSecretEncryptionWithInfo(sessionSecret, services.E2BPoolKeyInfo)
}

func validateRunnerPoolConfig(configStr string) (models.RunnerPoolConfig, string) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(configStr), &raw); err != nil {
		return models.RunnerPoolConfig{}, fmt.Sprintf("Invalid runner_pool config: %v", err)
	}
	for _, key := range []string{"api_key", "apiKey", "token", "e2b_api_key"} {
		if _, ok := raw[key]; ok {
			return models.RunnerPoolConfig{}, fmt.Sprintf("runner pool config must not contain %s", key)
		}
	}
	var config models.RunnerPoolConfig
	if err := json.Unmarshal([]byte(configStr), &config); err != nil {
		return models.RunnerPoolConfig{}, fmt.Sprintf("Invalid runner_pool config: %v", err)
	}
	if config.MaxConcurrentRuns < 0 {
		return models.RunnerPoolConfig{}, "max_concurrent_runs cannot be negative (0 = unlimited)"
	}
	switch config.Driver {
	case "", models.RunnerPoolDriverDocker:
		return config, ""
	case models.RunnerPoolDriverE2B:
		if !validE2BAPIBase(config.APIBaseURL) {
			return models.RunnerPoolConfig{}, "api_base_url must be an absolute URL with a host"
		}
		if config.SandboxBaseURL != "" && !validE2BAPIBase(config.SandboxBaseURL) {
			return models.RunnerPoolConfig{}, "sandbox_base_url must be an absolute URL with a host"
		}
		if strings.TrimSpace(config.TemplateID) == "" {
			return models.RunnerPoolConfig{}, "template_id is required"
		}
		if config.TimeoutSecs < 0 || config.StartupTimeoutSecs < 0 {
			return models.RunnerPoolConfig{}, "timeout values cannot be negative"
		}
		return config, ""
	default:
		return models.RunnerPoolConfig{}, fmt.Sprintf("Invalid runner pool driver: %s", config.Driver)
	}
}

func validE2BAPIBase(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && parsed.Scheme != "" && parsed.Hostname() != ""
}

func (h *ActionsHandler) e2bKeyConfigured(ctx context.Context, capabilityID int) (bool, error) {
	if h.e2bStore == nil {
		return false, fmt.Errorf("e2b key storage is not configured")
	}
	_, ok, err := h.e2bStore.APIKeyCiphertext(ctx, capabilityID)
	return ok, err
}

func (h *ActionsHandler) storeE2BAPIKey(ctx context.Context, capabilityID int, apiKey string) error {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return nil
	}
	if h.e2bStore == nil || h.e2bKeys == nil {
		return fmt.Errorf("e2b key storage is not configured")
	}
	cipher, err := h.e2bKeys.Encrypt(apiKey)
	if err != nil {
		return err
	}
	return h.e2bStore.SetAPIKey(ctx, capabilityID, cipher, time.Now().UTC())
}

// GetE2BAPIKey reports whether a pool has a stored API key. The key itself is never returned.
func (h *ActionsHandler) GetE2BAPIKey(w http.ResponseWriter, r *http.Request) {
	capability, ok := h.requireCapability(w, r)
	if !ok {
		return
	}
	if capability.CapabilityType != models.CapabilityRunnerPool {
		respondNotFound(w, r, "runner pool")
		return
	}
	configured, err := h.e2bKeyConfigured(r.Context(), capability.ID)
	if err != nil {
		respondInternalError(w, r, err)
		return
	}
	respondJSONOK(w, map[string]bool{"configured": configured})
}

// PutE2BAPIKey replaces the pool API key.
func (h *ActionsHandler) PutE2BAPIKey(w http.ResponseWriter, r *http.Request) {
	capability, ok := h.requireCapability(w, r)
	if !ok {
		return
	}
	if capability.CapabilityType != models.CapabilityRunnerPool {
		respondNotFound(w, r, "runner pool")
		return
	}
	body, ok := decodeJSON[struct {
		APIKey string `json:"api_key"`
	}](w, r)
	if !ok {
		return
	}
	if strings.TrimSpace(body.APIKey) == "" {
		respondValidationError(w, r, "api_key is required")
		return
	}
	if err := h.storeE2BAPIKey(r.Context(), capability.ID, body.APIKey); err != nil {
		respondInternalError(w, r, err)
		return
	}
	respondJSONOK(w, map[string]bool{"configured": true})
}
