package reports

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"terra/internal/platform/apperr"
	"terra/internal/platform/crypto"
	"terra/internal/platform/httpx"
	"terra/internal/platform/principal"
)

type Handler struct {
	svc      *Service
	ipSecret string
	location *time.Location
}

func NewHandler(svc *Service, ipSecret string, location *time.Location) *Handler {
	return &Handler{svc: svc, ipSecret: ipSecret, location: location}
}

func (h *Handler) ip(r *http.Request) string {
	return crypto.HashIP(httpx.ClientIP(r), h.ipSecret)
}

func (h *Handler) Catalog(w http.ResponseWriter, r *http.Request) {
	actor, ok := principal.Current(r.Context())
	if !ok {
		httpx.WriteError(w, r, apperr.Unauthorized("Sesión no válida."))
		return
	}
	catalog, err := h.svc.Catalog(r.Context(), actor)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, catalog)
}

func (h *Handler) Preview(w http.ResponseWriter, r *http.Request) {
	actor, ok := principal.Current(r.Context())
	if !ok {
		httpx.WriteError(w, r, apperr.Unauthorized("Sesión no válida."))
		return
	}
	filter, err := parseFilter(r, h.location)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	result, err := h.svc.Preview(r.Context(), actor, r.PathValue("report"), filter)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) Export(w http.ResponseWriter, r *http.Request) {
	actor, ok := principal.Current(r.Context())
	if !ok {
		httpx.WriteError(w, r, apperr.Unauthorized("Sesión no válida."))
		return
	}
	filter, err := parseFilter(r, h.location)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	file, err := h.svc.Export(r.Context(), actor, r.PathValue("report"), filter, format, h.ip(r))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", file.ContentType)
	w.Header().Set("Content-Disposition", contentDisposition(file.Name))
	w.Header().Set("Content-Length", strconv.Itoa(len(file.Data)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(file.Data)
}

func parseFilter(r *http.Request, location *time.Location) (Filter, error) {
	page, size, _ := httpx.Pagination(r)
	q := r.URL.Query()
	filter := Filter{Page: page, Size: size, Status: strings.TrimSpace(q.Get("status")), Action: strings.TrimSpace(q.Get("action"))}
	if len(filter.Status) > 50 {
		return Filter{}, apperr.BadRequest("El filtro de estado es demasiado largo.")
	}
	if len(filter.Action) > 100 {
		return Filter{}, apperr.BadRequest("El filtro de acción es demasiado largo.")
	}
	if raw := strings.TrimSpace(q.Get("area_id")); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			return Filter{}, apperr.Invalid("Identificador de área inválido.", map[string]string{"area_id": "Seleccione un área válida."})
		}
		filter.AreaID = &id
	}
	if raw := strings.TrimSpace(q.Get("position_id")); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			return Filter{}, apperr.Invalid("Identificador de cargo inválido.", map[string]string{"position_id": "Seleccione un cargo válido."})
		}
		filter.PositionID = &id
	}
	from, to, err := httpx.ParseDateRange(q, location)
	if err != nil {
		return Filter{}, err
	}
	filter.From, filter.To = from, to
	return filter, nil
}

func contentDisposition(name string) string {
	name = strings.ReplaceAll(name, "\r", "")
	name = strings.ReplaceAll(name, "\n", "")
	ascii := strings.Map(func(r rune) rune {
		if r < 0x20 || r > 0x7e || r == '"' || r == '\\' {
			return '_'
		}
		return r
	}, name)
	return fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, ascii, url.PathEscape(name))
}
