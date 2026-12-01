import { Building2, Database, FileClock, ScrollText, Users } from 'lucide-react'
import { formatBytes } from '../../utils/format'

export const REPORT_ICONS = {
  workers: Users,
  downloads: FileClock,
  drive_connections: Database,
  audit: ScrollText,
  organization: Building2,
}

export const STATUS_LABELS = {
  pending_profile: 'Perfil pendiente',
  active: 'Activo',
  suspended: 'Suspendido',
  disabled: 'Deshabilitado',
  queued: 'En cola',
  scanning: 'Escaneando',
  downloading: 'Descargando',
  completed: 'Completado',
  partially_completed: 'Parcial',
  failed: 'Fallido',
  waiting_authorization: 'Esperando autorización',
  cancel_requested: 'Cancelación solicitada',
  cancelled: 'Cancelado',
  connected: 'Conectada',
  reauthorization_required: 'Requiere reautorización',
  revoked: 'Revocada',
  error: 'Error',
  inactive: 'Inactiva',
}

export function reportValue(value, type) {
  if (value === null || value === undefined || value === '') return '—'
  if (type === 'bytes') return formatBytes(Number(value))
  if (type === 'date' || type === 'datetime') {
    const date = new Date(value)
    if (Number.isNaN(date.getTime())) return String(value)
    return new Intl.DateTimeFormat('es-PE', {
      day: '2-digit',
      month: '2-digit',
      year: 'numeric',
      ...(type === 'datetime' ? { hour: '2-digit', minute: '2-digit' } : {}),
    }).format(date)
  }
  return String(value)
}
