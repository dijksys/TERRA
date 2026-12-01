// El paquete server conecta los módulos con la superficie HTTP pública. La lógica de negocio permanece
// en los casos de uso; este archivo solo mapea rutas y límites de autorización.
package server

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"terra/internal/admin"
	"terra/internal/auth"
	"terra/internal/downloads"
	"terra/internal/drive"
	"terra/internal/organization"
	"terra/internal/platform/apperr"
	"terra/internal/platform/config"
	"terra/internal/platform/httpx"
	"terra/internal/platform/principal"
	"terra/internal/platform/ratelimit"
	"terra/internal/platform/rbac"
	"terra/internal/realtime"
	"terra/internal/reports"
	"terra/internal/users"
)

type Handlers struct {
	Auth     *auth.Handler
	Users    *users.Handler
	Org      *organization.Handler
	Drive    *drive.Handler
	Download *downloads.Handler
	Admin    *admin.Handler
	Realtime *realtime.Service
	Reports  *reports.Handler
}

func New(cfg config.Config, log *slog.Logger, pool *pgxpool.Pool, h Handlers) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"status": "ok", "service": "api"})
	})
	mux.HandleFunc("GET /api/v1/ready", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		if err := pool.Ping(ctx); err != nil {
			httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]any{"status": "unavailable"})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"status": "ready"})
	})

	// --- público ---
	mux.HandleFunc("GET /api/v1/public/areas", h.Org.PublicAreas)
	mux.HandleFunc("GET /api/v1/public/areas/{areaId}/positions", h.Org.PublicPositions)
	mux.HandleFunc("GET /api/v1/public/policy", h.Drive.PolicyPublic)
	mux.HandleFunc("GET /api/v1/auth/google/start", h.Auth.GoogleStart)
	mux.HandleFunc("GET /api/v1/auth/google/callback", h.Auth.GoogleCallback)
	mux.HandleFunc("GET /api/v1/auth/google/drive/callback", h.Drive.Callback)
	mux.HandleFunc("POST /api/v1/auth/admin/login", h.Auth.AdminLogin)
	mux.Handle("GET /api/v1/realtime", h.Realtime)

	adminOpsLimiter := ratelimit.New(240, time.Minute)
	accountCreateLimiter := ratelimit.New(10, time.Minute)
	jobCreateLimiter := ratelimit.New(10, time.Minute)
	jobReadLimiter := ratelimit.New(120, time.Minute)
	fileReadLimiter := ratelimit.New(120, time.Minute)
	driveBrowseLimiter := ratelimit.New(120, time.Minute)

	limited := func(l *ratelimit.Limiter, scope string) httpx.Middleware {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				key := scope + ":" + httpx.ClientIP(r)
				if user, ok := principal.Current(r.Context()); ok {
					key = scope + ":" + user.ID.String()
				}
				if !l.Allow(key) {
					httpx.WriteError(w, r, apperr.TooManyRequests("Demasiadas solicitudes. Espere un momento."))
					return
				}
				next.ServeHTTP(w, r)
			})
		}
	}

	requireAuth := func(next http.Handler) http.Handler { return h.Auth.RequireAuth(next) }
	requireActive := func(next http.Handler) http.Handler { return h.Auth.RequireActive(next) }
	requirePermission := func(permission string) func(http.Handler) http.Handler {
		return func(next http.Handler) http.Handler {
			return h.Auth.RequirePermission(permission)(limited(adminOpsLimiter, "admin:"+permission)(next))
		}
	}
	requireAnyPermission := func(scope string, permissions ...string) func(http.Handler) http.Handler {
		return func(next http.Handler) http.Handler {
			return h.Auth.RequireAnyPermission(permissions...)(limited(adminOpsLimiter, "admin:"+scope)(next))
		}
	}

	// --- sesión y perfil propio ---
	mux.Handle("POST /api/v1/auth/logout", requireAuth(http.HandlerFunc(h.Auth.Logout)))
	mux.Handle("GET /api/v1/auth/me", requireAuth(http.HandlerFunc(h.Auth.Me)))
	mux.Handle("GET /api/v1/me", requireAuth(http.HandlerFunc(h.Auth.Me)))
	mux.Handle("PATCH /api/v1/me/profile", requireAuth(http.HandlerFunc(h.Users.UpdateProfile)))
	mux.Handle("POST /api/v1/auth/password", requireAuth(http.HandlerFunc(h.Auth.ChangePassword)))

	// --- Drive propio ---
	mux.Handle("GET /api/v1/me/drive/connection", requireAuth(requireActive(http.HandlerFunc(h.Drive.GetMine))))
	mux.Handle("POST /api/v1/me/drive/connect", requireAuth(requireActive(http.HandlerFunc(h.Drive.ConnectMine))))
	mux.Handle("DELETE /api/v1/me/drive/connection", requireAuth(requireActive(http.HandlerFunc(h.Drive.DisconnectMine))))
	mux.Handle("POST /api/v1/me/drive/consent", requireAuth(requireActive(http.HandlerFunc(h.Drive.AcceptPolicy))))

	// --- trabajos accesibles al propietario/solicitante (el admin ve todos, aplicado en el caso de uso) ---
	mux.Handle("GET /api/v1/download-jobs/summary", requireAuth(requireActive(limited(jobReadLimiter, "jobs")(http.HandlerFunc(h.Download.Summary)))))
	mux.Handle("GET /api/v1/download-jobs", requireAuth(requireActive(limited(jobReadLimiter, "jobs")(http.HandlerFunc(h.Download.List)))))
	mux.Handle("GET /api/v1/download-jobs/{id}", requireAuth(requireActive(limited(jobReadLimiter, "jobs")(http.HandlerFunc(h.Download.Get)))))
	mux.Handle("GET /api/v1/download-jobs/{id}/items", requireAuth(requireActive(limited(jobReadLimiter, "jobs")(http.HandlerFunc(h.Download.Items)))))
	mux.Handle("GET /api/v1/download-jobs/{id}/items/export", requireAuth(requireActive(limited(jobReadLimiter, "jobs")(http.HandlerFunc(h.Download.ExportItems)))))
	mux.Handle("POST /api/v1/download-jobs/{id}/cancel", requireAuth(requireActive(limited(jobReadLimiter, "jobs")(http.HandlerFunc(h.Download.Cancel)))))
	mux.Handle("GET /api/v1/files/{id}/content", requireAuth(requireActive(limited(fileReadLimiter, "files")(http.HandlerFunc(h.Download.FileContent)))))

	// --- administración ---
	mux.Handle("GET /api/v1/admin/dashboard",
		requireAuth(requirePermission(rbac.PermDashboardRead)(http.HandlerFunc(h.Admin.Dashboard))))

	mux.Handle("GET /api/v1/admin/users",
		requireAuth(requirePermission(rbac.PermUsersRead)(http.HandlerFunc(h.Admin.Users))))
	mux.Handle("GET /api/v1/admin/users/{id}",
		requireAuth(requirePermission(rbac.PermUsersRead)(http.HandlerFunc(h.Admin.User))))
	mux.Handle("PATCH /api/v1/admin/users/{id}",
		requireAuth(requirePermission(rbac.PermUsersWrite)(http.HandlerFunc(h.Admin.UpdateUser))))

	mux.Handle("GET /api/v1/admin/accounts",
		requireAuth(requirePermission(rbac.PermAccountsRead)(http.HandlerFunc(h.Admin.AdministrativeAccounts))))
	mux.Handle("POST /api/v1/admin/accounts",
		requireAuth(requirePermission(rbac.PermAccountsCreate)(limited(accountCreateLimiter, "account-create")(
			http.HandlerFunc(h.Admin.CreateAdministrativeAccount)))))
	mux.Handle("PATCH /api/v1/admin/accounts/{id}",
		requireAuth(requirePermission(rbac.PermAccountsWrite)(http.HandlerFunc(h.Admin.UpdateAdministrativeAccount))))

	mux.Handle("GET /api/v1/admin/areas",
		requireAuth(requirePermission(rbac.PermOrganizationRead)(http.HandlerFunc(h.Org.AdminAreas))))
	mux.Handle("POST /api/v1/admin/areas",
		requireAuth(requirePermission(rbac.PermOrganizationWrite)(http.HandlerFunc(h.Org.CreateArea))))
	mux.Handle("PATCH /api/v1/admin/areas/{id}",
		requireAuth(requirePermission(rbac.PermOrganizationWrite)(http.HandlerFunc(h.Org.UpdateArea))))
	mux.Handle("GET /api/v1/admin/areas/{areaId}/positions",
		requireAuth(requirePermission(rbac.PermOrganizationRead)(http.HandlerFunc(h.Org.AdminPositions))))
	mux.Handle("POST /api/v1/admin/areas/{areaId}/positions",
		requireAuth(requirePermission(rbac.PermOrganizationWrite)(http.HandlerFunc(h.Org.CreatePosition))))
	mux.Handle("PATCH /api/v1/admin/positions/{id}",
		requireAuth(requirePermission(rbac.PermOrganizationWrite)(http.HandlerFunc(h.Org.UpdatePosition))))

	mux.Handle("GET /api/v1/admin/users/{userId}/drive/connection",
		requireAuth(requirePermission(rbac.PermDriveRead)(http.HandlerFunc(h.Drive.AdminConnection))))
	mux.Handle("GET /api/v1/admin/users/{userId}/drive/folders",
		requireAuth(requirePermission(rbac.PermDriveBrowse)(limited(driveBrowseLimiter, "drive-browse")(
			http.HandlerFunc(h.Drive.AdminFolders)))))
	mux.Handle("GET /api/v1/admin/users/{userId}/drive/items",
		requireAuth(requirePermission(rbac.PermDriveBrowse)(limited(driveBrowseLimiter, "drive-browse")(
			http.HandlerFunc(h.Drive.AdminItems)))))
	mux.Handle("GET /api/v1/admin/drive-connections",
		requireAuth(requirePermission(rbac.PermDriveRead)(http.HandlerFunc(h.Drive.AdminConnections))))
	mux.Handle("POST /api/v1/admin/policies",
		requireAuth(requirePermission(rbac.PermPolicyWrite)(http.HandlerFunc(h.Drive.PublishPolicy))))

	mux.Handle("POST /api/v1/admin/users/{userId}/download-jobs",
		requireAuth(requirePermission(rbac.PermJobsCreate)(limited(jobCreateLimiter, "job-create")(
			http.HandlerFunc(h.Download.AdminCreate)))))
	mux.Handle("GET /api/v1/admin/download-jobs",
		requireAuth(requirePermission(rbac.PermJobsRead)(http.HandlerFunc(h.Download.List))))
	mux.Handle("GET /api/v1/admin/download-jobs/{id}",
		requireAuth(requirePermission(rbac.PermJobsRead)(http.HandlerFunc(h.Download.Get))))
	mux.Handle("POST /api/v1/admin/download-jobs/{id}/cancel",
		requireAuth(requirePermission(rbac.PermJobsCancel)(http.HandlerFunc(h.Download.Cancel))))
	mux.Handle("POST /api/v1/download-jobs/{id}/retry-failed",
		requireAuth(requirePermission(rbac.PermJobsRetry)(http.HandlerFunc(h.Download.Retry))))
	mux.Handle("GET /api/v1/admin/audit-events",
		requireAuth(requireAnyPermission("audit", rbac.PermAuditRead, rbac.PermAuditOperationalRead)(
			http.HandlerFunc(h.Admin.AuditEvents))))

	mux.Handle("GET /api/v1/admin/reports",
		requireAuth(requireAnyPermission("reports", rbac.PermReportsRead, rbac.PermReportsOperationalRead)(
			http.HandlerFunc(h.Reports.Catalog))))
	mux.Handle("GET /api/v1/admin/reports/{report}/preview",
		requireAuth(requireAnyPermission("reports", rbac.PermReportsRead, rbac.PermReportsOperationalRead)(
			http.HandlerFunc(h.Reports.Preview))))
	mux.Handle("GET /api/v1/admin/reports/{report}/export",
		requireAuth(requireAnyPermission("reports-export", rbac.PermReportsExport, rbac.PermReportsOperationalExport)(
			http.HandlerFunc(h.Reports.Export))))

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, http.StatusNotFound, map[string]any{
			"error": map[string]any{"code": "not_found", "message": "Recurso no encontrado."},
		})
	})

	return httpx.Chain(mux,
		httpx.RequestID,
		httpx.Logger(log),
		httpx.Recoverer(log),
		httpx.SecurityHeaders,
	)
}
