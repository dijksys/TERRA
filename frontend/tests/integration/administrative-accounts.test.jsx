import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import WorkersPage from '../../src/pages/admin/WorkersPage'
import { api } from '../../src/services/api'

const auth = vi.hoisted(() => ({
  can: vi.fn(() => true),
  user: { id: 'actor-1', display_name: 'Actor Admin' },
}))

vi.mock('../../src/app/AuthContext', () => ({ useAuth: () => auth }))
vi.mock('../../src/services/api', async (importOriginal) => {
  const actual = await importOriginal()
  return { ...actual, api: { get: vi.fn(), post: vi.fn(), patch: vi.fn() } }
})

const principal = {
  id: 'principal-1',
  first_name: 'Ada',
  last_name: 'Principal',
  display_name: 'Ada Principal',
  username: 'principal',
  role: 'admin',
  status: 'active',
  created_at: '2026-01-01T00:00:00Z',
  is_principal: true,
  must_rotate_password: false,
}

const moderator = {
  id: 'moderator-1',
  first_name: 'Marta',
  last_name: 'Moderadora',
  display_name: 'Marta Moderadora',
  username: 'mmoderadora',
  role: 'moderator',
  status: 'active',
  created_at: '2026-01-02T00:00:00Z',
  is_principal: false,
  must_rotate_password: true,
}

function renderPage() {
  return render(
    <MemoryRouter>
      <WorkersPage />
    </MemoryRouter>,
  )
}

async function openAdministrativeTab() {
  fireEvent.click(screen.getByRole('tab', { name: /Usuarios administrativos/i }))
  expect(await screen.findByText('Marta Moderadora')).toBeInTheDocument()
}

function accountsCalls() {
  return api.get.mock.calls.filter(([path]) => path.startsWith('/admin/accounts'))
}

function lastAccountsPath() {
  return accountsCalls().at(-1)?.[0] || ''
}

async function choose(label, option) {
  const trigger = screen.getByRole('combobox', { name: label })
  fireEvent.pointerDown(trigger, { button: 0, ctrlKey: false })
  fireEvent.click(trigger)
  fireEvent.click(await screen.findByRole('option', { name: option }))
}

describe('gestión de cuentas administrativas', () => {
  beforeEach(() => {
    auth.can.mockReset()
    auth.can.mockReturnValue(true)
    api.get.mockReset()
    api.post.mockReset()
    api.patch.mockReset()
    api.get.mockResolvedValue({ data: [principal, moderator], pagination: { total: 2 } })
  })

  it('muestra la pestaña y protege al administrador principal', async () => {
    renderPage()
    await openAdministrativeTab()

    expect(screen.getByText('Administrador principal protegido')).toBeInTheDocument()
    expect(screen.getByText('principal')).toBeInTheDocument()
    expect(screen.getByText('mmoderadora')).toBeInTheDocument()
    expect(screen.getAllByRole('button', { name: /Desactivar/i })).toHaveLength(1)
  })

  it('valida los campos y la confirmación de contraseña antes de enviar', async () => {
    renderPage()
    await openAdministrativeTab()
    fireEvent.click(screen.getByRole('button', { name: /Nuevo usuario administrativo/i }))

    fireEvent.click(screen.getByRole('button', { name: /Crear cuenta/i }))
    expect(await screen.findByText('Ingrese los nombres.')).toBeInTheDocument()
    expect(screen.getByText('Ingrese los apellidos.')).toBeInTheDocument()
    expect(screen.getByText('Ingrese un nombre de usuario.')).toBeInTheDocument()
    expect(api.post).not.toHaveBeenCalled()

    fireEvent.change(screen.getByLabelText('Nombres'), { target: { value: 'Nuevo' } })
    fireEvent.change(screen.getByLabelText('Apellidos'), { target: { value: 'Usuario' } })
    fireEvent.change(screen.getByLabelText('Usuario'), { target: { value: 'nuevo.usuario' } })
    fireEvent.change(screen.getByLabelText('Contraseña'), { target: { value: 'ClaveSegura-12345' } })
    fireEvent.change(screen.getByLabelText('Confirmar contraseña'), { target: { value: 'OtraClave-12345' } })
    fireEvent.click(screen.getByRole('button', { name: /Crear cuenta/i }))

    expect(await screen.findByText('Las contraseñas no coinciden.')).toBeInTheDocument()
    expect(api.post).not.toHaveBeenCalled()
  })

  it('crea la cuenta, actualiza la lista y no muestra la contraseña', async () => {
    api.post.mockResolvedValue({
      ...moderator,
      id: 'new-1',
      display_name: 'Nuevo Usuario',
      username: 'nuevo.usuario',
      must_rotate_password: true,
    })
    api.get
      .mockResolvedValueOnce({ data: [principal, moderator], pagination: { total: 2 } })
      .mockResolvedValue({ data: [principal, moderator, { ...moderator, id: 'new-1', display_name: 'Nuevo Usuario', username: 'nuevo.usuario' }], pagination: { total: 3 } })

    renderPage()
    await openAdministrativeTab()
    fireEvent.click(screen.getByRole('button', { name: /Nuevo usuario administrativo/i }))

    fireEvent.change(screen.getByLabelText('Nombres'), { target: { value: 'Nuevo' } })
    fireEvent.change(screen.getByLabelText('Apellidos'), { target: { value: 'Usuario' } })
    fireEvent.change(screen.getByLabelText('Usuario'), { target: { value: 'Nuevo.Usuario' } })
    fireEvent.change(screen.getByLabelText('Contraseña'), { target: { value: 'ClaveSegura-12345' } })
    fireEvent.change(screen.getByLabelText('Confirmar contraseña'), { target: { value: 'ClaveSegura-12345' } })
    const [revealPassword, revealConfirmation] = screen.getAllByRole('button', { name: 'Mostrar contraseña' })
    fireEvent.click(revealPassword)
    expect(screen.getByLabelText('Contraseña')).toHaveAttribute('type', 'text')
    expect(screen.getByLabelText('Confirmar contraseña')).toHaveAttribute('type', 'password')
    fireEvent.click(revealConfirmation)
    expect(screen.getByLabelText('Confirmar contraseña')).toHaveAttribute('type', 'text')
    expect(screen.getByLabelText('Contraseña')).toHaveValue('ClaveSegura-12345')
    expect(screen.getByLabelText('Confirmar contraseña')).toHaveValue('ClaveSegura-12345')
    fireEvent.click(screen.getByRole('button', { name: /Crear cuenta/i }))

    await waitFor(() => expect(api.post).toHaveBeenCalledWith('/admin/accounts', {
      role: 'moderator',
      first_name: 'Nuevo',
      last_name: 'Usuario',
      username: 'nuevo.usuario',
      password: 'ClaveSegura-12345',
      password_confirmation: 'ClaveSegura-12345',
    }))
    expect(await screen.findByText(/Cuenta creada: nuevo.usuario/)).toBeInTheDocument()
    expect(screen.queryByText('ClaveSegura-12345')).not.toBeInTheDocument()
    expect(await screen.findByText('Nuevo Usuario')).toBeInTheDocument()
  })

  it('muestra el botón de creación solo dentro de la pestaña administrativa y con permiso', async () => {
    renderPage()
    expect(screen.queryByRole('button', { name: /Nuevo usuario administrativo/i })).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('tab', { name: /Usuarios administrativos/i }))
    expect(await screen.findByText('Marta Moderadora')).toBeInTheDocument()
    const toolbar = screen.getByTestId('administrative-accounts-toolbar')
    expect(within(toolbar).getByTestId('create-administrative-account-button')).toBeInTheDocument()
    expect(screen.getAllByRole('button', { name: /Nuevo usuario administrativo/i })).toHaveLength(1)
  })

  it('oculta el botón de creación si falta ACCOUNTS_CREATE', async () => {
    auth.can.mockImplementation((permission) => ['admin.users.read', 'admin.accounts.read'].includes(permission))
    renderPage()
    fireEvent.click(screen.getByRole('tab', { name: /Usuarios administrativos/i }))
    expect(await screen.findByText('Marta Moderadora')).toBeInTheDocument()
    expect(screen.getByTestId('administrative-accounts-toolbar')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Nuevo usuario administrativo/i })).not.toBeInTheDocument()
  })

  it('busca automáticamente con debounce y sin botón Buscar', async () => {
    renderPage()
    await openAdministrativeTab()
    expect(screen.queryByRole('button', { name: 'Buscar' })).not.toBeInTheDocument()
    const before = accountsCalls().length

    fireEvent.change(screen.getByTestId('administrative-accounts-search'), { target: { value: 'juan pérez' } })
    expect(accountsCalls()).toHaveLength(before)
    await waitFor(() => expect(lastAccountsPath()).toContain('q=juan+p%C3%A9rez'), { timeout: 1500 })
    expect(lastAccountsPath()).toContain('page_size=20')
    expect(lastAccountsPath()).not.toContain('page_size=100')
  })

  it('combina búsqueda, rol y estado, y conserva filtros al paginar', async () => {
    api.get.mockResolvedValue({ data: [principal, moderator], pagination: { total: 45 } })
    renderPage()
    await openAdministrativeTab()

    fireEvent.change(screen.getByTestId('administrative-accounts-search'), { target: { value: 'juan' } })
    await waitFor(() => expect(lastAccountsPath()).toContain('q=juan'), { timeout: 1500 })
    await choose('Filtrar por rol', 'Moderador')
    await waitFor(() => expect(lastAccountsPath()).toContain('role=moderator'))
    await choose('Filtrar por estado', 'Activos')
    await waitFor(() => expect(lastAccountsPath()).toContain('status=active'))
    expect(lastAccountsPath()).toContain('page=1')

    fireEvent.click(screen.getByRole('button', { name: 'Página siguiente' }))
    await waitFor(() => expect(lastAccountsPath()).toContain('page=2'))
    expect(lastAccountsPath()).toContain('q=juan')
    expect(lastAccountsPath()).toContain('role=moderator')
    expect(lastAccountsPath()).toContain('status=active')
  })

  it('aborta la búsqueda anterior cuando llega una nueva', async () => {
    const pending = []
    api.get.mockImplementation((path, options) => {
      if (path.startsWith('/admin/accounts')) {
        return new Promise((resolve, reject) => {
          options.signal.addEventListener('abort', () => {
            const error = new Error('aborted')
            error.name = 'AbortError'
            reject(error)
          })
          pending.push({ path, resolve, signal: options.signal })
        })
      }
      return Promise.resolve({ data: [], pagination: { total: 0 } })
    })
    renderPage()
    fireEvent.click(screen.getByRole('tab', { name: /Usuarios administrativos/i }))
    await waitFor(() => expect(pending).toHaveLength(1))
    pending[0].resolve({ data: [principal], pagination: { total: 1 } })
    await screen.findByText('Ada Principal')

    fireEvent.change(screen.getByTestId('administrative-accounts-search'), { target: { value: 'a' } })
    await waitFor(() => expect(pending).toHaveLength(2), { timeout: 1500 })
    fireEvent.change(screen.getByTestId('administrative-accounts-search'), { target: { value: 'ab' } })
    await waitFor(() => expect(pending).toHaveLength(3), { timeout: 1500 })
    expect(pending[1].signal.aborted).toBe(true)

    pending[2].resolve({ data: [moderator], pagination: { total: 1 } })
    expect(await screen.findByText('Marta Moderadora')).toBeInTheDocument()
    pending[1].resolve({ data: [principal], pagination: { total: 1 } })
    await new Promise((resolve) => setTimeout(resolve, 50))
    expect(screen.queryByText('Ada Principal')).not.toBeInTheDocument()
    expect(screen.getByText('Marta Moderadora')).toBeInTheDocument()
  })

  it('abrir y cerrar el modal no modifica los filtros', async () => {
    renderPage()
    await openAdministrativeTab()
    fireEvent.change(screen.getByTestId('administrative-accounts-search'), { target: { value: 'marta' } })
    await waitFor(() => expect(lastAccountsPath()).toContain('q=marta'), { timeout: 1500 })
    await choose('Filtrar por rol', 'Moderador')

    fireEvent.click(screen.getByRole('button', { name: /Nuevo usuario administrativo/i }))
    expect(await screen.findByRole('heading', { name: 'Nuevo usuario administrativo' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Cancelar' }))

    expect(screen.getByTestId('administrative-accounts-search')).toHaveValue('marta')
    expect(screen.getByRole('combobox', { name: 'Filtrar por rol' })).toHaveTextContent('Moderador')
  })

  it('permite desactivar una cuenta administrativa con confirmación', async () => {
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    api.patch.mockResolvedValue({ ...moderator, status: 'disabled' })
    renderPage()
    await openAdministrativeTab()

    fireEvent.click(screen.getByRole('button', { name: /Desactivar/i }))
    await waitFor(() => expect(api.patch).toHaveBeenCalledWith('/admin/accounts/moderator-1', { status: 'disabled' }))
    expect(await screen.findByText('Cuenta administrativa desactivada.')).toBeInTheDocument()
  })

  it('oculta la pestaña y el botón de creación sin permisos', async () => {
    auth.can.mockImplementation((permission) => permission === 'admin.users.read')
    renderPage()
    await waitFor(() => expect(api.get.mock.calls.some(([path]) => path.startsWith('/admin/users?'))).toBe(true))
    expect(screen.queryByRole('tab', { name: /Usuarios administrativos/i })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Nuevo usuario administrativo/i })).not.toBeInTheDocument()
  })
})
