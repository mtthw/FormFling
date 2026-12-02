package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"formfling/internal/config"
	"formfling/internal/models"
	"formfling/internal/services"
	"formfling/internal/spam"
	"formfling/internal/utils"
)

type SubmitHandler struct {
	emailService   services.EmailSender
	spamFilter     *spam.Filter
	rateLimiter    *emailRateLimiter
	trustedProxies []netip.Prefix
	redirectURL    string
}

func NewSubmitHandler(emailService services.EmailSender, rateLimit config.RateLimitSettings, redirectURL string, spamFilter *spam.Filter, trustedProxies ...netip.Prefix) *SubmitHandler {
	return &SubmitHandler{
		emailService:   emailService,
		spamFilter:     spamFilter,
		rateLimiter:    newEmailRateLimiter(rateLimit),
		trustedProxies: trustedProxies,
		redirectURL:    redirectURL,
	}
}

func (h *SubmitHandler) Handle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		h.handleError(w, r, "must be a post", http.StatusMethodNotAllowed)
		return
	}
	if r.ContentLength > config.MaxRequestBodyBytes {
		h.handleBodyTooLarge(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, config.MaxRequestBodyBytes)
	defer r.Body.Close()

	var formData models.FormData
	var err error

	// Parse data based on content type
	contentType := r.Header.Get("Content-Type")
	if strings.Contains(contentType, "application/json") {
		// Parse JSON request body
		formData, err = h.parseJSONRequest(r)
		if err != nil {
			if isBodyTooLarge(err) {
				h.handleBodyTooLarge(w, r)
				return
			}
			h.handleError(w, r, "failed to parse JSON", http.StatusBadRequest)
			return
		}
	} else {
		// Parse form data (default)
		if strings.HasPrefix(contentType, "multipart/form-data") {
			err = r.ParseMultipartForm(config.MaxRequestBodyBytes)
			if r.MultipartForm != nil {
				defer r.MultipartForm.RemoveAll()
			}
		} else {
			err = r.ParseForm()
		}
		if err != nil {
			if isBodyTooLarge(err) {
				h.handleBodyTooLarge(w, r)
				return
			}
			h.handleError(w, r, "failed to parse form", http.StatusBadRequest)
			return
		}
		formData = models.FormData{
			Name:           utils.CleanString(r.FormValue("name")),
			Email:          utils.CleanString(r.FormValue("email")),
			Subject:        utils.CleanString(r.FormValue("subject")),
			Message:        utils.CleanString(r.FormValue("message")),
			Phone:          utils.CleanString(r.FormValue("phone")),
			Website:        utils.CleanString(r.FormValue("website")),
			CompanyWebsite: r.FormValue("company_website"),
		}
	}

	// Quietly accept automated submissions without sending mail or using a rate-limit slot.
	if strings.TrimSpace(formData.CompanyWebsite) != "" {
		h.handleSuccess(w, r)
		return
	}

	// Validate form
	if err := utils.ValidateForm(formData); err != nil {
		h.handleError(w, r, err.Error(), http.StatusBadRequest)
		return
	}
	if h.spamFilter != nil {
		matched, err := h.spamFilter.Quarantine(formData)
		if err != nil {
			log.Printf("Error saving blocked submission: %v", err)
			h.handleError(w, r, "failed to process submission", http.StatusServiceUnavailable)
			return
		}
		if matched {
			h.handleSuccess(w, r)
			return
		}
	}
	complete, retryAfter := h.rateLimiter.reserve(clientIP(r, h.trustedProxies))
	if complete == nil {
		h.handleRateLimit(w, r, retryAfter)
		return
	}
	defer complete(false)

	// Get origin for email
	origin := r.Header.Get("Origin")
	if origin == "" {
		origin = r.Header.Get("Referer")
	}

	// Send email
	if err := h.emailService.SendEmail(formData, origin); err != nil {
		log.Printf("Error sending email: %v", err)
		h.handleError(w, r, "failed to send email", http.StatusInternalServerError)
		return
	}
	complete(true)

	h.handleSuccess(w, r)
}

func (h *SubmitHandler) handleRateLimit(w http.ResponseWriter, r *http.Request, retryAfter time.Duration) {
	if h.isAjaxRequest(r) {
		seconds := int64((retryAfter + time.Second - 1) / time.Second)
		w.Header().Set("Retry-After", strconv.FormatInt(seconds, 10))
		h.handleError(w, r, "email rate limit exceeded; try again later", http.StatusTooManyRequests)
		return
	}
	h.redirect(w, r, "form-rate-limited")
}

func (h *SubmitHandler) parseJSONRequest(r *http.Request) (models.FormData, error) {
	var formData models.FormData

	// Read the request body
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return formData, fmt.Errorf("failed to read request body: %w", err)
	}

	// Parse JSON
	if err := json.Unmarshal(body, &formData); err != nil {
		return formData, fmt.Errorf("failed to unmarshal JSON: %w", err)
	}

	// Clean the data
	formData.Name = utils.CleanString(formData.Name)
	formData.Email = utils.CleanString(formData.Email)
	formData.Subject = utils.CleanString(formData.Subject)
	formData.Message = utils.CleanString(formData.Message)
	formData.Phone = utils.CleanString(formData.Phone)
	formData.Website = utils.CleanString(formData.Website)

	return formData, nil
}

func isBodyTooLarge(err error) bool {
	var maxBytesError *http.MaxBytesError
	return errors.As(err, &maxBytesError)
}

func (h *SubmitHandler) handleBodyTooLarge(w http.ResponseWriter, r *http.Request) {
	if h.isAjaxRequest(r) {
		h.handleError(w, r, "request body too large", http.StatusRequestEntityTooLarge)
		return
	}
	h.redirect(w, r, "form-error")
}

func (h *SubmitHandler) handleSuccess(w http.ResponseWriter, r *http.Request) {
	// Check if this is an AJAX request (API mode)
	if h.isAjaxRequest(r) {
		w.Header().Set("Content-Type", "application/json")
		response := models.Response{Status: "message sent"}
		json.NewEncoder(w).Encode(response)
		return
	}

	// Handle form submission with redirect
	h.redirect(w, r, "form-success")
}

func (h *SubmitHandler) handleError(w http.ResponseWriter, r *http.Request, errorMsg string, statusCode int) {
	// Check if this is an AJAX request (API mode)
	if h.isAjaxRequest(r) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(statusCode)
		response := models.Response{Status: "error", Error: errorMsg}
		json.NewEncoder(w).Encode(response)
		return
	}

	// Handle form submission with redirect to error page
	h.redirect(w, r, "form-error")
}

func (h *SubmitHandler) redirect(w http.ResponseWriter, r *http.Request, fragment string) {
	u, err := url.Parse(h.redirectURL) // Validated at startup.
	if err != nil {
		http.Error(w, "redirect unavailable", http.StatusInternalServerError)
		return
	}
	u.Fragment = fragment
	u.RawFragment = ""
	http.Redirect(w, r, u.String(), http.StatusSeeOther)
}

func (h *SubmitHandler) isAjaxRequest(r *http.Request) bool {
	// Check for common AJAX indicators
	return r.Header.Get("X-Requested-With") == "XMLHttpRequest" ||
		strings.Contains(r.Header.Get("Content-Type"), "application/json") ||
		strings.Contains(r.Header.Get("Accept"), "application/json")
}
