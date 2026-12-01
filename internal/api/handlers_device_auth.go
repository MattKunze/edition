package api

import (
	"errors"
	"net/http"

	"github.com/obra/edition/internal/service"
)

// allowRateLimited applies one per-IP rate limiter, answering 429 when the
// client is over its budget.
func allowRateLimited(w http.ResponseWriter, r *http.Request, limiter *RateLimiter) bool {
	if limiter == nil {
		return true
	}
	allowed, retryAfter := limiter.Allow(ClientIP(r))
	if !allowed {
		WriteRateLimited(w, retryAfter)
		return false
	}
	return true
}

// deviceAuthStart begins an RFC 8628 device authorization for a CLI client.
func (h *handlers) deviceAuthStart(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if h.deviceAuth == nil {
		WriteError(w, http.StatusServiceUnavailable, "device authorization is not configured")
		return
	}
	if !allowRateLimited(w, r, h.deviceStartLimiter) {
		return
	}
	var request struct {
		ClientName string `json:"client_name"`
	}
	if !decodeJSONBody(w, r, &request) {
		return
	}
	start, err := h.deviceAuth.Start(r.Context(), request.ClientName, requestOrigin(r))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, start)
}

// deviceAuthToken redeems an approved device code for an API token, with the
// exact RFC 8628 error strings.
func (h *handlers) deviceAuthToken(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if h.deviceAuth == nil {
		WriteError(w, http.StatusServiceUnavailable, "device authorization is not configured")
		return
	}
	if !allowRateLimited(w, r, h.deviceTokenLimiter) {
		return
	}
	var request struct {
		DeviceCode string `json:"device_code"`
	}
	if !decodeJSONBody(w, r, &request) {
		return
	}
	token, err := h.deviceAuth.PollToken(r.Context(), request.DeviceCode)
	if err == nil {
		WriteJSON(w, http.StatusOK, token)
		return
	}
	for _, mapped := range []struct {
		err   error
		error string
	}{
		{service.ErrDeviceAuthPending, "authorization_pending"},
		{service.ErrDeviceSlowDown, "slow_down"},
		{service.ErrDeviceAccessDenied, "access_denied"},
		{service.ErrDeviceExpired, "expired_token"},
		{service.ErrDeviceInvalidGrant, "invalid_grant"},
	} {
		if errors.Is(err, mapped.err) {
			WriteError(w, http.StatusBadRequest, mapped.error)
			return
		}
	}
	writeServiceError(w, err)
}

// deviceAuthLookup reports a pending device code to the approval screen.
func (h *handlers) deviceAuthLookup(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if h.deviceAuth == nil {
		WriteError(w, http.StatusServiceUnavailable, "device authorization is not configured")
		return
	}
	if !allowRateLimited(w, r, h.deviceApproveLimiter) {
		return
	}
	lookup, err := h.deviceAuth.Lookup(r.Context(), r.URL.Query().Get("code"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, lookup)
}

// deviceAuthApprove approves or denies a pending device code.
func (h *handlers) deviceAuthApprove(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if h.deviceAuth == nil {
		WriteError(w, http.StatusServiceUnavailable, "device authorization is not configured")
		return
	}
	if !allowRateLimited(w, r, h.deviceApproveLimiter) {
		return
	}
	var request struct {
		UserCode string `json:"user_code"`
		Approve  *bool  `json:"approve"`
	}
	if !decodeJSONBody(w, r, &request) {
		return
	}
	if request.Approve == nil {
		WriteError(w, http.StatusBadRequest, "approve is required")
		return
	}
	var userID *int64
	if claims, ok := SessionFromContext(r.Context()); ok && claims.UserID > 0 {
		id := claims.UserID
		userID = &id
	}
	status, clientName, err := h.deviceAuth.Approve(r.Context(), request.UserCode, userID, *request.Approve)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]string{"status": status, "client_name": clientName})
}
