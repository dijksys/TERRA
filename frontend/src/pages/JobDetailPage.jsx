import { useCallback, useEffect, useRef, useState } from 'react'
import { Link, useParams } from 'react-router-dom'
import { ArrowLeft, Ban, ChevronDown, Download, ExternalLink, FileSpreadsheet, FileText, RefreshCw, RotateCcw } from 'lucide-react'
import { useAuth } from '../app/AuthContext'
import { PERMISSIONS } from '../features/auth/permissions'
import { api, queryString } from '../services/api'
import {
  Alert,
  Button,
  Card,
  CardBody,
  DetailRow,
  LoadingBlock,
  PageHeader,
  Pagination,
  ProgressBar,
  Select,
  Spinner,
} from '../components/ui'
import { StatusBadge, ScopeLabel } from '../features/downloads/StatusBadge'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '../components/dropdown-menu'
import { useJobEvents } from '../features/downloads/useJobEvents'
import { formatBytes, formatDate, formatSeconds, durationBetween, isTerminal, progressIsIndeterminate, progressPercent } from '../utils/format'

const ACTIVE = ['queued', 'scanning', 'downloading', 'waiting_authorization', 'cancel_requested']

function Metric({ label, children }) {
  return (
    <div className="rounded-xl bg-muted p-3">
      <p className="text-xs text-slate-500">{label}</p>
      <p className="mt-1 text-sm font-semibold text-slate-900">{children}</p>
    </div>
  )
}

export default function JobDetailPage({ basePath }) {
  const { id } = useParams()
  const { can } = useAuth()
  const adminView = basePath.startsWith('/app/admin')
  const [job, setJob] = useState(null)
  const [items, setItems] = useState(null)
  const [itemTotal, setItemTotal] = useState(0)
  const [itemStatus, setItemStatus] = useState('')
  const [page, setPage] = useState(1)
  const [error, setError] = useState('')
  const [actionError, setActionError] = useState('')
  const [busy, setBusy] = useState(false)
  const [itemsRevision, setItemsRevision] = useState(0)
  const pageSize = 25
  const itemsReloadTimer = useRef(null)

  const onSnapshot = useCallback((payload) => {
    setJob((current) => {
      const next = { ...(current || {}), ...payload }
      const progress = payload.progress
      if (progress) {
        // El snapshot agregado es la fuente autoritativa de los contadores visibles.
        if (typeof progress.completed_items === 'number') next.completed_items = progress.completed_items
        if (typeof progress.skipped_items === 'number') next.skipped_items = progress.skipped_items
        if (typeof progress.failed_items === 'number') next.failed_items = progress.failed_items
        if (progress.status) next.status = progress.status
      }
      return next
    })
  }, [])

  const scheduleItemsReload = useCallback(() => {
    if (itemsReloadTimer.current) clearTimeout(itemsReloadTimer.current)
    itemsReloadTimer.current = setTimeout(() => {
      itemsReloadTimer.current = null
      setItemsRevision((value) => value + 1)
    }, 150)
  }, [])

  const onItemEvent = useCallback(() => {
    scheduleItemsReload()
  }, [scheduleItemsReload])

  const connected = useJobEvents(id, onSnapshot, onItemEvent)

  useEffect(() => () => {
    if (itemsReloadTimer.current) clearTimeout(itemsReloadTimer.current)
  }, [])

  const loadJob = useCallback(async () => {
    try {
      const data = await api.get(`/download-jobs/${id}`)
      setJob(data)
      setError('')
    } catch (err) {
      setError(err.message)
    }
  }, [id])

  useEffect(() => {
    loadJob()
  }, [loadJob])

  useEffect(() => {
    const controller = new AbortController()
    let active = true
    api
      .get(`/download-jobs/${id}/items${queryString({ page, page_size: pageSize, status: itemStatus })}`,
        { signal: controller.signal })
      .then((data) => {
        if (!active) return
        const total = data.pagination?.total || 0
        setItems(data.data || [])
        setItemTotal(total)
        const pages = Math.max(1, Math.ceil(total / pageSize))
        if (total > 0 && page > pages) setPage(pages)
      })
      .catch((err) => {
        if (active && err.name !== 'AbortError') setActionError(err.message)
      })
    return () => {
      active = false
      controller.abort()
    }
  }, [id, page, itemStatus, itemsRevision])

  // Respaldo REST cuando WebSocket se está reconectando: reconcilia trabajo y tabla.
  const jobStatus = job?.status
  useEffect(() => {
    if (!jobStatus || isTerminal(jobStatus) || connected) return undefined
    const tick = async () => {
      await loadJob()
      scheduleItemsReload()
    }
    const timer = setInterval(tick, 5000)
    return () => clearInterval(timer)
  }, [jobStatus, connected, loadJob, scheduleItemsReload])

  const cancel = async () => {
    setActionError('')
    setBusy(true)
    try {
      const updated = await api.post(`/download-jobs/${id}/cancel`)
      setJob(updated)
    } catch (err) {
      setActionError(err.message)
    } finally {
      setBusy(false)
    }
  }

  const retry = async () => {
    setActionError('')
    setBusy(true)
    try {
      const updated = await api.post(`/download-jobs/${id}/retry-failed`)
      setJob(updated)
    } catch (err) {
      setActionError(err.message)
    } finally {
      setBusy(false)
    }
  }

  if (!job && !error) return <LoadingBlock />
  if (error && !job) return <Alert tone="error">{error}</Alert>

  const active = ACTIVE.includes(job.status)
  const canDownload = adminView ? can(PERMISSIONS.FILES_READ) : true
  const percent = progressPercent(job)
  const progress = job.progress
  const indeterminate = progressIsIndeterminate(job) && !isTerminal(job.status)
  const progressLabel = progress && progress.byte_progress_percent !== null
    ? `${formatBytes(progress.transferred_bytes)} / ${formatBytes(progress.known_total_bytes)} · ${percent}%`
    : progress
      ? `${formatBytes(progress.transferred_bytes)} transferidos · ${progress.unknown_size_items} archivo(s) sin tamaño conocido`
      : `${job.completed_items}/${job.total_items} archivos completados`
  const tone = job.status === 'failed' ? 'bg-red-500' : job.status === 'partially_completed' ? 'bg-amber-500' : 'bg-brand-600'

  return (
    <div className="w-full min-w-0 max-w-none">
      <Link to={basePath} className="mb-4 inline-flex items-center gap-1 text-sm text-slate-500 hover:text-slate-800">
        <ArrowLeft className="h-4 w-4" /> Volver a trabajos
      </Link>
      <PageHeader
        title={`Trabajo ${job.id.slice(0, 8).toUpperCase()}`}
        description={`${job.area_name} · ${job.position_name} · solicitado por ${job.requested_by_name}`}
        actions={
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button variant="secondary" disabled={busy}>
                {busy ? <Spinner className="h-4 w-4" /> : null}
                Acciones <ChevronDown className="h-4 w-4" />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuItem icon={RefreshCw} onSelect={loadJob} disabled={busy}>
                Actualizar
              </DropdownMenuItem>
              {active && (!adminView || can(PERMISSIONS.JOBS_CANCEL)) ? (
                <>
                  <DropdownMenuSeparator />
                  <DropdownMenuItem
                    icon={Ban}
                    destructive
                    onSelect={cancel}
                    disabled={busy || job.status === 'cancel_requested'}
                  >
                    {job.status === 'cancel_requested' ? 'Cancelación solicitada' : 'Cancelar trabajo'}
                  </DropdownMenuItem>
                </>
              ) : null}
              {adminView && can(PERMISSIONS.JOBS_RETRY) && ['failed', 'partially_completed'].includes(job.status) ? (
                <DropdownMenuItem icon={RotateCcw} onSelect={retry} disabled={busy}>
                  Reintentar fallidos
                </DropdownMenuItem>
              ) : null}
            </DropdownMenuContent>
          </DropdownMenu>
        }
      />

      {actionError ? <Alert tone="error">{actionError}</Alert> : null}

      {job.status === 'waiting_authorization' ? (
        <Alert tone="warning" title="El trabajo está en espera de autorización">
          El propietario del Drive debe reconectar su cuenta de Google Drive y aceptar la política institucional vigente.
          {adminView ? (
            <>
              {' '}
              <Link className="font-semibold underline" to={`/app/admin/workers/${job.drive_owner_user_id}`}>
                Revisar trabajador
              </Link>
            </>
          ) : (
            <>
              {' '}
              <Link className="font-semibold underline" to="/app/drive">
                Reconectar Google Drive
              </Link>
            </>
          )}
        </Alert>
      ) : null}
      {job.error_message ? <Alert tone="error" title={job.error_code || 'Error del trabajo'}>{job.error_message}</Alert> : null}

      <div className="grid gap-6 @3xl:grid-cols-3">
        <Card className="@3xl:col-span-2">
          <CardBody>
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div className="flex items-center gap-2">
                <StatusBadge type="job" status={job.status} />
                <span className="text-sm text-slate-500">{ScopeLabel({ scope: job.scope_type })}</span>
              </div>
              <span className="text-sm font-medium text-slate-700">
                {job.completed_items + job.skipped_items + job.failed_items} / {job.total_items} elementos
              </span>
            </div>
            <div className="mt-4">
              <ProgressBar value={percent} tone={tone} indeterminate={indeterminate} label={progressLabel} />
            </div>
            {progress ? (
              <div className="mt-4 space-y-3">
                <div className="grid gap-3 sm:grid-cols-2 @2xl:grid-cols-4">
                  <Metric label="Bytes completados">{formatBytes(progress.completed_bytes)}</Metric>
                  <Metric label="En vuelo">{formatBytes(progress.in_flight_bytes)}</Metric>
                  <Metric label="Velocidad">{progress.download_speed_bytes_per_second > 0 ? `${formatBytes(progress.download_speed_bytes_per_second)}/s` : '—'}</Metric>
                  <Metric label="Restante">{progress.byte_progress_percent !== null ? formatSeconds(progress.eta_seconds) : 'No calculable'}</Metric>
                </div>
                <div className="grid gap-3 text-xs text-slate-600 sm:grid-cols-2 @3xl:grid-cols-4">
                  <p>Completados: <strong>{progress.completed_items}</strong></p>
                  <p>Pendientes: <strong>{progress.pending_items}</strong></p>
                  <p>En reintento: <strong>{progress.retrying_items}</strong></p>
                  <p>Descargándose: <strong>{progress.downloading_items}</strong></p>
                  <p>Omitidos: <strong>{progress.skipped_items}</strong></p>
                  <p>Fallidos: <strong>{progress.failed_items}</strong></p>
                  <p>Total conocido: <strong>{formatBytes(progress.known_total_bytes)}</strong></p>
                  <p>Sin tamaño: <strong>{progress.unknown_size_items}</strong></p>
                </div>
                {progress.scan?.folders_scanned > 0 || progress.stage === 'scanning' ? (
                  <p className="rounded-lg bg-muted px-3 py-2 text-xs text-slate-600">
                    Escaneo: {progress.scan.folders_scanned}/{progress.scan.folders_discovered} carpetas · {progress.scan.items_found} elementos encontrados · {progress.scan.downloadable_items} descargables · {progress.scan.skipped_items} omitidos
                  </p>
                ) : null}
                {progress.active_downloads?.length ? (
                  <div>
                    <h3 className="mb-2 text-xs font-semibold uppercase tracking-wide text-slate-500">Transferencias activas</h3>
                    <ul className="space-y-2">
                      {progress.active_downloads.map((item) => (
                        <li key={item.item_id} className="rounded-xl border border-slate-200 px-3 py-2">
                          <div className="flex flex-wrap items-center justify-between gap-2">
                            <span className="min-w-0 flex-1 truncate text-sm font-medium text-slate-800">{item.name}</span>
                            <span className="text-xs text-slate-500">
                              {formatBytes(item.transferred_bytes)}
                              {item.expected_bytes ? ` / ${formatBytes(item.expected_bytes)}` : ' · tamaño desconocido'}
                            </span>
                          </div>
                          {item.progress_percent !== null && item.progress_percent !== undefined ? (
                            <div className="mt-2"><ProgressBar value={item.progress_percent} /></div>
                          ) : null}
                        </li>
                      ))}
                    </ul>
                  </div>
                ) : null}
              </div>
            ) : null}
            <div className="mt-5 grid grid-cols-2 gap-3 @2xl:grid-cols-4">
              <div className="rounded-xl bg-emerald-50 p-3">
                <p className="text-xs text-emerald-700">Completados</p>
                <p className="text-xl font-semibold text-emerald-900">{job.completed_items}</p>
              </div>
              <div className="rounded-xl bg-amber-50 p-3">
                <p className="text-xs text-amber-700">Omitidos</p>
                <p className="text-xl font-semibold text-amber-900">{job.skipped_items}</p>
              </div>
              <div className="rounded-xl bg-red-50 p-3">
                <p className="text-xs text-red-700">Fallidos</p>
                <p className="text-xl font-semibold text-red-900">{job.failed_items}</p>
              </div>
              <div className="rounded-xl bg-muted p-3">
                <p className="text-xs text-slate-600">Tamaño total</p>
                <p className="text-xl font-semibold text-slate-900">{formatBytes(job.total_bytes)}</p>
              </div>
            </div>
          </CardBody>
        </Card>

        <Card>
          <CardBody>
            <h2 className="font-semibold text-slate-900">Detalles</h2>
            <dl className="mt-2 divide-y divide-slate-100">
              <DetailRow label="Trabajador">{job.drive_owner_name}</DetailRow>
              <DetailRow label="Solicitante">{job.requested_by_name}</DetailRow>
              <DetailRow label="Creado">{formatDate(job.created_at)}</DetailRow>
              <DetailRow label="Inicio">{formatDate(job.started_at)}</DetailRow>
              <DetailRow label="Fin">{formatDate(job.finished_at)}</DetailRow>
              <DetailRow label="Duración">{durationBetween(job.started_at, job.finished_at)}</DetailRow>
              <DetailRow label="Descargado">{formatBytes(job.downloaded_bytes)}</DetailRow>
            </dl>
          </CardBody>
        </Card>
      </div>

      <Card className="mt-6">
        <CardBody>
          <h2 className="font-semibold text-slate-900">Alcance del snapshot</h2>
          {job.scope_type === 'my_drive_full' ? (
            <p className="mt-2 text-sm text-slate-600">
              Se respalda la totalidad de <strong>Mi unidad</strong>, preservando todas las carpetas y archivos permitidos.
            </p>
          ) : job.roots?.length || job.file_roots?.length ? (
            <div className="mt-3 grid gap-3 @2xl:grid-cols-2">
              {job.roots?.length ? (
                <section>
                  <h3 className="text-xs font-semibold uppercase tracking-wide text-slate-500">Carpetas raíz</h3>
                  <ul className="mt-2 space-y-2">
                    {job.roots.map((root) => (
                      <li key={root.google_folder_id} className="rounded-xl bg-muted px-3 py-2 text-sm">
                        <p className="font-medium text-slate-800">Mi unidad / {root.source_path}</p>
                        <p className="text-xs text-slate-500">Drive ID: {root.google_folder_id}</p>
                      </li>
                    ))}
                  </ul>
                </section>
              ) : null}
              {job.file_roots?.length ? (
                <section>
                  <h3 className="text-xs font-semibold uppercase tracking-wide text-slate-500">Archivos individuales</h3>
                  <ul className="mt-2 space-y-2">
                    {job.file_roots.map((root) => (
                      <li key={root.google_file_id} className="rounded-xl bg-muted px-3 py-2 text-sm">
                        <p className="font-medium text-slate-800">Mi unidad / {root.source_path}</p>
                        <p className="text-xs text-slate-500">Drive ID: {root.google_file_id}</p>
                      </li>
                    ))}
                  </ul>
                </section>
              ) : null}
            </div>
          ) : (
            <p className="mt-2 text-sm text-slate-500">Sin raíces registradas.</p>
          )}
        </CardBody>
      </Card>

      <Card className="mt-6">
        <CardBody>
          <div className="mb-4 flex flex-col gap-3 @md:flex-row @md:items-center @md:justify-between">
            <h2 className="font-semibold text-slate-900">Elementos</h2>
            <div className="flex flex-wrap items-center gap-2">
              <Select
                value={itemStatus}
                onValueChange={(value) => {
                  setItemStatus(value)
                  setPage(1)
                }}
                aria-label="Filtrar elementos"
                className="@md:w-52"
              >
                <option value="">Todos</option>
                <option value="completed">Completados</option>
                <option value="pending">Pendientes</option>
                <option value="downloading">Descargando</option>
                <option value="retrying">Reintentando</option>
                <option value="skipped">Omitidos</option>
                <option value="failed">Fallidos</option>
                <option value="cancelled">Cancelados</option>
              </Select>
              <a
                href={`/api/v1/download-jobs/${id}/items/export?format=csv`}
                className="btn-secondary"
                aria-label="Exportar manifiesto completo en CSV"
              >
                <FileSpreadsheet className="h-4 w-4" /> CSV
              </a>
              <a
                href={`/api/v1/download-jobs/${id}/items/export?format=pdf`}
                className="btn-secondary"
                aria-label="Exportar manifiesto completo en PDF"
              >
                <FileText className="h-4 w-4" /> PDF
              </a>
            </div>
          </div>
          {!items ? (
            <LoadingBlock label="Cargando elementos…" />
          ) : items.length === 0 ? (
            <p className="py-6 text-center text-sm text-slate-500">No hay elementos con este filtro.</p>
          ) : (
            <>
              <div className="table-wrap">
                <table className="table">
                  <thead>
                    <tr>
                      <th>Archivo</th>
                      <th>Estado</th>
                      <th className="hidden sm:table-cell">Intentos</th>
                      <th className="hidden md:table-cell">Tamaño</th>
                      <th>Detalle</th>
                      <th className="text-right">Acción</th>
                    </tr>
                  </thead>
                  <tbody>
                    {items.map((item) => (
                      <tr key={item.id}>
                        <td>
                          <p className="max-w-md truncate font-medium text-slate-800" title={item.name}>
                            {item.name}
                          </p>
                          <p className="text-xs text-slate-500">{item.mime_type}</p>
                        </td>
                        <td><StatusBadge type="item" status={item.status} /></td>
                        <td className="hidden text-sm text-slate-600 sm:table-cell">{item.attempt_count}</td>
                        <td className="hidden whitespace-nowrap text-sm text-slate-600 md:table-cell">
                          {formatBytes(item.size_bytes)}
                        </td>
                        <td className="text-xs text-slate-500">
                          {item.error_message ? (
                            <>
                              <span className="font-medium text-slate-700">{item.error_code}</span>
                              <br />
                              {item.error_message}
                            </>
                          ) : item.sha256 ? (
                            <span className="font-mono">{item.sha256.slice(0, 16)}…</span>
                          ) : (
                            '—'
                          )}
                        </td>
                        <td className="whitespace-nowrap text-right">
                          <div className="flex flex-wrap items-center justify-end gap-2">
                            {item.source_web_view_link ? (
                              <a
                                href={item.source_web_view_link}
                                target="_blank"
                                rel="noopener noreferrer"
                                referrerPolicy="no-referrer"
                                className="btn-secondary px-3 py-1.5"
                                aria-label={`Abrir ${item.name} en Google Drive`}
                              >
                                <ExternalLink className="h-4 w-4" /> Abrir en Google Drive
                              </a>
                            ) : null}
                            {item.status === 'completed' && item.stored_file_id && canDownload ? (
                              <a
                                href={`/api/v1/files/${item.stored_file_id}/content`}
                                className="btn-secondary px-3 py-1.5"
                                aria-label={`Descargar ${item.name}`}
                              >
                                <Download className="h-4 w-4" /> Descargar
                              </a>
                            ) : item.status === 'completed' && canDownload ? (
                              <span className="text-xs text-slate-400">No disponible</span>
                            ) : item.source_web_view_link ? null : (
                              <span className="text-xs text-slate-400">—</span>
                            )}
                          </div>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              <Pagination page={page} pageSize={pageSize} total={itemTotal} onPage={setPage} />
            </>
          )}
        </CardBody>
      </Card>
    </div>
  )
}
