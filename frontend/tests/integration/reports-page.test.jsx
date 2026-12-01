import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { act } from 'react'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import ReportsPage from '../../src/pages/admin/ReportsPage'
import { api } from '../../src/services/api'

const auth = vi.hoisted(() => ({ permissions: [] }))

vi.mock('../../src/app/AuthContext', () => ({
  useAuth: () => ({ can: (permission) => auth.permissions.includes(permission) }),
}))
vi.mock('../../src/services/api', async (importOriginal) => {
  const actual = await importOriginal()
  return { ...actual, api: { get: vi.fn() } }
})

const catalog = {
  data: [
    { id: 'workers', title: 'Trabajadores', description: 'Estado actual de trabajadores.', uses_period: true, period_field: 'Fecha de registro', statuses: ['active', 'suspended'], scope: 'institutional' },
    { id: 'downloads', title: 'Actividad de descargas', description: 'Trabajos y snapshots.', uses_period: true, period_field: 'Fecha de creación', statuses: ['completed', 'failed'], scope: 'institutional' },
    { id: 'drive_connections', title: 'Conexiones de Drive', description: 'Estado de conexiones.', uses_period: true, period_field: 'Fecha de conexión', statuses: ['connected'], scope: 'institutional' },
    { id: 'audit', title: 'Auditoría institucional', description: 'Trazabilidad.', uses_period: true, period_field: 'Fecha del acontecimiento', statuses: [], scope: 'institutional' },
    { id: 'organization', title: 'Resumen organizacional', description: 'Catálogo actual.', uses_period: false, statuses: ['active'], scope: 'institutional' },
  ],
  areas: [
    { id: 'area-1', name: 'Recursos Humanos', status: 'active' },
    { id: 'area-2', name: 'Sistemas', status: 'inactive' },
  ],
}

function preview(report) {
  return {
    report,
    title: report === 'downloads' ? 'Actividad de descargas' : 'Trabajadores',
    scope: 'institutional',
    period_label: 'Todo el periodo',
    area_label: 'Todas las áreas',
    columns: report === 'downloads'
      ? [{ key: 'id', label: 'Trabajo', type: 'text' }, { key: 'status', label: 'Estado', type: 'text' }]
      : [{ key: 'name', label: 'Trabajador', type: 'text' }, { key: 'status', label: 'Estado', type: 'text' }],
    data: report === 'downloads'
      ? [{ id: 'job-1', status: 'completed' }]
      : [{ id: 'worker-1', name: 'María Rodríguez', status: 'active' }],
    summary: [{ label: 'Trabajadores', value: '1' }],
    pagination: { page: 1, page_size: 25, total: 1 },
  }
}

function mockApi() {
  api.get.mockImplementation((path) => {
    if (path === '/admin/reports') return Promise.resolve(catalog)
    if (path.includes('/preview')) {
      const report = path.split('/admin/reports/')[1].split('/')[0]
      return Promise.resolve(preview(report))
    }
    if (path === '/admin/areas/area-1/positions') {
      return Promise.resolve({ data: [{ id: 'position-1', name: 'Analista' }] })
    }
    return Promise.reject(new Error(`ruta inesperada ${path}`))
  })
}

function renderPage() {
  return render(<MemoryRouter><ReportsPage /></MemoryRouter>)
}

async function chooseSelect(label, option) {
  const trigger = screen.getByLabelText(label)
  fireEvent.pointerDown(trigger, { button: 0, ctrlKey: false })
  fireEvent.click(trigger)
  fireEvent.click(await screen.findByRole('option', { name: option }))
}

describe('Página de Reportes', () => {
  beforeEach(() => {
    auth.permissions = ['admin.dashboard.read', 'admin.reports.read', 'admin.reports.export', 'admin.organization.read']
    api.get.mockReset()
    mockApi()
  })

  it('presenta el catálogo, la vista previa y enlaces de exportación', async () => {
    renderPage()
    expect(await screen.findByText('Catálogo de informes')).toBeInTheDocument()
    await waitFor(() => expect(api.get).toHaveBeenCalledWith(expect.stringContaining('/admin/reports/workers/preview')))
    expect(await screen.findByText('María Rodríguez')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Trabajadores/ })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Descargar PDF' }).getAttribute('href')).toContain('/admin/reports/workers/export?format=pdf')
    expect(screen.getByRole('link', { name: 'Exportar Excel' }).getAttribute('href')).toContain('format=xlsx')
    expect(screen.getByText('Alcance institucional')).toBeInTheDocument()
  })

  it('cambia de informe, aplica área y estado y restablece los filtros', async () => {
    renderPage()
    await screen.findByText('María Rodríguez')

    fireEvent.click(screen.getByRole('button', { name: /Actividad de descargas/ }))
    expect(await screen.findByText('job-1')).toBeInTheDocument()
    expect(api.get).toHaveBeenLastCalledWith(expect.stringContaining('/admin/reports/downloads/preview'))

    await chooseSelect('Área', 'Recursos Humanos')
    await chooseSelect('Estado', 'Completado')
    fireEvent.click(screen.getByRole('button', { name: /Aplicar/ }))
    await waitFor(() => expect(api.get).toHaveBeenLastCalledWith(expect.stringMatching(/area_id=area-1.*status=completed/)))

    fireEvent.click(screen.getByRole('button', { name: /Restablecer/ }))
    await waitFor(() => expect(api.get).toHaveBeenLastCalledWith(expect.not.stringContaining('area_id=')))
  })

  it('muestra estados de error y vacío', async () => {
    const first = renderPage()
    await screen.findByText('María Rodríguez')
    first.unmount()

    api.get.mockImplementation((path) => {
      if (path === '/admin/reports') return Promise.resolve(catalog)
      if (path.includes('/preview')) return Promise.reject(new Error('reporte no disponible'))
      return Promise.reject(new Error('ruta inesperada'))
    })
    const second = renderPage()
    expect(await screen.findByText('reporte no disponible')).toBeInTheDocument()
    second.unmount()

    api.get.mockImplementation((path) => {
      if (path === '/admin/reports') return Promise.resolve(catalog)
      if (path.includes('/preview')) {
        return Promise.resolve({ ...preview('workers'), data: [], summary: [], pagination: { page: 1, page_size: 25, total: 0 } })
      }
      return Promise.reject(new Error('ruta inesperada'))
    })
    renderPage()
    expect(await screen.findByText('Sin resultados')).toBeInTheDocument()
  })

  it('oculta las exportaciones sin permiso de exportación', async () => {
    auth.permissions = ['admin.dashboard.read', 'admin.reports.read']
    renderPage()
    await screen.findByText('María Rodríguez')
    expect(screen.queryByRole('link', { name: 'Descargar PDF' })).not.toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Exportar Excel' })).not.toBeInTheDocument()
  })

  it('filtra la auditoría por acción y conserva el filtro en la exportación', async () => {
    renderPage()
    await screen.findByText('María Rodríguez')
    fireEvent.click(screen.getByRole('button', { name: /Auditoría institucional/ }))
    const action = await screen.findByLabelText('Acción')
    fireEvent.change(action, { target: { value: 'admin.report.exported' } })
    fireEvent.click(screen.getByRole('button', { name: /Aplicar/ }))

    await waitFor(() => expect(api.get).toHaveBeenLastCalledWith(expect.stringContaining('action=admin.report.exported')))
    expect(screen.getByRole('link', { name: 'Descargar PDF' }).getAttribute('href')).toContain('action=admin.report.exported')
    expect(screen.getByRole('link', { name: 'Exportar Excel' }).getAttribute('href')).toContain('action=admin.report.exported')
  })

  it('carga los cargos solo al elegir área en trabajadores', async () => {
    renderPage()
    await screen.findByText('María Rodríguez')
    expect(screen.getByLabelText('Cargo')).toBeDisabled()
    expect(screen.getByLabelText('Cargo')).toHaveTextContent('Seleccione un área')

    await act(async () => {
      await chooseSelect('Área', 'Recursos Humanos')
      await Promise.resolve()
    })
    await waitFor(() => expect(api.get).toHaveBeenCalledWith('/admin/areas/area-1/positions'))
    expect(await screen.findByLabelText('Cargo')).not.toBeDisabled()
  })
})
