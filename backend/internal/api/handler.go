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
	ErrCodeNotFound            = "NOT_FOUND"
	ErrCodeMethodNotAllowed    = "METHOD_NOT_ALLOWED"
	ErrCodeInternalError       = "INTERNAL_ERROR"

	monthParam = "month"
)

// RestHandler implements the generated OpenAPI ServerInterface.
type RestHandler struct {
	store  store.Store
	asOf   string
	logger *slog.Logger
}

// Compile-time check that *RestHandler implements ServerInterface.
var _ ServerInterface = (*RestHandler)(nil)

// NewRestHandler constructs a new API RestHandler.
func NewRestHandler(s store.Store, asOf string, logger *slog.Logger) *RestHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &RestHandler{
		store:  s,
		asOf:   asOf,
		logger: logger,
	}
}

// Routes mounts the OpenAPI endpoints under /api/studies with the X-As-Of header middleware.
// Parameter binding failures, unknown routes, and unsupported methods all answer with the
// same JSON ErrorResponse body as the handlers themselves.
func (h *RestHandler) Routes() http.Handler {
	r := chi.NewRouter()
	r.Use(asOfHeaderMiddleware(h.asOf))
	r.NotFound(h.notFound)
	r.MethodNotAllowed(h.methodNotAllowed)
	return HandlerWithOptions(h, ChiServerOptions{
		BaseURL:          studiesBaseURL,
		BaseRouter:       r,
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
	if !strings.EqualFold(studyID, supportedStudyID) {
		h.writeError(w, r, http.StatusNotFound,
			oops.Code(ErrCodeStudyNotFound).
				With("studyId", studyID).
				Errorf("study %q not found", studyID),
		)
		return
	}

	participant, ok := h.store.GetParticipant(participantID)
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

	recordsByDate := h.store.GetDailyRecords(participantID)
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
	if !strings.EqualFold(studyID, supportedStudyID) {
		h.writeError(w, r, http.StatusNotFound,
			oops.Code(ErrCodeStudyNotFound).
				With("studyId", studyID).
				Errorf("study %q not found", studyID),
		)
		return
	}

	raw := h.store.ListParticipants()
	summaries := make([]ParticipantSummary, len(raw))
	for i, p := range raw {
		summaries[i] = ParticipantSummary{
			ParticipantId: p.ParticipantID,
			DeviceId:      p.DeviceID,
			Site:          p.Site,
			EnrolledOn:    p.EnrolledOn,
		}
	}

	render.Status(r, http.StatusOK)
	render.JSON(w, r, ParticipantListResponse{
		AsOf:         h.asOf,
		Participants: summaries,
	})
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

func asOfHeaderMiddleware(asOf string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-As-Of", asOf)
			next.ServeHTTP(w, r)
		})
	}
}
