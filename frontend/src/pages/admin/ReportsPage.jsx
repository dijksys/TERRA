import { useCallback, useEffect, useState } from 'react'
import { Download, FileSpreadsheet, Filter, RotateCcw } from 'lucide-react'
import { useAuth } from '../../app/AuthContext'
import { PERMISSIONS } from '../../features/auth/permissions'
import { api, queryString } from '../../services/api'
import {
  Alert,
  Badge,
  Button,
  Card,
  Input,
  CardBody,
  EmptyState,
  Field,
  LoadingBlock,
  PageHeader,
  Pagination,
  Select,
} from '../../components/ui'
import DatePicker from '../../components/DatePicker'
import { isValidDateRange } from '../../utils/date-only'
import { REPORT_ICONS, STATUS_LABELS, reportValue } from '../../features/reports/reportMeta'

const EMPTY_FILTERS = { areaId: '', positionId: '', from: '', to: '', status: '', action: '' }
const PAGE_SIZE = 25

function scopeLabel(scope) {
  return scope === 'operational' ? 'Alcance operacional' : 'Alcance institucional'
}

export default function ReportsPage() {
  const { can } = useAuth()
  const canExport = can(PERMISSIONS.REPORTS_EXPORT) || can(PERMISSIONS.REPORTS_OPERATIONAL_EXPORT)
  const [catalog, setCatalog] = useState(null)
  const [catalogError, setCatalogError] = useState('')
  const [reportId, setReportId] = useState('')
  const [draft, setDraft] = useState(EMPTY_FILTERS)
  const [applied, setApplied] = useState(EMPTY_FILTERS)
  const [filterError, setFilterError] = useState('')
  const [positions, setPositions] = useState([])
  const [loadingPositions, setLoadingPositions] = useState(false)
  const [result, setResult] = useState(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [page, setPage] = useState(1)

  useEffect(() => {
    let active = true
    api.get('/admin/reports')
      .then((data) => {
        if (!active) return
        setCatalog(data)
        setReportId((current) => current || data.data?.[0]?.id || '')
      })
      .catch((err) => active && setCatalogError(err.message))
    return () => {
      active = false
    }
  }, [])

  const report = catalog?.data?.find((item) => item.id === reportId) || null

  useEffect(() => {
    if (!reportId || reportId !== 'workers' || !draft.areaId) {
      setPositions([])
      return undefined
    }
    let active = true
    setLoadingPositions(true)
    api.get(`/admin/areas/${draft.areaId}/positions`)
      .then((data) => active && setPositions(data.data || []))
      .catch(() => active && setPositions([]))
      .finally(() => active && setLoadingPositions(false))
    return () => {
      active = false
    }
  }, [draft.areaId, reportId])

  useEffect(() => {
    if (!reportId) return undefined
    let active = true
    setLoading(true)
    setError('')
    api.get(`/admin/reports/${reportId}/preview${queryString({
      area_id: applied.areaId,
      position_id: applied.positionId,
      status: applied.status,
      action: applied.action,
      from: applied.from,
      to: applied.to,
      page,
      page_size: PAGE_SIZE,
    })}`)
      .then((data) => active && setResult(data))
      .catch((err) => active && setError(err.message))
      .finally(() => active && setLoading(false))
    return () => {
      active = false
    }
  }, [reportId, applied, page])

  const selectReport = (id) => {
    setReportId(id)
    setPage(1)
    setFilterError('')
    const next = { ...draft, status: '', positionId: '', action: '', ...(id === 'audit' ? { areaId: '' } : {}) }
    setDraft(next)
    setApplied({ ...applied, status: '', positionId: '', action: '', ...(id === 'audit' ? { areaId: '' } : {}) })
  }

  const applyFilters = (event) => {
    event.preventDefault()
    if (!isValidDateRange(draft.from, draft.to)) {
      setFilterError('El rango de fechas no es válido.')
      return
    }
    setFilterError('')
    setPage(1)
    setApplied({ ...draft })
  }

  const resetFilters = () => {
    setDraft(EMPTY_FILTERS)
    setApplied(EMPTY_FILTERS)
    setFilterError('')
    setPage(1)
  }

  const exportHref = useCallback((format) => `/api/v1/admin/reports/${reportId}/export${queryString({
    area_id: applied.areaId,
    position_id: applied.positionId,
    status: applied.status,
    action: applied.action,
    from: applied.from,
    to: applied.to,
    format,
  })}`, [applied, reportId])

  if (catalogError) {
    return <Alert tone="error">{catalogError}</Alert>
  }
  if (!catalog) {
    return <LoadingBlock label="Cargando catálogo de reportes…" />
  }

  const showArea = reportId !== 'audit'
  const showStatus = Boolean(report?.statuses?.length)
  const showDates = Boolean(report?.uses_period)
  const showPosition = reportId === 'workers'

  return (
    <div>
      <PageHeader
        title="Reportes"
        description="Consulte y exporte información institucional autorizada. Los filtros aplicados se conservan en la vista previa y en las descargas."
        actions={<Badge tone="bg-brand-50 text-brand-800">{scopeLabel(result?.scope || (can(PERMISSIONS.REPORTS_READ) ? 'institutional' : 'operational'))}</Badge>}
      />

      <section aria-labelledby="reports-catalog-title">
        <h2 id="reports-catalog-title" className="mb-3 text-sm font-semibold uppercase tracking-wide text-slate-500">
          Catálogo de informes
        </h2>
        <div className="grid gap-3 @md:grid-cols-2 @3xl:grid-cols-3">
          {catalog.data.map((item) => {
            const Icon = REPORT_ICONS[item.id] || Filter
            const selected = item.id === reportId
            return (
              <button
                key={item.id}
                type="button"
                onClick={() => selectReport(item.id)}
                aria-pressed={selected}
                className={`card min-w-0 p-4 text-left transition ${selected ? 'border-brand-600 ring-1 ring-brand-600' : 'hover:border-slate-300'}`}
              >
                <span className={`inline-flex rounded-xl p-2 ${selected ? 'bg-brand-700 text-white' : 'bg-brand-50 text-brand-700'}`}>
                  <Icon className="h-5 w-5" aria-hidden="true" />
                </span>
                <span className="mt-3 block font-semibold text-slate-900">{item.title}</span>
                <span className="mt-1 block text-sm text-slate-500">{item.description}</span>
              </button>
            )
          })}
        </div>
      </section>

      <Card className="mt-6">
        <CardBody>
          <form onSubmit={applyFilters} className="grid gap-4 @md:grid-cols-2 @3xl:grid-cols-5">
            {showArea ? (
              <Field label="Área" htmlFor="report-area">
                <Select
                  id="report-area"
                  value={draft.areaId}
                  onValueChange={(value) => setDraft((current) => ({ ...current, areaId: value, positionId: '' }))}
                >
                  <option value="">Todas las áreas</option>
                  {catalog.areas.map((area) => (
                    <option key={area.id} value={area.id}>{area.name}{area.status === 'inactive' ? ' (inactiva)' : ''}</option>
                  ))}
                </Select>
              </Field>
            ) : null}
            {showPosition ? (
              <Field label="Cargo" htmlFor="report-position">
                <Select
                  id="report-position"
                  value={draft.positionId}
                  onValueChange={(value) => setDraft((current) => ({ ...current, positionId: value }))}
                  disabled={!draft.areaId || loadingPositions}
                >
                  <option value="">{draft.areaId ? 'Todos los cargos' : 'Seleccione un área'}</option>
                  {positions.map((position) => (
                    <option key={position.id} value={position.id}>{position.name}</option>
                  ))}
                </Select>
              </Field>
            ) : null}
            {showDates ? (
              <>
                <DatePicker
                  id="report-from"
                  label="Desde"
                  value={draft.from}
                  max={draft.to || undefined}
                  onChange={(value) => setDraft((current) => ({ ...current, from: value }))}
                />
                <DatePicker
                  id="report-to"
                  label="Hasta"
                  value={draft.to}
                  min={draft.from || undefined}
                  onChange={(value) => setDraft((current) => ({ ...current, to: value }))}
                />
              </>
            ) : null}
            {reportId === 'audit' ? (
              <Field label="Acción" htmlFor="report-action" hint="Acción exacta, por ejemplo admin.report.exported.">
                <Input
                  id="report-action"
                  value={draft.action}
                  onChange={(event) => setDraft((current) => ({ ...current, action: event.target.value }))}
                  maxLength={100}
                  placeholder="Todas las acciones"
                />
              </Field>
            ) : null}
            {showStatus ? (
              <Field label="Estado" htmlFor="report-status">
                <Select
                  id="report-status"
                  value={draft.status}
                  onValueChange={(value) => setDraft((current) => ({ ...current, status: value }))}
                >
                  <option value="">Todos</option>
                  {report.statuses.map((status) => (
                    <option key={status} value={status}>{STATUS_LABELS[status] || status}</option>
                  ))}
                </Select>
              </Field>
            ) : null}
            <div className="flex flex-wrap items-end gap-2 @3xl:col-span-5">
              {filterError ? <p className="w-full text-sm text-red-700">{filterError}</p> : null}
              <Button type="submit"><Filter className="h-4 w-4" /> Aplicar</Button>
              <Button type="button" variant="secondary" onClick={resetFilters}><RotateCcw className="h-4 w-4" /> Restablecer</Button>
            </div>
          </form>
        </CardBody>
      </Card>

      <Card className="mt-6">
        <CardBody>
          <div className="mb-4 flex flex-col gap-3 @2xl:flex-row @2xl:items-start @2xl:justify-between">
            <div className="min-w-0">
              <h2 className="font-semibold text-slate-900">{result?.title || 'Resultados'}</h2>
              <p className="mt-1 text-xs text-slate-500">
                {result?.period_label} · {result?.area_label}
              </p>
            </div>
            {canExport && reportId ? (
              <div className="flex flex-wrap gap-2">
                <a className="btn-secondary" href={exportHref('pdf')}><Download className="h-4 w-4" /> Descargar PDF</a>
                <a className="btn-secondary" href={exportHref('xlsx')}><FileSpreadsheet className="h-4 w-4" /> Exportar Excel</a>
              </div>
            ) : null}
          </div>

          {error ? <Alert tone="error">{error}</Alert> : null}
          {loading ? <LoadingBlock label="Generando vista previa…" /> : null}
          {!loading && !error && result ? (
            <>
              {result.summary?.length ? (
                <div className="mb-5 grid max-h-72 gap-2 overflow-y-auto rounded-xl border border-border p-3 @sm:grid-cols-2 @3xl:grid-cols-4">
                  {result.summary.map((item) => (
                    <div key={item.label} className="min-w-0 rounded-lg bg-muted px-3 py-2">
                      <p className="truncate text-xs text-slate-500" title={item.label}>{item.label}</p>
                      <p className="mt-0.5 text-sm font-semibold text-slate-900">{item.value}</p>
                    </div>
                  ))}
                </div>
              ) : null}

              {result.data.length === 0 ? (
                <EmptyState title="Sin resultados" description="No hay registros para los filtros seleccionados." />
              ) : (
                <>
                  <div className="table-wrap">
                    <table className="table">
                      <thead>
                        <tr>
                          {result.columns.map((column) => (
                            <th key={column.key}>{column.label}</th>
                          ))}
                        </tr>
                      </thead>
                      <tbody>
                        {result.data.map((row, index) => (
                          <tr key={row.id || `${result.report}-${index}`}>
                            {result.columns.map((column) => (
                              <td key={column.key} className="align-top">
                                <span
                                  className={column.type === 'text' && String(row[column.key] ?? '').length > 40 ? 'block max-w-[22rem] truncate' : undefined}
                                  title={column.type === 'text' ? String(row[column.key] ?? '') : undefined}
                                >
                                  {column.key === 'status'
                                    ? (STATUS_LABELS[row[column.key]] || reportValue(row[column.key], column.type))
                                    : reportValue(row[column.key], column.type)}
                                </span>
                              </td>
                            ))}
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                  <Pagination page={page} pageSize={PAGE_SIZE} total={result.pagination.total} onPage={setPage} />
                </>
              )}
            </>
          ) : null}
        </CardBody>
      </Card>
    </div>
  )
}
