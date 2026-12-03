import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import WorkerProfile from '../../src/pages/worker/ProfilePage'
import { api } from '../../src/services/api'

const auth = vi.hoisted(() => ({
  user: {
    id: 'worker-1', first_name: 'María', last_name: 'Fernanda', display_name: 'María Fernanda',
    email: 'maria@example.test', status: 'active', roles: ['user'],
    area_id: 'a1', area_name: 'Sistemas', position_id: 'p1', position_name: 'Analista',
  },
  refresh: vi.fn(),
  syncProfile: vi.fn().mockReturnValue(true),
}))
vi.mock('../../src/app/AuthContext', () => ({
  useAuth: () => ({ user: auth.user, refresh: auth.refresh, syncProfile: auth.syncProfile }),
}))
vi.mock('../../src/services/api', () => ({
  api: { get: vi.fn(), patch: vi.fn() },
}))

function LocationProbe() {
  return <p>ruta:{useLocation().pathname}</p>
}

describe('WorkerProfile', () => {
  beforeEach(() => {
    api.get.mockReset()
    api.patch.mockReset()
    auth.refresh.mockClear()
    auth.syncProfile.mockClear()
    auth.refresh.mockResolvedValue({ user: auth.user })
    api.get.mockImplementation((path) => {
      if (path === '/public/areas') return Promise.resolve({ data: [{ id: auth.user.area_id, name: auth.user.area_name }] })
      if (path.endsWith('/positions')) return Promise.resolve({ data: [{ id: auth.user.position_id, name: auth.user.position_name }] })
      return Promise.resolve({ data: [] })
    })
  })

  it('permanece en el perfil y refleja el guardado confirmado sin navegar', async () => {
    api.patch.mockResolvedValue({ ...auth.user, first_name: 'Ada', display_name: 'Ada Lovelace', status: 'active' })
    render(
      <MemoryRouter initialEntries={['/app/profile']}>
        <Routes>
          <Route path="/app/profile" element={<><WorkerProfile /><LocationProbe /></>} />
        </Routes>
      </MemoryRouter>,
    )
    await screen.findByRole('heading', { name: 'Mi perfil', level: 1 })
    await waitFor(() => expect(screen.getByLabelText('Área')).not.toBeDisabled())
    fireEvent.click(screen.getByRole('button', { name: 'Guardar perfil' }))
    expect(await screen.findByText('Perfil actualizado correctamente.')).toBeInTheDocument()
    expect(screen.getByText('ruta:/app/profile')).toBeInTheDocument()
    expect(auth.refresh).toHaveBeenCalledTimes(1)
    expect(api.patch).toHaveBeenCalledTimes(1)
  })
})
