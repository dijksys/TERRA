import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import WorkerDetailPage from '../../src/pages/admin/WorkerDetailPage'
import { api } from '../../src/services/api'

const auth = vi.hoisted(() => ({ can: vi.fn(() => true) }))
vi.mock('../../src/app/AuthContext', () => ({
  useAuth: () => ({ can: auth.can }),
}))

vi.mock('../../src/services/api', () => ({
  api: { get: vi.fn(), patch: vi.fn() },
}))

const worker = {
  id: 'worker-1',
  first_name: 'María',
  last_name: 'Fernanda',
  display_name: 'María Fernanda',
  email: 'maria@example.test',
  status: 'active',
  roles: ['user'],
  area_id: 'area-1',
  area_name: 'Sistemas',
  position_id: 'pos-1',
  position_name: 'Analista',
  created_at: '2026-01-01T00:00:00Z',
}

function renderPage() {
  return render(
    <MemoryRouter initialEntries={['/app/admin/workers/worker-1']}>
      <Routes>
        <Route path="/app/admin/workers/:id" element={<WorkerDetailPage />} />
      </Routes>
    </MemoryRouter>,
  )
}

describe('WorkerDetailPage', () => {
  beforeEach(() => {
    api.get.mockReset()
    api.patch.mockReset()
    auth.can.mockReset()
    auth.can.mockReturnValue(true)
    api.get.mockImplementation((path) => {
      if (path === '/admin/users/worker-1') {
        return Promise.resolve({ user: worker, drive_connection: null, activity: [] })
      }
      if (path === '/admin/areas') return Promise.resolve({ data: [{ id: 'area-1', name: 'Sistemas', status: 'active' }] })
      if (path === '/admin/areas/area-1/positions') {
        return Promise.resolve({ data: [{ id: 'pos-1', name: 'Analista', status: 'active' }] })
      }
      return Promise.reject(new Error(`ruta inesperada ${path}`))
    })
  })

  it('presenta el historial como línea de tiempo con antes, después, actor y fecha', async () => {
    api.get.mockImplementation((path) => {
      if (path === '/admin/users/worker-1') {
        return Promise.resolve({
          user: worker,
          drive_connection: null,
          activity: [
            {
              id: 2, action: 'admin.user.updated', actor_name: 'Ada Admin',
              created_at: '2026-11-10T15:30:00Z',
              metadata: {
                kind: 'worker', changed_fields: ['area', 'position'], result: 'applied',
                before: { area: { id: 'area-1', name: 'Sistemas' }, position: { id: 'pos-1', name: 'Analista' } },
                after: { area: { id: 'area-2', name: 'Recursos Humanos' }, position: { id: 'pos-2', name: 'Jefatura' } },
              },
            },
            {
              id: 1, action: 'admin.user.updated', actor_name: 'Sistema',
              created_at: '2026-01-01T10:00:00Z',
              metadata: {
                kind: 'worker', changed_fields: ['status'], result: 'applied',
                before: { status: 'active' }, after: { status: 'suspended' },
              },
            },
            {
              id: 3, action: 'user.profile.updated', actor_name: 'María Fernanda',
              created_at: '2026-01-01T09:00:00Z',
              metadata: {
                kind: 'worker', changed_fields: ['first_name', 'last_name'], result: 'applied',
                before: {}, after: {},
              },
            },
            {
              id: 4, action: 'user.profile.updated', actor_name: 'María Fernanda',
              created_at: '2026-01-01T08:00:00Z',
              metadata: {
                kind: 'worker', changed_fields: ['first_name', 'area'], result: 'applied',
                before: { area: { id: 'area-2', name: 'Recursos Humanos' } },
                after: { area: { id: 'area-1', name: 'Sistemas' } },
              },
            },
          ],
        })
      }
      if (path === '/admin/areas') return Promise.resolve({ data: [{ id: 'area-1', name: 'Sistemas', status: 'active' }] })
      if (path === '/admin/areas/area-1/positions') {
        return Promise.resolve({ data: [{ id: 'pos-1', name: 'Analista', status: 'active' }] })
      }
      return Promise.reject(new Error(`ruta inesperada ${path}`))
    })
    renderPage()
    await screen.findByRole('heading', { name: 'María Fernanda' })

    expect(screen.getByRole('heading', { name: 'Historial de cambios' })).toBeInTheDocument()
    expect(screen.getByText('Asignación organizativa actualizada')).toBeInTheDocument()
    expect(screen.getByText('Estado de cuenta actualizado')).toBeInTheDocument()
    expect(screen.getByText('Perfil personal y organizativo actualizado')).toBeInTheDocument()
    expect(screen.getAllByText(/Recursos Humanos/).length).toBeGreaterThan(0)
    expect(screen.getByText(/Jefatura/)).toBeInTheDocument()
    expect(screen.getByText('Ada Admin')).toBeInTheDocument()
    expect(screen.getByText('Sistema')).toBeInTheDocument()
    expect(screen.getAllByText('Antes')).toHaveLength(3)
    expect(screen.getAllByText('Después')).toHaveLength(3)
    expect(screen.getAllByText('Datos personales actualizados')).toHaveLength(2)
    expect(screen.getAllByText(/Activo/).length).toBeGreaterThan(0)
    expect(screen.getAllByText(/Suspendido/).length).toBeGreaterThan(0)
  })

  it('solo lectura consulta el historial sin formulario de escritura', async () => {
    auth.can.mockImplementation((permission) => permission !== 'admin.users.write')
    api.get.mockImplementation((path) => {
      if (path === '/admin/users/worker-1') {
        return Promise.resolve({
          user: worker,
          drive_connection: null,
          activity: [{
            id: 1, action: 'user.profile.updated', actor_name: 'María Fernanda',
            created_at: '2026-11-10T15:30:00Z',
            metadata: {
              kind: 'worker', changed_fields: ['area', 'position'], result: 'applied',
              before: { area: { id: 'area-2', name: 'Recursos Humanos' }, position: { id: 'pos-2', name: 'Jefatura' } },
              after: { area: { id: 'area-1', name: 'Sistemas' }, position: { id: 'pos-1', name: 'Analista' } },
            },
          }],
        })
      }
      if (path === '/admin/areas') return Promise.resolve({ data: [] })
      if (path === '/admin/areas/area-1/positions') return Promise.resolve({ data: [] })
      return Promise.reject(new Error(`ruta inesperada ${path}`))
    })
    renderPage()
    await screen.findByRole('heading', { name: 'María Fernanda' })

    expect(screen.queryByRole('button', { name: /Guardar cambios/i })).not.toBeInTheDocument()
    expect(screen.getByText(/Su rol permite consultar este trabajador/)).toBeInTheDocument()
    expect(screen.getByText('Asignación organizativa actualizada')).toBeInTheDocument()
    expect(screen.getAllByText(/Recursos Humanos/).length).toBeGreaterThan(0)
    expect(screen.getAllByText(/Sistemas/).length).toBeGreaterThan(0)
  })

  it('muestra los errores del servidor junto a la asignación y conserva el formulario', async () => {
    api.patch.mockRejectedValue({
      message: 'Revise los datos del trabajador.',
      fields: {
        area_id: 'Seleccione un área activa.',
        status: 'Asigne área y cargo antes de activar.',
      },
    })
    renderPage()
    await screen.findByRole('heading', { name: 'María Fernanda' })

    fireEvent.click(screen.getByRole('button', { name: /Guardar cambios/i }))

    expect(await screen.findByText('Seleccione un área activa.')).toBeInTheDocument()
    expect(screen.getByText('Asigne área y cargo antes de activar.')).toBeInTheDocument()
    expect(screen.getByLabelText('Área')).toHaveTextContent('Sistemas')
    expect(screen.getByLabelText('Estado de la cuenta')).toHaveTextContent('Activo')
    await waitFor(() => expect(api.patch).toHaveBeenCalledWith('/admin/users/worker-1', {
      area_id: 'area-1',
      position_id: 'pos-1',
      status: 'active',
    }))
  })

  it('distingue el historial vacío de un error de carga y renderiza muchos eventos', async () => {
    renderPage()
    await screen.findByRole('heading', { name: 'María Fernanda' })
    expect(screen.getByText('Sin cambios registrados.')).toBeInTheDocument()

    const events = Array.from({ length: 60 }, (_, index) => ({
      id: index + 1,
      action: 'admin.user.updated',
      actor_name: 'Ada Admin',
      created_at: '2026-11-10T15:30:00Z',
      metadata: {
        kind: 'worker', changed_fields: ['status'], result: 'applied',
        before: { status: 'active' }, after: { status: 'suspended' },
      },
    }))
    api.get.mockImplementation((path) => {
      if (path === '/admin/users/worker-1') {
        return Promise.resolve({ user: worker, drive_connection: null, activity: events })
      }
      if (path === '/admin/areas') return Promise.resolve({ data: [] })
      return Promise.resolve({ data: [] })
    })
    cleanup()
    renderPage()
    await screen.findByRole('heading', { name: 'María Fernanda' })
    expect(screen.getAllByText('Estado de cuenta actualizado')).toHaveLength(60)
  })

  it('muestra el error del backend y no lo confunde con ausencia de historial', async () => {
    api.get.mockImplementation((path) => {
      if (path === '/admin/users/worker-1') return Promise.reject(new Error('No fue posible cargar la actividad.'))
      return Promise.resolve({ data: [] })
    })
    renderPage()
    expect(await screen.findByText('No fue posible cargar la actividad.')).toBeInTheDocument()
    expect(screen.queryByText('Sin cambios registrados.')).not.toBeInTheDocument()
  })

  it('presenta la activación de perfil como trabajador actualizado con ambos estados', async () => {
    api.get.mockImplementation((path) => {
      if (path === '/admin/users/worker-1') {
        return Promise.resolve({
          user: worker,
          drive_connection: null,
          activity: [{
            id: 9, action: 'user.profile.updated', actor_name: 'María Fernanda',
            created_at: '2026-11-10T15:30:00Z',
            metadata: {
              kind: 'worker', changed_fields: ['status', 'area', 'position'], result: 'applied',
              before: {
                status: 'pending_profile',
                area: { id: 'area-2', name: 'Recursos Humanos' },
                position: { id: 'pos-2', name: 'Jefatura' },
              },
              after: {
                status: 'active',
                area: { id: 'area-1', name: 'Sistemas' },
                position: { id: 'pos-1', name: 'Analista' },
              },
            },
          }],
        })
      }
      if (path === '/admin/areas') return Promise.resolve({ data: [] })
      if (path === '/admin/areas/area-1/positions') return Promise.resolve({ data: [] })
      return Promise.reject(new Error(`ruta inesperada ${path}`))
    })
    renderPage()
    await screen.findByRole('heading', { name: 'María Fernanda' })

    expect(screen.getByText('Trabajador actualizado')).toBeInTheDocument()
    expect(screen.getByText('Antes')).toBeInTheDocument()
    expect(screen.getByText('Después')).toBeInTheDocument()
    expect(screen.getAllByText(/Perfil pendiente/).length).toBeGreaterThan(0)
    expect(screen.getAllByText(/Activo/).length).toBeGreaterThan(0)
  })
})
