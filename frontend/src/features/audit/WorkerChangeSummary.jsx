import { formatDate, USER_STATUS } from '../../utils/format'

const FIELD_LABELS = {
  status: 'Estado',
  area: 'Área',
  position: 'Cargo',
  first_name: 'Nombre',
  last_name: 'Apellidos',
}

function changedFields(event) {
  return Array.isArray(event?.metadata?.changed_fields) ? event.metadata.changed_fields : []
}

export function hasWorkerChange(event) {
  return Boolean(event?.metadata?.before || event?.metadata?.after)
}

function eventTitle(event, fields) {
  const personal = fields.includes('first_name') || fields.includes('last_name')
  const organizational = fields.includes('area') || fields.includes('position')
  if (event.action === 'user.profile.updated') {
    if (fields.includes('status') && organizational) return 'Trabajador actualizado'
    if (personal && organizational) return 'Perfil personal y organizativo actualizado'
    if (personal) return 'Datos personales actualizados'
    if (organizational) return 'Asignación organizativa actualizada'
    return 'Perfil actualizado'
  }
  if (event.action === 'worker.history.imported') return 'Cambio organizativo histórico'
  if (fields.includes('status') && organizational) return 'Trabajador actualizado'
  if (fields.includes('status')) return 'Estado de cuenta actualizado'
  if (organizational) return 'Asignación organizativa actualizada'
  return 'Perfil actualizado'
}

function statusLabel(value) {
  return USER_STATUS[value]?.label || value
}

function snapshotRows(snapshot, fields) {
  if (!snapshot) return []
  return fields.flatMap((field) => {
    if (field === 'status' && snapshot.status) return [{ field, value: statusLabel(snapshot.status) }]
    if (field === 'area') return [{ field, value: snapshot.area?.name || 'Sin área' }]
    if (field === 'position') return [{ field, value: snapshot.position?.name || 'Sin cargo' }]
    return []
  })
}

export default function WorkerChangeSummary({ event }) {
  const fields = changedFields(event)
  const before = snapshotRows(event.metadata?.before, fields)
  const after = snapshotRows(event.metadata?.after, fields)
  const personalChanged = fields.includes('first_name') || fields.includes('last_name')
  const visible = fields.filter((field) => field === 'status' || field === 'area' || field === 'position')
  const title = eventTitle(event, fields)

  return (
    <div className="rounded-xl border border-border bg-surface p-3 text-sm">
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <p className="font-medium text-slate-800">{title}</p>
        <p className="text-xs text-slate-500">{formatDate(event.created_at)}</p>
      </div>
      <p className="mt-0.5 text-xs text-slate-500">{event.actor_name || 'Sistema'}</p>
      {personalChanged && title !== 'Datos personales actualizados' ? (
        <p className="mt-2 text-xs text-slate-500">Datos personales actualizados</p>
      ) : null}
      {visible.length > 0 ? (
        <p className="mt-2 text-xs text-slate-500">
          Campos modificados: {visible.map((field) => FIELD_LABELS[field]).join(', ')}
        </p>
      ) : null}
      {before.length > 0 || after.length > 0 ? (
        <div className="mt-2 grid gap-2 sm:grid-cols-2">
          <div>
            <p className="text-[11px] font-semibold uppercase tracking-wide text-slate-400">Antes</p>
            {before.map(({ field, value }) => (
              <p key={field} className="mt-0.5 break-words text-slate-600">
                <span className="text-slate-400">{FIELD_LABELS[field]}: </span>
                {value}
              </p>
            ))}
          </div>
          <div>
            <p className="text-[11px] font-semibold uppercase tracking-wide text-slate-400">Después</p>
            {after.map(({ field, value }) => (
              <p key={field} className="mt-0.5 break-words font-medium text-slate-800">
                <span className="text-slate-400">{FIELD_LABELS[field]}: </span>
                {value}
              </p>
            ))}
          </div>
        </div>
      ) : null}
    </div>
  )
}
