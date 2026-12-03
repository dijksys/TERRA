import { describe, expect, it, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import ProfileForm from '../../src/features/profile/ProfileForm'
import { api } from '../../src/services/api'
import { workerUser } from '../fixtures/users'

vi.mock('../../src/services/api', () => ({
  api: { get: vi.fn(), patch: vi.fn() },
  queryString: () => '',
}))

const auth = vi.hoisted(() => ({
  refresh: vi.fn().mockResolvedValue(undefined),
  syncProfile: vi.fn().mockReturnValue(true),
}))
vi.mock('../../src/app/AuthContext', () => ({
  useAuth: () => ({ refresh: auth.refresh, syncProfile: auth.syncProfile }),
}))

describe('ProfileForm', () => {
  beforeEach(() => {
    api.get.mockReset()
    api.patch.mockReset()
    auth.refresh.mockClear()
    auth.refresh.mockResolvedValue({ user: workerUser })
    auth.syncProfile.mockClear()
    auth.syncProfile.mockReturnValue(true)
    api.get.mockImplementation((path) => {
      if (path === '/public/areas') return Promise.resolve({ data: [{ id: 'area-1', name: 'Sistemas' }] })
      if (path === '/public/areas/area-1/positions') return Promise.resolve({ data: [{ id: 'pos-1', name: 'Analista' }] })
      return Promise.reject(new Error(`ruta inesperada ${path}`))
    })
  })

  it('valida campos obligatorios antes de enviar', async () => {
    render(<ProfileForm user={{ ...workerUser, first_name: '', last_name: '', area_id: null, position_id: null }} />)
    await waitFor(() => expect(screen.getByRole('button', { name: /Guardar perfil/i })).not.toBeDisabled())
    fireEvent.click(screen.getByRole('button', { name: /Guardar perfil/i }))
    expect(await screen.findByText('Ingrese sus nombres.')).toBeInTheDocument()
    expect(screen.getByText('Seleccione un área.')).toBeInTheDocument()
    expect(api.patch).not.toHaveBeenCalled()
  })

  it('envía el perfil, sincroniza una sola vez y notifica al caller', async () => {
    const onSaved = vi.fn()
    api.patch.mockResolvedValue({ ...workerUser, first_name: 'Ada', last_name: 'Lovelace' })
    render(<ProfileForm user={{ ...workerUser, first_name: '', last_name: '', area_id: null, position_id: null }} onSaved={onSaved} />)
    await waitFor(() => expect(screen.getByLabelText('Área')).not.toBeDisabled())
    fireEvent.change(screen.getByLabelText('Nombres'), { target: { value: 'Ada' } })
    fireEvent.change(screen.getByLabelText('Apellidos'), { target: { value: 'Lovelace' } })
    const area = screen.getByLabelText('Área')
    fireEvent.pointerDown(area, { button: 0, ctrlKey: false })
    fireEvent.click(area)
    fireEvent.click(await screen.findByRole('option', { name: 'Sistemas' }))
    const position = screen.getByLabelText('Cargo')
    await waitFor(() => expect(position).not.toBeDisabled())
    fireEvent.pointerDown(position, { button: 0, ctrlKey: false })
    fireEvent.click(position)
    fireEvent.click(await screen.findByRole('option', { name: 'Analista' }))
    fireEvent.click(screen.getByRole('button', { name: /Guardar perfil/i }))
    await waitFor(() => expect(api.patch).toHaveBeenCalledWith('/me/profile', {
      first_name: 'Ada',
      last_name: 'Lovelace',
      area_id: 'area-1',
      position_id: 'pos-1',
    }))
    await waitFor(() => expect(auth.refresh).toHaveBeenCalledTimes(1))
    expect(auth.syncProfile).not.toHaveBeenCalled()
    expect(onSaved).toHaveBeenCalledTimes(1)
  })

  it('recupera el contexto con la respuesta confirmada si refresh falla', async () => {
    const onSaved = vi.fn()
    const updated = { ...workerUser, status: 'active' }
    api.patch.mockResolvedValue(updated)
    auth.refresh.mockResolvedValue(null)
    render(<ProfileForm user={workerUser} onSaved={onSaved} />)
    await waitFor(() => expect(screen.getByLabelText('Área')).not.toBeDisabled())
    fireEvent.click(screen.getByRole('button', { name: /Guardar perfil/i }))
    expect(await screen.findByText(/La sesión se sincronizó con la respuesta confirmada/)).toBeInTheDocument()
    expect(auth.syncProfile).toHaveBeenCalledWith(updated)
    expect(onSaved).toHaveBeenCalledWith(updated)
    expect(api.patch).toHaveBeenCalledTimes(1)
  })

  it('ofrece reintentar la sesión sin repetir el PATCH cuando el refresh expiró', async () => {
    const onSaved = vi.fn()
    const updated = { ...workerUser, status: 'active' }
    api.patch.mockResolvedValue(updated)
    auth.refresh.mockResolvedValueOnce(null)
    auth.syncProfile.mockReturnValueOnce(false)
    render(<ProfileForm user={workerUser} onSaved={onSaved} />)
    await waitFor(() => expect(screen.getByLabelText('Área')).not.toBeDisabled())
    fireEvent.click(screen.getByRole('button', { name: /Guardar perfil/i }))
    expect(await screen.findByText(/El perfil se guardó correctamente, pero la sesión necesita actualizarse/)).toBeInTheDocument()
    expect(onSaved).not.toHaveBeenCalled()
    expect(api.patch).toHaveBeenCalledTimes(1)

    auth.refresh.mockResolvedValueOnce({ user: updated })
    fireEvent.click(screen.getByRole('button', { name: 'Reintentar sincronización' }))
    expect(await screen.findByText('Sesión actualizada correctamente.')).toBeInTheDocument()
    expect(api.patch).toHaveBeenCalledTimes(1)
    expect(onSaved).toHaveBeenCalledWith(updated)
  })

  it('maneja un HTTP 500 sin mostrar éxito ni refrescar la sesión', async () => {
    api.patch.mockRejectedValue(new Error('Error interno del servidor.'))
    render(<ProfileForm user={workerUser} />)
    await waitFor(() => expect(screen.getByLabelText('Área')).not.toBeDisabled())
    fireEvent.click(screen.getByRole('button', { name: /Guardar perfil/i }))
    expect(await screen.findByText('Error interno del servidor.')).toBeInTheDocument()
    expect(screen.queryByText('Perfil actualizado correctamente.')).not.toBeInTheDocument()
    expect(auth.refresh).not.toHaveBeenCalled()
  })

  it('impide enviar mientras carga el catálogo de áreas', async () => {
    let resolveAreas
    api.get.mockImplementation((path) => {
      if (path === '/public/areas') return new Promise((resolve) => { resolveAreas = resolve })
      return Promise.resolve({ data: [] })
    })
    render(<ProfileForm user={workerUser} />)
    const button = screen.getByRole('button', { name: /Guardar perfil/i })
    expect(button).toBeDisabled()
    resolveAreas({ data: [{ id: 'area-1', name: 'Sistemas' }] })
    await waitFor(() => expect(button).not.toBeDisabled())
  })

  it('muestra el error de carga de áreas', async () => {
    api.get.mockImplementation((path) => {
      if (path === '/public/areas') return Promise.reject(new Error('No fue posible cargar las áreas.'))
      return Promise.resolve({ data: [] })
    })
    render(<ProfileForm user={workerUser} />)
    expect(await screen.findByText('No fue posible cargar las áreas.')).toBeInTheDocument()
  })

  it('muestra el error de carga de cargos', async () => {
    api.get.mockImplementation((path) => {
      if (path === '/public/areas') return Promise.resolve({ data: [{ id: 'area-1', name: 'Sistemas' }] })
      if (path === '/public/areas/aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa/positions') return Promise.reject(new Error('No fue posible cargar los cargos.'))
      return Promise.reject(new Error(`ruta inesperada ${path}`))
    })
    render(<ProfileForm user={workerUser} />)
    expect(await screen.findByText('No fue posible cargar los cargos.')).toBeInTheDocument()
  })

  it('mantiene la variante de onboarding y activa las secciones de workspace solo cuando se solicita', async () => {
    const { container, rerender } = render(<ProfileForm user={workerUser} />)
    await waitFor(() => expect(screen.getByLabelText('Área')).not.toBeDisabled())
    expect(screen.queryByText('Datos personales', { exact: true })).not.toBeInTheDocument()
    expect(container.querySelector('form')).toHaveClass('space-y-4')

    rerender(<ProfileForm user={workerUser} variant="workspace" />)
    await waitFor(() => expect(screen.getByLabelText('Área')).not.toBeDisabled())
    expect(screen.getByText('Datos personales', { exact: true })).toBeInTheDocument()
    expect(screen.getByText('Asignación organizativa', { exact: true })).toBeInTheDocument()
    expect(screen.getByTestId('profile-personal-section')).toBeInTheDocument()
    expect(screen.getByTestId('profile-organization-section')).toBeInTheDocument()
  })

  it('muestra los errores del servidor junto al campo y conserva los datos', async () => {
    api.patch.mockRejectedValue({
      message: 'Revise los campos indicados.',
      fields: { first_name: 'El nombre no es válido.' },
    })
    render(<ProfileForm user={workerUser} />)
    await waitFor(() => expect(screen.getByLabelText('Área')).not.toBeDisabled())
    fireEvent.click(screen.getByRole('button', { name: /Guardar perfil/i }))
    expect(await screen.findByText('El nombre no es válido.')).toBeInTheDocument()
    expect(screen.getByLabelText('Nombres')).toHaveValue(workerUser.first_name)
    expect(screen.getByLabelText('Apellidos')).toHaveValue(workerUser.last_name)
  })
})
