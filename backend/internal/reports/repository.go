package reports

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Repository struct{ pool *pgxpool.Pool }

func NewRepository(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

const workerFrom = `
	FROM users u
	LEFT JOIN areas a ON a.id = u.area_id
	LEFT JOIN positions p ON p.id = u.position_id
	WHERE EXISTS (
		SELECT 1 FROM user_roles ur JOIN system_roles sr ON sr.id = ur.role_id
		WHERE ur.user_id = u.id AND sr.key = 'user')
	AND NOT EXISTS (
		SELECT 1 FROM user_roles xur JOIN system_roles xsr ON xsr.id = xur.role_id
		WHERE xur.user_id = u.id AND xsr.key <> 'user')`

func workerWhere(f Filter) (string, []any) {
	where := workerFrom
	args := []any{}
	add := func(clause string, value any) {
		args = append(args, value)
		where += fmt.Sprintf(clause, len(args))
	}
	if f.AreaID != nil {
		add(" AND u.area_id = $%d", *f.AreaID)
	}
	if f.PositionID != nil {
		add(" AND u.position_id = $%d", *f.PositionID)
	}
	if f.Status != "" {
		add(" AND u.status = $%d", f.Status)
	}
	if f.From != nil {
		add(" AND u.created_at >= $%d", *f.From)
	}
	if f.To != nil {
		add(" AND u.created_at < $%d", *f.To)
	}
	return where, args
}

func (r *Repository) Workers(ctx context.Context, f Filter, limit, offset int) ([]map[string]any, int, error) {
	where, args := workerWhere(f)
	var total int
	if err := r.pool.QueryRow(ctx, "SELECT count(*) "+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit, offset)
	rows, err := r.pool.Query(ctx, `SELECT u.id,
		COALESCE(NULLIF(btrim(COALESCE(u.first_name,'') || ' ' || COALESCE(u.last_name,'')), ''), u.display_name, ''),
		COALESCE(a.name,'Sin área'), COALESCE(p.name,'Sin cargo'), u.status, u.created_at
		`+where+` ORDER BY u.created_at DESC, u.id LIMIT $`+strconv.Itoa(len(args)-1)+` OFFSET $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id any
		var name, area, position, status string
		var created any
		if err := rows.Scan(&id, &name, &area, &position, &status, &created); err != nil {
			return nil, 0, err
		}
		out = append(out, map[string]any{
			"id": id, "name": name, "area": area, "position": position,
			"status": status, "created_at": created,
		})
	}
	return out, total, rows.Err()
}

func (r *Repository) WorkerSummary(ctx context.Context, f Filter) ([]Summary, error) {
	where, args := workerWhere(f)
	var total, active, pending, suspended, disabled int
	if err := r.pool.QueryRow(ctx, `SELECT count(*),
		count(*) FILTER (WHERE u.status='active'),
		count(*) FILTER (WHERE u.status='pending_profile'),
		count(*) FILTER (WHERE u.status='suspended'),
		count(*) FILTER (WHERE u.status='disabled') `+where, args...).
		Scan(&total, &active, &pending, &suspended, &disabled); err != nil {
		return nil, err
	}
	summary := []Summary{
		{Label: "Trabajadores", Value: strconv.Itoa(total)},
		{Label: "Activos", Value: strconv.Itoa(active)},
		{Label: "Perfil pendiente", Value: strconv.Itoa(pending)},
		{Label: "Suspendidos", Value: strconv.Itoa(suspended)},
		{Label: "Deshabilitados", Value: strconv.Itoa(disabled)},
	}
	areaCounts, err := r.groupedCounts(ctx, "COALESCE(a.name,'Sin área')", workerFrom+strings.TrimPrefix(where, workerFrom), args)
	if err != nil {
		return nil, err
	}
	for _, item := range areaCounts {
		summary = append(summary, Summary{Label: "Área · " + item.label, Value: strconv.Itoa(item.count)})
	}
	positionCounts, err := r.groupedCounts(ctx, "COALESCE(p.name,'Sin cargo')", workerFrom+strings.TrimPrefix(where, workerFrom), args)
	if err != nil {
		return nil, err
	}
	for _, item := range positionCounts {
		summary = append(summary, Summary{Label: "Cargo · " + item.label, Value: strconv.Itoa(item.count)})
	}
	return summary, nil
}

type groupedCount struct {
	label string
	count int
}

func (r *Repository) groupedCounts(ctx context.Context, labelExpr, fromWhere string, args []any) ([]groupedCount, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+labelExpr+`, count(*) `+fromWhere+
		` GROUP BY 1 ORDER BY count(*) DESC, 1`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []groupedCount{}
	for rows.Next() {
		var item groupedCount
		if err := rows.Scan(&item.label, &item.count); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

const downloadFrom = `
	FROM download_jobs j
	JOIN users ru ON ru.id = j.requested_by_user_id
	JOIN users ou ON ou.id = j.drive_owner_user_id
	WHERE 1=1`

func downloadWhere(f Filter) (string, []any) {
	where := downloadFrom
	args := []any{}
	add := func(clause string, value any) {
		args = append(args, value)
		where += fmt.Sprintf(clause, len(args))
	}
	if f.AreaID != nil {
		add(" AND j.area_id_snapshot = $%d", *f.AreaID)
	}
	if f.Status != "" {
		add(" AND j.status = $%d", f.Status)
	}
	if f.From != nil {
		add(" AND j.created_at >= $%d", *f.From)
	}
	if f.To != nil {
		add(" AND j.created_at < $%d", *f.To)
	}
	return where, args
}

func (r *Repository) Downloads(ctx context.Context, f Filter, limit, offset int) ([]map[string]any, int, error) {
	where, args := downloadWhere(f)
	var total int
	if err := r.pool.QueryRow(ctx, "SELECT count(*) "+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit, offset)
	rows, err := r.pool.Query(ctx, `SELECT j.id::text,
		COALESCE(NULLIF(btrim(COALESCE(ru.first_name,'') || ' ' || COALESCE(ru.last_name,'')), ''), ru.display_name, ''),
		COALESCE(NULLIF(btrim(COALESCE(ou.first_name,'') || ' ' || COALESCE(ou.last_name,'')), ''), ou.display_name, ''),
		j.area_name_snapshot, j.position_name_snapshot, j.status, j.total_items, j.completed_items,
		j.skipped_items, j.failed_items, j.downloaded_bytes, j.total_bytes, j.created_at, j.finished_at
		`+where+` ORDER BY j.created_at DESC, j.id LIMIT $`+strconv.Itoa(len(args)-1)+` OFFSET $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id any
		var requester, owner, area, position, status string
		var totalItems, completed, skipped, failed int
		var downloaded, totalBytes int64
		var created, finished any
		if err := rows.Scan(&id, &requester, &owner, &area, &position, &status,
			&totalItems, &completed, &skipped, &failed, &downloaded, &totalBytes, &created, &finished); err != nil {
			return nil, 0, err
		}
		out = append(out, map[string]any{
			"id": id, "requester": requester, "owner": owner, "area": area, "position": position,
			"status": status, "total_items": totalItems, "completed_items": completed,
			"skipped_items": skipped, "failed_items": failed, "downloaded_bytes": downloaded,
			"total_bytes": totalBytes, "created_at": created, "finished_at": finished,
		})
	}
	return out, total, rows.Err()
}

func (r *Repository) DownloadSummary(ctx context.Context, f Filter) ([]Summary, error) {
	where, args := downloadWhere(f)
	var total, completedJobs, failedJobs, totalItems, completed, skipped, failed int
	var processed int64
	if err := r.pool.QueryRow(ctx, `SELECT count(*),
		count(*) FILTER (WHERE j.status='completed'),
		count(*) FILTER (WHERE j.status IN ('failed','partially_completed')),
		COALESCE(sum(j.total_items),0), COALESCE(sum(j.completed_items),0),
		COALESCE(sum(j.skipped_items),0), COALESCE(sum(j.failed_items),0),
		COALESCE(sum(j.downloaded_bytes),0) `+where, args...).
		Scan(&total, &completedJobs, &failedJobs, &totalItems, &completed, &skipped, &failed, &processed); err != nil {
		return nil, err
	}
	return []Summary{
		{Label: "Trabajos", Value: strconv.Itoa(total)},
		{Label: "Completados", Value: strconv.Itoa(completedJobs)},
		{Label: "Fallidos / parciales", Value: strconv.Itoa(failedJobs)},
		{Label: "Elementos", Value: strconv.Itoa(totalItems)},
		{Label: "Elementos completados", Value: strconv.Itoa(completed)},
		{Label: "Elementos omitidos", Value: strconv.Itoa(skipped)},
		{Label: "Elementos fallidos", Value: strconv.Itoa(failed)},
		{Label: "Volumen procesado", Value: formatBytes(processed)},
	}, nil
}

const connectionFrom = `
	FROM drive_connections c
	JOIN users u ON u.id = c.user_id
	LEFT JOIN areas a ON a.id = u.area_id
	LEFT JOIN positions p ON p.id = u.position_id
	WHERE EXISTS (
		SELECT 1 FROM user_roles ur JOIN system_roles sr ON sr.id = ur.role_id
		WHERE ur.user_id = u.id AND sr.key = 'user')
	AND NOT EXISTS (
		SELECT 1 FROM user_roles xur JOIN system_roles xsr ON xsr.id = xur.role_id
		WHERE xur.user_id = u.id AND xsr.key <> 'user')`

func connectionWhere(f Filter) (string, []any) {
	where := connectionFrom
	args := []any{}
	add := func(clause string, value any) {
		args = append(args, value)
		where += fmt.Sprintf(clause, len(args))
	}
	if f.AreaID != nil {
		add(" AND u.area_id = $%d", *f.AreaID)
	}
	if f.Status != "" {
		add(" AND c.status = $%d", f.Status)
	}
	if f.From != nil {
		add(" AND c.connected_at >= $%d", *f.From)
	}
	if f.To != nil {
		add(" AND c.connected_at < $%d", *f.To)
	}
	return where, args
}

func (r *Repository) Connections(ctx context.Context, f Filter, limit, offset int) ([]map[string]any, int, error) {
	where, args := connectionWhere(f)
	var total int
	if err := r.pool.QueryRow(ctx, "SELECT count(*) "+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit, offset)
	rows, err := r.pool.Query(ctx, `SELECT c.id::text,
		COALESCE(NULLIF(btrim(COALESCE(u.first_name,'') || ' ' || COALESCE(u.last_name,'')), ''), u.display_name, ''),
		COALESCE(a.name,'Sin área'), COALESCE(p.name,'Sin cargo'), c.status, c.connected_at, c.last_refreshed_at
		`+where+` ORDER BY c.connected_at DESC, c.id LIMIT $`+strconv.Itoa(len(args)-1)+` OFFSET $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id any
		var worker, area, position, status string
		var connected, refreshed any
		if err := rows.Scan(&id, &worker, &area, &position, &status, &connected, &refreshed); err != nil {
			return nil, 0, err
		}
		out = append(out, map[string]any{
			"id": id, "worker": worker, "area": area, "position": position,
			"status": status, "connected_at": connected, "last_refreshed_at": refreshed,
		})
	}
	return out, total, rows.Err()
}

func (r *Repository) ConnectionSummary(ctx context.Context, f Filter) ([]Summary, error) {
	where, args := connectionWhere(f)
	var total, connected, reauth, revoked, errored int
	if err := r.pool.QueryRow(ctx, `SELECT count(*),
		count(*) FILTER (WHERE c.status='connected'),
		count(*) FILTER (WHERE c.status='reauthorization_required' OR (c.status='connected' AND c.refresh_token_ciphertext IS NULL)),
		count(*) FILTER (WHERE c.status='revoked'),
		count(*) FILTER (WHERE c.status='error') `+where, args...).
		Scan(&total, &connected, &reauth, &revoked, &errored); err != nil {
		return nil, err
	}
	summary := []Summary{
		{Label: "Conexiones", Value: strconv.Itoa(total)},
		{Label: "Conectadas", Value: strconv.Itoa(connected)},
		{Label: "Requieren reautorización", Value: strconv.Itoa(reauth)},
		{Label: "Revocadas", Value: strconv.Itoa(revoked)},
		{Label: "Con error", Value: strconv.Itoa(errored)},
	}
	areaCounts, err := r.groupedCounts(ctx, "COALESCE(a.name,'Sin área')", connectionFrom+strings.TrimPrefix(where, connectionFrom), args)
	if err != nil {
		return nil, err
	}
	for _, item := range areaCounts {
		summary = append(summary, Summary{Label: "Área · " + item.label, Value: strconv.Itoa(item.count)})
	}
	return summary, nil
}
