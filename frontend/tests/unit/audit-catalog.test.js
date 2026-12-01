import { describe, expect, it } from 'vitest'
import {
  AUDIT_ACTIONS,
  AUDIT_FIELD_LABELS,
  TARGET_LABELS,
  getAuditCategory,
  getTargetLabel,
  safeAuditMetadata,
} from '../../src/features/audit/audit-catalog'
import { formatAuditValue } from '../../src/features/audit/audit-formatters'

describe('catálogo de auditoría de reportes', () => {
  it('reconoce admin.report.exported con categoría y campos', () => {
    const definition = AUDIT_ACTIONS['admin.report.exported']
    expect(definition.title).toBe('Reporte exportado')
    expect(definition.category).toBe('reports')
    expect(getAuditCategory(definition).label).toBe('Reportes')
    expect(definition.fields).toEqual([
      'report', 'report_id', 'format', 'scope', 'period', 'area', 'records',
    ])
  })

  it('traduce etiquetas de campos, formato y alcance', () => {
    expect(AUDIT_FIELD_LABELS.report).toBe('Informe')
    expect(AUDIT_FIELD_LABELS.format).toBe('Formato')
    expect(AUDIT_FIELD_LABELS.records).toBe('Registros exportados')
    expect(formatAuditValue('format', 'pdf')).toBe('PDF')
    expect(formatAuditValue('format', 'xlsx')).toBe('Excel (XLSX)')
    expect(formatAuditValue('scope', 'institutional')).toBe('Institucional')
    expect(formatAuditValue('scope', 'operational')).toBe('Operacional')
  })

  it('reconoce la exportación del manifiesto de un trabajo', () => {
    const definition = AUDIT_ACTIONS['download_job.items.exported']
    expect(definition.title).toBe('Manifiesto de trabajo exportado')
    expect(definition.category).toBe('jobs')
    expect(definition.fields).toEqual(['job_id', 'format', 'records', 'links_available'])
    expect(formatAuditValue('format', 'csv')).toBe('CSV')
    expect(AUDIT_FIELD_LABELS.links_available).toBe('Enlaces disponibles')
    expect(getTargetLabel('download_job')).toBe('Trabajo de descarga')
  })

  it('etiqueta el objetivo report y conserva la sanitización', () => {
    expect(getTargetLabel('report')).toBe('Reporte')
    expect(TARGET_LABELS.report).toBe('Reporte')
    const metadata = safeAuditMetadata({
      report: 'Trabajadores',
      format: 'pdf',
      records: 4,
      refresh_token: 'secreto',
      relative_path: 'ruta/fisica',
    })
    expect(metadata).toEqual({ report: 'Trabajadores', format: 'pdf', records: 4 })
  })
})
