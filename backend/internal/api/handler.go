// Package api provides the generated OpenAPI server types and HTTP handler implementation.
package api

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"
	"github.com/samber/oops"
	slogchi "github.com/samber/slog-chi"

	"compliance-calendar/internal/auth"
	"compliance-calendar/internal/compliance"
	"compliance-calendar/internal/store"
)

const (
	studiesBaseURL   = "/api/studies"
	supportedStudyID = "alpha"

	ErrCodeInvalidMonth        = "INVALID_MONTH"
	ErrCodeInvalidParameter    = "INVALID_PARAMETER"
	ErrCodeParticipantNotFound = "PARTICIPANT_NOT_FOUND"
	ErrCodeStudyNotFound       = "STUDY_NOT_FOUND"
	ErrCodeUnauthorized        = "UNAUTHORIZED"
	ErrCodeNotFound            = "NOT_FOUND"
	ErrCodeMethodNotAllowed    = "METHOD_NOT_ALLOWED"
	ErrCodeInternalError       = "INTERNAL_ERROR"

	monthParam = "month"
)

// RestHandler implements the generated OpenAPI ServerInterface.
type RestHandler struct {
	store         store.Store
	asOf          string
	logger        *slog.Logger
	authenticator auth.Authenticator
	authorizer    auth.Authorizer
}

// Compile-time check that *RestHandler implements ServerInterface.
var _ ServerInterface = (*RestHandler)(nil)

// Option customizes a RestHandler.
type Option func(*RestHandler)

// WithAuthenticator enables request authentication (e.g. BFF HttpOnly cookie session).
func WithAuthenticator(a auth.Authenticator) Option {
	return func(h *RestHandler) {
		h.authenticator = a
	}
}

// WithAuthorizer sets the resource-level access policy (default auth.AllowAll when auth is disabled).
func WithAuthorizer(a auth.Authorizer) Option {
	return func(h *RestHandler) {
		h.authorizer = a
	}
}

// NewRestHandler constructs a new API RestHandler.
func NewRestHandler(s store.Store, asOf string, logger *slog.Logger, opts ...Option) *RestHandler {
	if logger == nil {
		logger = slog.Default()
	}
	h := &RestHandler{
		store:      s,
		asOf:       asOf,
		logger:     logger,
		authorizer: auth.AllowAll{},
	}
	for _, opt := range opts {
		opt(h)
	}
	return h
}

// Routes mounts the OpenAPI endpoints under /api/studies with the X-As-Of header middleware.
// Parameter binding failures, unknown routes, and unsupported methods all answer with the
// same JSON ErrorResponse body as the handlers themselves.
func (h *RestHandler) Routes() http.Handler {
	r := chi.NewRouter()
	r.Use(asOfHeaderMiddleware(h.asOf))
	r.NotFound(h.notFound)
	r.MethodNotAllowed(h.methodNotAllowed)

	var middlewares []MiddlewareFunc
	if h.authenticator != nil {
		middlewares = append(middlewares, h.authMiddleware)
	}

	return HandlerWithOptions(h, ChiServerOptions{
		BaseURL:          studiesBaseURL,
		BaseRouter:       r,
		Middlewares:      middlewares,
		ErrorHandlerFunc: h.paramError,
	})
}

// GetParticipantCalendar handles GET /api/studies/{studyId}/participants/{participantId}/calendar.
func (h *RestHandler) GetParticipantCalendar(
	w http.ResponseWriter,
	r *http.Request,
	studyID string,
	participantID string,
	params GetParticipantCalendarParams,
) {
	principal, _ := auth.FromContext(r.Context())
	if !h.studyVisible(r, principal, studyID) {
		h.writeError(w, r, http.StatusNotFound,
			oops.Code(ErrCodeStudyNotFound).
				With("studyId", studyID).
				Errorf("study %q not found", studyID),
		)
		return
	}

	// A participant the caller may not see answers exactly like a missing one,
	// so IDs at other sites cannot be enumerated (OWASP API1, BOLA).
	participant, ok := h.store.GetParticipant(supportedStudyID, participantID)
	if ok {
		ok = h.authorizer.CanViewParticipant(r.Context(), principal, auth.ParticipantResource{
			StudyID:       supportedStudyID,
			ParticipantID: participant.ParticipantID,
			Site:          participant.Site,
		})
	}
	if !ok {
		h.writeError(w, r, http.StatusNotFound,
			oops.Code(ErrCodeParticipantNotFound).
				With("participantId", participantID).
				Errorf("participant %q not found", participantID),
		)
		return
	}

	month := ""
	if params.Month != nil {
		month = *params.Month
	}
	if month == "" {
		h.writeError(w, r, http.StatusBadRequest,
			oops.Code(ErrCodeInvalidMonth).
				Errorf("month query parameter is required (expected YYYY-MM)"),
		)
		return
	}

	recordsByDate := h.store.GetDailyRecords(supportedStudyID, participantID)
	evaluatedDays, err := compliance.BuildMonthCalendar(month, h.asOf, recordsByDate)
	if err != nil {
		if errors.Is(err, compliance.ErrInvalidMonth) {
			h.writeError(w, r, http.StatusBadRequest,
				oops.Code(ErrCodeInvalidMonth).
					With("month", month).
					Wrapf(err, "invalid month parameter %q", month),
			)
			return
		}

		h.writeError(w, r, http.StatusInternalServerError,
			oops.Code(ErrCodeInternalError).
				Wrapf(err, "failed to build compliance calendar"),
		)
		return
	}

	days := make([]DayCompliance, len(evaluatedDays))
	for i, d := range evaluatedDays {
		days[i] = DayCompliance{
			Date:  d.Date,
			State: DayState(d.State),
			Wear: WearStatus{
				Hours: d.Wear.Hours,
				Met:   d.Wear.Met,
			},
			Sync: SyncStatus{
				Count: d.Sync.Count,
				Met:   d.Sync.Met,
			},
		}
	}

	resp := CalendarResponse{
		ParticipantId: participant.ParticipantID,
		Site:          participant.Site,
		Month:         month,
		Days:          days,
	}

	render.Status(r, http.StatusOK)
	render.JSON(w, r, resp)
}

// ListParticipants handles GET /api/studies/{studyId}/participants.
func (h *RestHandler) ListParticipants(w http.ResponseWriter, r *http.Request, studyID string) {
	principal, _ := auth.FromContext(r.Context())
	if !h.studyVisible(r, principal, studyID) {
		h.writeError(w, r, http.StatusNotFound,
			oops.Code(ErrCodeStudyNotFound).
				With("studyId", studyID).
				Errorf("study %q not found", studyID),
		)
		return
	}

	raw := h.store.ListParticipants(supportedStudyID)
	summaries := make([]ParticipantSummary, 0, len(raw))
	for _, p := range raw {
		if !h.authorizer.CanViewParticipant(r.Context(), principal, auth.ParticipantResource{
			StudyID:       supportedStudyID,
			ParticipantID: p.ParticipantID,
			Site:          p.Site,
		}) {
			continue
		}
		summaries = append(summaries, ParticipantSummary{
			ParticipantId: p.ParticipantID,
			DeviceId:      p.DeviceID,
			Site:          p.Site,
			EnrolledOn:    p.EnrolledOn,
		})
	}

	render.Status(r, http.StatusOK)
	render.JSON(w, r, ParticipantListResponse{
		AsOf:         h.asOf,
		Participants: summaries,
	})
}

// studyVisible reports whether the study exists and the caller may see it. Both cases
// answer 404 so a forbidden study is indistinguishable from an unknown one.
func (h *RestHandler) studyVisible(r *http.Request, principal auth.Principal, studyID string) bool {
	return strings.EqualFold(studyID, supportedStudyID) &&
		h.authorizer.CanViewStudy(r.Context(), principal, supportedStudyID)
}

func (h *RestHandler) writeError(w http.ResponseWriter, r *http.Request, status int, err error) {
	var oopsErr oops.OopsError
	code := ErrCodeInternalError
	if errors.As(err, &oopsErr) {
		if c, ok := oopsErr.Code().(string); ok && c != "" {
			code = c
		}
	}

	h.logger.WarnContext(r.Context(), "request error",
		slog.Int("status", status),
		slog.String("code", code),
		slog.String("error", err.Error()),
	)

	render.Status(r, status)
	render.JSON(w, r, ErrorResponse{
		Error: err.Error(),
		Code:  code,
	})
}

// paramError converts generated-wrapper parameter binding failures (e.g. a repeated
// month query parameter) into the JSON ErrorResponse contract.
func (h *RestHandler) paramError(w http.ResponseWriter, r *http.Request, err error) {
	code := ErrCodeInvalidParameter
	var formatErr *InvalidParamFormatError
	var requiredErr *RequiredParamError
	switch {
	case errors.As(err, &formatErr) && formatErr.ParamName == monthParam,
		errors.As(err, &requiredErr) && requiredErr.ParamName == monthParam:
		code = ErrCodeInvalidMonth
	}
	h.writeError(w, r, http.StatusBadRequest, oops.Code(code).Wrapf(err, "invalid request parameter"))
}

func (h *RestHandler) notFound(w http.ResponseWriter, r *http.Request) {
	h.writeError(w, r, http.StatusNotFound,
		oops.Code(ErrCodeNotFound).With("path", r.URL.Path).Errorf("route %q not found", r.URL.Path),
	)
}

func (h *RestHandler) methodNotAllowed(w http.ResponseWriter, r *http.Request) {
	h.writeError(w, r, http.StatusMethodNotAllowed,
		oops.Code(ErrCodeMethodNotAllowed).
			With("method", r.Method).
			Errorf("method %s not allowed on %q", r.Method, r.URL.Path),
	)
}

// authMiddleware authenticates incoming API requests using the configured Authenticator
// and attaches the resulting minimal Principal to the request context.
func (h *RestHandler) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, err := h.authenticator.Authenticate(r.Context(), r)
		if err != nil {
			// Authentication details stay in the log; clients get a generic message.
			h.logger.WarnContext(r.Context(), "authentication failed", slog.String("error", err.Error()))
			h.writeError(w, r, http.StatusUnauthorized,
				oops.Code(ErrCodeUnauthorized).Errorf("authentication required"))
			return
		}

		attrs := []slog.Attr{slog.String("auth.subject", principal.Subject)}
		if principal.Role != "" {
			attrs = append(attrs, slog.String("auth.role", principal.Role))
		}
		if principal.SessionID != "" {
			attrs = append(attrs, slog.String("auth.session_id", principal.SessionID))
		}
		slogchi.AddCustomAttributes(r, attrs...)

		next.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), principal)))
	})
}

func asOfHeaderMiddleware(asOf string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-As-Of", asOf)
			next.ServeHTTP(w, r)
		})
	}
}
