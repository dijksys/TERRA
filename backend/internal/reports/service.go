package reports

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"terra/internal/audit"
	"terra/internal/organization"
	"terra/internal/platform/apperr"
	"terra/internal/platform/principal"
	"terra/internal/platform/rbac"
)

type Service struct {
	repo  *Repository
	org   *organization.Repository
	audit *audit.Repository
	loc   *time.Location
}

func NewService(repo *Repository, org *organization.Repository, auditRepo *audit.Repository, location *time.Location) *Service {
	if location == nil {
		location = time.UTC
	}
	return &Service{repo: repo, org: org, audit: auditRepo, loc: location}
}

var catalog = []Report{
	{ID: ReportWorkers, Title: "Trabajadores", Description: "Estado actual de los trabajadores registrados, su asignación organizativa y su distribución por área y cargo.", UsesPeriod: true, PeriodField: "Fecha de registro", Statuses: []string{"pending_profile", "active", "suspended", "disabled"}},
	{ID: ReportDownloads, Title: "Actividad de descargas", Description: "Trabajos de descarga con sus contadores, volumen procesado y snapshots organizativos históricos.", UsesPeriod: true, PeriodField: "Fecha de creación", Statuses: []string{"queued", "scanning", "downloading", "completed", "partially_completed", "failed", "waiting_authorization", "cancel_requested", "cancelled"}},
	{ID: ReportDriveConnections, Title: "Conexiones de Drive", Description: "Estado de las conexiones de Google Drive, reautorizaciones pendientes y distribución por área.", UsesPeriod: true, PeriodField: "Fecha de conexión", Statuses: []string{"connected", "reauthorization_required", "revoked", "error"}},
	{ID: ReportAudit, Title: "Auditoría institucional", Description: "Trazabilidad de acontecimientos administrativos y operativos según el alcance autorizado.", UsesPeriod: true, PeriodField: "Fecha del acontecimiento"},
	{ID: ReportOrganization, Title: "Resumen organizacional", Description: "Catálogo actual de áreas, cargos y trabajadores por área, sin filtro temporal ficticio.", Statuses: []string{"active", "inactive"}},
}

func reportByID(id string) (Report, bool) {
	for _, report := range catalog {
		if report.ID == id {
			return report, true
		}
	}
	return Report{}, false
}

func (s *Service) scopeFor(actor principal.Identity, export bool) (string, error) {
	if export {
		if actor.Can(rbac.PermReportsExport) {
			return ScopeInstitutional, nil
		}
		if actor.Can(rbac.PermReportsOperationalExport) {
			return ScopeOperational, nil
		}
	} else {
		if actor.Can(rbac.PermReportsRead) {
			return ScopeInstitutional, nil
		}
		if actor.Can(rbac.PermReportsOperationalRead) {
			return ScopeOperational, nil
		}
	}
	return "", apperr.Forbidden("No tiene permisos para consultar reportes.")
}

func allowedForScope(id, scope string) bool {
	if scope == ScopeInstitutional {
		_, ok := reportByID(id)
		return ok
	}
	switch id {
	case ReportWorkers, ReportDownloads, ReportDriveConnections, ReportAudit:
		return true
	default:
		return false
	}
}

func (s *Service) Catalog(ctx context.Context, actor principal.Identity) (*Catalog, error) {
	scope, err := s.scopeFor(actor, false)
	if err != nil {
		return nil, err
	}
	areas, err := s.org.ListAreas(ctx, true)
	if err != nil {
		return nil, err
	}
	out := Catalog{Reports: []Report{}, Areas: []AreaOption{}}
	for _, report := range catalog {
		if !allowedForScope(report.ID, scope) {
			continue
		}
		report.Scope = scope
		if report.ID == ReportAudit && scope == ScopeOperational {
			report.Title = "Auditoría operacional"
			report.Description = "Trazabilidad de trabajadores, conexiones, trabajos y políticas dentro del alcance operativo."
		}
		out.Reports = append(out.Reports, report)
	}
	for _, area := range areas {
		out.Areas = append(out.Areas, AreaOption{ID: area.ID, Name: area.Name, Status: area.Status})
	}
	return &out, nil
}

func normalizeFilter(f Filter) Filter {
	if f.Page < 1 {
		f.Page = 1
	}
	if f.Size < 1 {
		f.Size = 20
	}
	if f.Size > 100 {
		f.Size = 100
	}
	return f
}

func (s *Service) validateFilter(ctx context.Context, id string, f *Filter) error {
	report, ok := reportByID(id)
	if !ok {
		return apperr.NotFound("Informe no encontrado.")
	}
	if f.Status != "" {
		valid := false
		for _, status := range report.Statuses {
			if status == f.Status {
				valid = true
				break
			}
		}
		if !valid {
			return apperr.BadRequest("Estado inválido para este informe.")
		}
	}
	if id != ReportAudit && f.Action != "" {
		return apperr.BadRequest("El filtro de acción solo aplica a la auditoría.")
	}
	if id == ReportAudit && (f.AreaID != nil || f.PositionID != nil) {
		return apperr.BadRequest("La auditoría institucional no admite filtros organizativos.")
	}
	if id != ReportWorkers && f.PositionID != nil {
		return apperr.BadRequest("El filtro de cargo solo aplica al informe de trabajadores.")
	}
	if f.AreaID != nil {
		if _, err := s.org.GetArea(ctx, *f.AreaID); err != nil {
			return err
		}
	}
	if f.PositionID != nil {
		if _, err := s.org.GetPosition(ctx, *f.PositionID); err != nil {
			return err
		}
	}
	if !report.UsesPeriod {
		f.From, f.To = nil, nil
	}
	return nil
}

func (s *Service) Preview(ctx context.Context, actor principal.Identity, id string, f Filter) (*Result, error) {
	if _, ok := reportByID(id); !ok {
		return nil, apperr.NotFound("Informe no encontrado.")
	}
	scope, err := s.scopeFor(actor, false)
	if err != nil {
		return nil, err
	}
	if !allowedForScope(id, scope) {
		return nil, apperr.Forbidden("El informe solicitado no está disponible para su alcance.")
	}
	f = normalizeFilter(f)
	if err := s.validateFilter(ctx, id, &f); err != nil {
		return nil, err
	}
	table, err := s.query(ctx, id, scope, f, f.Size, (f.Page-1)*f.Size)
	if err != nil {
		return nil, err
	}
	return resultFromTable(id, table, f), nil
}

func (s *Service) Export(ctx context.Context, actor principal.Identity, id string, f Filter, format, ipHash string) (*ExportFile, error) {
	if format != "pdf" && format != "xlsx" {
		return nil, apperr.BadRequest("Formato de exportación inválido. Use pdf o xlsx.")
	}
	if _, ok := reportByID(id); !ok {
		return nil, apperr.NotFound("Informe no encontrado.")
	}
	scope, err := s.scopeFor(actor, true)
	if err != nil {
		return nil, err
	}
	if !allowedForScope(id, scope) {
		return nil, apperr.Forbidden("El informe solicitado no está disponible para su alcance.")
	}
	if err := s.validateFilter(ctx, id, &f); err != nil {
		return nil, err
	}
	f.Page, f.Size = 1, MaxExportRows+1
	table, err := s.query(ctx, id, scope, f, f.Size, 0)
	if err != nil {
		return nil, err
	}
	if table.total > MaxExportRows {
		return nil, apperr.BadRequest(fmt.Sprintf(
			"El informe contiene %d registros y supera el límite de %d por exportación. Aplique filtros más específicos.",
			table.total, MaxExportRows))
	}
	var data []byte
	contentType, ext := "application/pdf", "pdf"
	if format == "xlsx" {
		contentType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
		ext = "xlsx"
		data, err = buildXLSX(id, table)
	} else {
		data, err = buildPDF(table)
	}
	if err != nil {
		return nil, err
	}
	if err := s.audit.RecordStrict(ctx, audit.Event{
		ActorUserID: &actor.ID, Action: "admin.report.exported", TargetType: "report", TargetID: id,
		Metadata: map[string]any{
			"report": table.title, "report_id": id, "format": format, "scope": scope,
			"period": table.period, "area": table.area, "records": table.total,
		},
		IPHash: ipHash,
	}); err != nil {
		return nil, apperr.Internal(errors.New("no se pudo registrar la exportación en auditoría"))
	}
	name := fmt.Sprintf("terra-%s-%s.%s", id, time.Now().UTC().Format("20060102-150405"), ext)
	return &ExportFile{Name: name, ContentType: contentType, Data: data, Records: table.total}, nil
}

func (s *Service) query(ctx context.Context, id, scope string, f Filter, limit, offset int) (*tableData, error) {
	report, _ := reportByID(id)
	title := report.Title
	if id == ReportAudit && scope == ScopeOperational {
		title = "Auditoría operacional"
	}
	table := &tableData{
		title: title, scope: scope, columns: columnsFor(id),
		period: periodLabel(report, f), area: s.areaLabel(ctx, f.AreaID),
		generatedAt: time.Now().In(s.loc),
	}
	var err error
	switch id {
	case ReportWorkers:
		table.rows, table.total, err = s.repo.Workers(ctx, f, limit, offset)
		if err == nil {
			table.summary, err = s.repo.WorkerSummary(ctx, f)
		}
	case ReportDownloads:
		table.rows, table.total, err = s.repo.Downloads(ctx, f, limit, offset)
		if err == nil {
			table.summary, err = s.repo.DownloadSummary(ctx, f)
		}
	case ReportDriveConnections:
		table.rows, table.total, err = s.repo.Connections(ctx, f, limit, offset)
		if err == nil {
			table.summary, err = s.repo.ConnectionSummary(ctx, f)
		}
	case ReportOrganization:
		table.rows, table.total, table.summary, err = s.organizationData(ctx, f, limit, offset)
	case ReportAudit:
		table.rows, table.total, err = s.auditData(ctx, scope, f, limit)
		if err == nil {
			table.summary = []Summary{
				{Label: "Acontecimientos", Value: strconv.Itoa(table.total)},
				{Label: "Alcance", Value: scope},
			}
		}
	default:
		return nil, apperr.NotFound("Informe no encontrado.")
	}
	if err != nil {
		return nil, err
	}
	if table.rows == nil {
		table.rows = []map[string]any{}
	}
	for _, row := range table.rows {
		for _, column := range table.columns {
			if column.Type == "date" || column.Type == "datetime" {
				if parsed, ok := row[column.Key].(time.Time); ok {
					row[column.Key] = parsed.In(s.loc)
				}
			}
		}
	}
	if table.summary == nil {
		table.summary = []Summary{}
	}
	return table, nil
}

func (s *Service) auditData(ctx context.Context, scope string, f Filter, limit int) ([]map[string]any, int, error) {
	auditScope := audit.ScopeFull
	if scope == ScopeOperational {
		auditScope = audit.ScopeOperational
	}
	events, total, err := s.audit.List(ctx, audit.ListFilter{
		Action: f.Action, From: f.From, To: f.To, Page: f.Page, Size: limit, Scope: auditScope,
	})
	if err != nil {
		return nil, 0, err
	}
	rows := make([]map[string]any, 0, len(events))
	for _, event := range events {
		metadata := "{}"
		if len(event.Metadata) > 0 {
			parts := make([]string, 0, len(event.Metadata))
			for key, value := range event.Metadata {
				parts = append(parts, fmt.Sprintf("%s=%v", key, value))
			}
			metadata = strings.Join(parts, "; ")
		}
		rows = append(rows, map[string]any{
			"created_at": event.CreatedAt, "actor": event.ActorName, "action": event.Action,
			"target_type": event.TargetType, "target_id": event.TargetID, "metadata": metadata,
		})
	}
	return rows, total, nil
}

func (s *Service) organizationData(ctx context.Context, f Filter, limit, offset int) ([]map[string]any, int, []Summary, error) {
	areas, err := s.org.ListAreas(ctx, true)
	if err != nil {
		return nil, 0, nil, err
	}
	all := make([]map[string]any, 0, len(areas))
	var active, positions, workers int
	for _, area := range areas {
		if f.AreaID != nil && area.ID != *f.AreaID {
			continue
		}
		if f.Status != "" && area.Status != f.Status {
			continue
		}
		if area.Status == "active" {
			active++
		}
		positions += area.PositionCount
		workers += area.UserCount
		all = append(all, map[string]any{
			"area": area.Name, "status": area.Status, "positions": area.PositionCount,
			"workers": area.UserCount, "created_at": area.CreatedAt,
		})
	}
	summary := []Summary{
		{Label: "Áreas", Value: strconv.Itoa(len(all))},
		{Label: "Áreas activas", Value: strconv.Itoa(active)},
		{Label: "Cargos", Value: strconv.Itoa(positions)},
		{Label: "Trabajadores asignados", Value: strconv.Itoa(workers)},
	}
	total := len(all)
	if offset > total {
		offset = total
	}
	end := offset + limit
	if end > total {
		end = total
	}
	return append([]map[string]any{}, all[offset:end]...), total, summary, nil
}

func resultFromTable(id string, table *tableData, f Filter) *Result {
	return &Result{
		Report: id, Title: table.title, Scope: table.scope,
		PeriodLabel: table.period, AreaLabel: table.area,
		Columns: table.columns, Rows: table.rows, Summary: table.summary,
		Pagination: Page{Page: f.Page, PageSize: f.Size, Total: table.total},
	}
}

func (s *Service) areaLabel(ctx context.Context, id *uuid.UUID) string {
	if id == nil {
		return "Todas las áreas"
	}
	area, err := s.org.GetArea(ctx, *id)
	if err != nil {
		return "Área seleccionada"
	}
	return area.Name
}

func periodLabel(report Report, f Filter) string {
	if !report.UsesPeriod {
		return "Estado actual · sin filtro temporal"
	}
	from := "Inicio"
	to := "Hoy"
	if f.From != nil {
		from = f.From.Format("02/01/2006")
	}
	if f.To != nil {
		to = f.To.AddDate(0, 0, -1).Format("02/01/2006")
	}
	return from + " – " + to
}

func columnsFor(id string) []Column {
	switch id {
	case ReportWorkers:
		return []Column{
			{Key: "name", Label: "Trabajador", Type: "text"},
			{Key: "area", Label: "Área", Type: "text"},
			{Key: "position", Label: "Cargo", Type: "text"},
			{Key: "status", Label: "Estado", Type: "text"},
			{Key: "created_at", Label: "Registro", Type: "date"},
		}
	case ReportDownloads:
		return []Column{
			{Key: "id", Label: "Trabajo", Type: "text"},
			{Key: "requester", Label: "Solicitante", Type: "text"},
			{Key: "owner", Label: "Propietario Drive", Type: "text"},
			{Key: "area", Label: "Área", Type: "text"},
			{Key: "position", Label: "Cargo", Type: "text"},
			{Key: "status", Label: "Estado", Type: "text"},
			{Key: "total_items", Label: "Elementos", Type: "int"},
			{Key: "completed_items", Label: "Completados", Type: "int"},
			{Key: "skipped_items", Label: "Omitidos", Type: "int"},
			{Key: "failed_items", Label: "Fallidos", Type: "int"},
			{Key: "downloaded_bytes", Label: "Procesado", Type: "bytes"},
			{Key: "total_bytes", Label: "Total", Type: "bytes"},
			{Key: "created_at", Label: "Creado", Type: "datetime"},
			{Key: "finished_at", Label: "Finalizado", Type: "datetime"},
		}
	case ReportDriveConnections:
		return []Column{
			{Key: "worker", Label: "Trabajador", Type: "text"},
			{Key: "area", Label: "Área", Type: "text"},
			{Key: "position", Label: "Cargo", Type: "text"},
			{Key: "status", Label: "Estado", Type: "text"},
			{Key: "connected_at", Label: "Conectada", Type: "datetime"},
			{Key: "last_refreshed_at", Label: "Última actualización", Type: "datetime"},
		}
	case ReportAudit:
		return []Column{
			{Key: "created_at", Label: "Fecha", Type: "datetime"},
			{Key: "actor", Label: "Actor", Type: "text"},
			{Key: "action", Label: "Acción", Type: "text"},
			{Key: "target_type", Label: "Tipo de objetivo", Type: "text"},
			{Key: "target_id", Label: "Objetivo", Type: "text"},
			{Key: "metadata", Label: "Metadatos", Type: "text"},
		}
	case ReportOrganization:
		return []Column{
			{Key: "area", Label: "Área", Type: "text"},
			{Key: "status", Label: "Estado", Type: "text"},
			{Key: "positions", Label: "Cargos", Type: "int"},
			{Key: "workers", Label: "Trabajadores", Type: "int"},
			{Key: "created_at", Label: "Registro", Type: "date"},
		}
	}
	return []Column{}
}

func formatBytes(value int64) string {
	const unit = 1024
	if value < unit {
		return fmt.Sprintf("%d B", value)
	}
	div, exp := int64(unit), 0
	for n := value / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(value)/float64(div), "KMGTPE"[exp])
}
