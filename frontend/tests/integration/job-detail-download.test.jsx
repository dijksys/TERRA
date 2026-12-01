import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { act } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import JobDetailPage from '../../src/pages/JobDetailPage'
import { api } from '../../src/services/api'

const auth = vi.hoisted(() => ({ can: vi.fn(() => true) }))
const realtime = vi.hoisted(() => ({ refs: null, connected: true }))
vi.mock('../../src/app/AuthContext', () => ({ useAuth: () => auth }))
vi.mock('../../src/services/api', async (importOriginal) => {
  const actual = await importOriginal()
  return { ...actual, api: { get: vi.fn(), post: vi.fn() } }
})
vi.mock('../../src/features/downloads/useJobEvents', () => ({
  useJobEvents: (jobId, onSnapshot, onItemEvent) => {
    realtime.refs = { jobId, onSnapshot, onItemEvent }
    return realtime.connected
  },
}))

const job = {
  id: 'job-1',
  status: 'downloading',
  scope_type: 'selected_items',
  total_items: 4,
  completed_items: 0,
  skipped_items: 0,
  failed_items: 0,
  total_bytes: 2048,
  downloaded_bytes: 0,
  created_at: '2026-11-05T10:00:00Z',
  drive_owner_name: 'Tra Bajador',
  requested_by_name: 'Ada Admin',
  area_name: 'Gestión Documental',
  position_name: 'Analista',
  roots: [],
  file_roots: [],
}

const item = (overrides = {}) => ({
  id: 'item-1',
  job_id: 'job-1',
  drive_node_id: 'node-1',
  google_file_id: 'file-1',
  stored_file_id: 'stored-file-1',
  name: 'Reporte.pdf',
  mime_type: 'application/pdf',
  status: 'completed',
  attempt_count: 1,
  size_bytes: 2048,
  sha256: 'abcdef0123456789',
  ...overrides,
})

const jobProgress = (percent) => ({
  stage: 'downloading',
  status: 'downloading',
  completed_bytes: percent,
  in_flight_bytes: 0,
  transferred_bytes: percent,
  known_total_bytes: 100,
  unknown_size_items: 0,
  byte_progress_percent: percent,
  completed_items: 0,
  skipped_items: 0,
  failed_items: 0,
  pending_items: 1,
  retrying_items: 0,
  downloading_items: 1,
  download_speed_bytes_per_second: 0,
  average_speed_bytes_per_second: 0,
  eta_seconds: 0,
  scan: { folders_discovered: 0, folders_scanned: 0, items_found: 0, downloadable_items: 0, skipped_items: 0 },
  active_downloads: [],
})

function renderPage(basePath = '/app/jobs') {
  return render(
    <MemoryRouter initialEntries={[`${basePath}/job-1`]}>
      <Routes>
        <Route path={`${basePath}/:id`} element={<JobDetailPage basePath={basePath} />} />
      </Routes>
    </MemoryRouter>,
  )
}

function mockApi(items, jobOverride = job) {
  api.get.mockImplementation((path) => {
    if (path === '/download-jobs/job-1') return Promise.resolve(jobOverride)
    if (path.startsWith('/download-jobs/job-1/items')) {
      return Promise.resolve({ data: items, pagination: { page: 1, page_size: 25, total: items.length } })
    }
    return Promise.reject(new Error(`ruta inesperada ${path}`))
  })
}

function itemsCalls() {
  return api.get.mock.calls.filter(([path]) => path.startsWith('/download-jobs/job-1/items'))
}

function jobCalls() {
  return api.get.mock.calls.filter(([path]) => path === '/download-jobs/job-1')
}

async function emitItemEvent(type = 'job.item.started', payload = { item_id: 'item-1' }) {
  await act(async () => {
    realtime.refs.onItemEvent({ type, revision: 2, event_id: 10, data: { job_id: 'job-1', payload } })
  })
}

describe('JobDetailPage y descarga de archivos almacenados', () => {
  beforeEach(() => {
    api.get.mockReset()
    api.post.mockReset()
    auth.can.mockReset()
    auth.can.mockReturnValue(true)
    realtime.connected = true
    global.fetch = vi.fn()
    URL.createObjectURL = vi.fn(() => 'blob:test')
    URL.revokeObjectURL = vi.fn()
    HTMLAnchorElement.prototype.click = vi.fn()
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('usa un enlace nativo para stored_file_id sin fetch ni Blob', async () => {
    mockApi([item()])
    renderPage()

    const link = await screen.findByRole('link', { name: 'Descargar Reporte.pdf' })
    expect(link).toHaveAttribute('href', '/api/v1/files/stored-file-1/content')
    expect(link).toHaveTextContent('Descargar')
    expect(global.fetch).not.toHaveBeenCalled()
    expect(URL.createObjectURL).not.toHaveBeenCalled()
    expect(URL.revokeObjectURL).not.toHaveBeenCalled()
    expect(HTMLAnchorElement.prototype.click).not.toHaveBeenCalled()
    expect(screen.getByText('Reporte.pdf')).toBeInTheDocument()
  })

  it('separa el enlace original de Google Drive de la descarga local', async () => {
    const source = 'https://drive.google.com/file/d/stored-file-1/view?usp=drivesdk&authuser=0'
    mockApi([item({ source_web_view_link: source })])
    renderPage()

    const external = await screen.findByRole('link', { name: 'Abrir Reporte.pdf en Google Drive' })
    expect(external).toHaveAttribute('href', source)
    expect(external).toHaveAttribute('target', '_blank')
    expect(external).toHaveAttribute('rel', 'noopener noreferrer')
    expect(external).toHaveAttribute('referrerpolicy', 'no-referrer')
    expect(screen.getByRole('link', { name: 'Descargar Reporte.pdf' })).toHaveAttribute(
      'href', '/api/v1/files/stored-file-1/content',
    )
  })

  it('omite el enlace externo cuando el elemento no conserva URL original', async () => {
    mockApi([item({ source_web_view_link: '' })])
    renderPage()
    await screen.findByText('Reporte.pdf')
    expect(screen.queryByRole('link', { name: /en Google Drive/ })).not.toBeInTheDocument()
  })

  it.each([
    ['pending', { stored_file_id: null, status: 'pending' }],
    ['skipped', { stored_file_id: null, status: 'skipped' }],
  ])('permite abrir el original en estado %s', async (_label, overrides) => {
    mockApi([item({ ...overrides, source_web_view_link: 'https://drive.google.com/file/d/file-1/view' })])
    renderPage()
    expect(await screen.findByRole('link', { name: 'Abrir Reporte.pdf en Google Drive' })).toBeInTheDocument()
  })

  it('ofrece exportaciones CSV y PDF del trabajo completo', async () => {
    mockApi([item()])
    renderPage()
    await screen.findByText('Reporte.pdf')
    expect(screen.getByRole('link', { name: 'Exportar manifiesto completo en CSV' })).toHaveAttribute(
      'href', '/api/v1/download-jobs/job-1/items/export?format=csv',
    )
    expect(screen.getByRole('link', { name: 'Exportar manifiesto completo en PDF' })).toHaveAttribute(
      'href', '/api/v1/download-jobs/job-1/items/export?format=pdf',
    )
  })

  it('indica No disponible cuando falta stored_file_id', async () => {
    mockApi([item({ stored_file_id: null })])
    renderPage()

    await screen.findByText('Reporte.pdf')
    expect(screen.queryByRole('link', { name: 'Descargar Reporte.pdf' })).not.toBeInTheDocument()
    expect(screen.getByText('No disponible')).toBeInTheDocument()
  })

  it('un trabajador autorizado conserva el enlace de descarga', async () => {
    mockApi([item()])
    renderPage('/app/jobs')
    expect(await screen.findByRole('link', { name: 'Descargar Reporte.pdf' })).toBeInTheDocument()
  })

  it('oculta la descarga administrativa sin admin.files.read', async () => {
    auth.can.mockImplementation((permission) => permission !== 'admin.files.read')
    mockApi([item()])
    renderPage('/app/admin/jobs')

    await screen.findByText('Reporte.pdf')
    expect(screen.queryByRole('link', { name: 'Descargar Reporte.pdf' })).not.toBeInTheDocument()
    expect(screen.queryByText('No disponible')).not.toBeInTheDocument()
  })

  it('muestra progreso indeterminado, velocidad y transferencias activas', async () => {
    mockApi([item()], {
      ...job,
      status: 'downloading',
      progress: {
        stage: 'downloading',
        status: 'downloading',
        completed_bytes: 0,
        in_flight_bytes: 1234,
        transferred_bytes: 1234,
        known_total_bytes: 0,
        unknown_size_items: 1,
        byte_progress_percent: null,
        completed_items: 0,
        skipped_items: 0,
        failed_items: 0,
        pending_items: 1,
        retrying_items: 0,
        downloading_items: 1,
        download_speed_bytes_per_second: 1024,
        average_speed_bytes_per_second: 900,
        eta_seconds: null,
        scan: { folders_discovered: 3, folders_scanned: 2, items_found: 4, downloadable_items: 1, skipped_items: 1 },
        active_downloads: [{
          item_id: 'active-1', name: 'grande.bin', transferred_bytes: 1234,
          expected_bytes: null, progress_percent: null,
        }],
      },
    })
    renderPage()

    expect(await screen.findByText('Transferencias activas')).toBeInTheDocument()
    expect(screen.getByText('grande.bin')).toBeInTheDocument()
    expect(screen.getByText(/sin tamaño conocido/)).toBeInTheDocument()
    expect(screen.getByRole('progressbar')).toHaveAttribute('aria-valuetext', 'Progreso indeterminado')
    expect(screen.getByText('En vuelo')).toBeInTheDocument()
  })

  it.each([
    ['job.item.started', 'Descargando'],
    ['job.item.retrying', 'Reintentando'],
    ['job.item.completed', 'Completado'],
    ['job.item.failed', 'Fallido'],
    ['job.item.skipped', 'Omitido'],
  ])('reconcilia la tabla al recibir %s', async (type, label) => {
    mockApi([item({ status: 'pending', stored_file_id: null })])
    renderPage()
    await screen.findByText('Reporte.pdf')
    expect(screen.getByText('Pendiente')).toBeInTheDocument()

    api.get.mockImplementation((path) => {
      if (path === '/download-jobs/job-1') return Promise.resolve(job)
      if (path.startsWith('/download-jobs/job-1/items')) {
        const statuses = {
          'job.item.started': 'downloading',
          'job.item.retrying': 'retrying',
          'job.item.completed': 'completed',
          'job.item.failed': 'failed',
          'job.item.skipped': 'skipped',
        }
        const status = statuses[type]
        return Promise.resolve({
          data: [item({ status, stored_file_id: status === 'completed' ? 'stored-file-1' : null })],
          pagination: { page: 1, page_size: 25, total: 1 },
        })
      }
      return Promise.reject(new Error(`ruta inesperada ${path}`))
    })

    await emitItemEvent(type)
    expect(await screen.findByText(label)).toBeInTheDocument()
  })

  it('actualiza los contadores superiores con el snapshot sin consultar la tabla por bytes', async () => {
    mockApi([item({ status: 'pending', stored_file_id: null })], { ...job, completed_items: 0 })
    renderPage()
    await screen.findByText('Reporte.pdf')
    const calls = itemsCalls().length

    await act(async () => {
      realtime.refs.onSnapshot({
        progress: {
          status: 'downloading', completed_items: 2, skipped_items: 1, failed_items: 1,
          byte_progress_percent: 50, transferred_bytes: 10, known_total_bytes: 20,
        },
        progress_revision: 3,
      })
    })

    expect(screen.getByText('4 / 4 elementos')).toBeInTheDocument()
    await new Promise((resolve) => setTimeout(resolve, 250))
    expect(itemsCalls()).toHaveLength(calls)
  })

  it('agrupa varias transiciones cercanas en una sola consulta', async () => {
    mockApi([item({ status: 'pending', stored_file_id: null })])
    renderPage()
    await screen.findByText('Reporte.pdf')
    const calls = itemsCalls().length

    await emitItemEvent('job.item.started')
    await emitItemEvent('job.item.completed')
    await emitItemEvent('job.item.retrying')

    await waitFor(() => expect(itemsCalls()).toHaveLength(calls + 1), { timeout: 2000 })
    await new Promise((resolve) => setTimeout(resolve, 300))
    expect(itemsCalls()).toHaveLength(calls + 1)
  })

  it('conserva página, tamaño y total al reconciliar', async () => {
    api.get.mockImplementation((path) => {
      if (path === '/download-jobs/job-1') return Promise.resolve(job)
      if (path.startsWith('/download-jobs/job-1/items')) {
        const total = path.includes('page=2') ? 30 : 60
        return Promise.resolve({
          data: [item({ status: 'pending', stored_file_id: null })],
          pagination: { page: path.includes('page=2') ? 2 : 1, page_size: 25, total },
        })
      }
      return Promise.reject(new Error(`ruta inesperada ${path}`))
    })
    renderPage()
    await screen.findByText('Reporte.pdf')

    fireEvent.click(screen.getByRole('button', { name: 'Página siguiente' }))
    await waitFor(() => expect(itemsCalls().at(-1)[0]).toContain('page=2'))
    expect(itemsCalls().at(-1)[0]).toContain('page_size=25')

    await emitItemEvent('job.item.started')
    await waitFor(() => expect(itemsCalls().at(-1)[0]).toContain('page=2'))
    expect(itemsCalls().at(-1)[0]).toContain('page_size=25')
    expect(await screen.findByText('26–30 de 30')).toBeInTheDocument()
  })

  it('una respuesta antigua no sobrescribe una consulta más reciente', async () => {
    const pending = []
    let itemsCall = 0
    api.get.mockImplementation((path) => {
      if (path === '/download-jobs/job-1') return Promise.resolve(job)
      if (path.startsWith('/download-jobs/job-1/items')) {
        itemsCall += 1
        const call = itemsCall
        return new Promise((resolve) => {
          pending.push({ call, resolve })
        })
      }
      return Promise.reject(new Error(`ruta inesperada ${path}`))
    })
    renderPage()
    await waitFor(() => expect(pending).toHaveLength(1))
    pending[0].resolve({
      data: [item({ status: 'pending', stored_file_id: null })],
      pagination: { page: 1, page_size: 25, total: 1 },
    })
    await screen.findByText('Reporte.pdf')

    await emitItemEvent('job.item.started')
    await waitFor(() => expect(pending).toHaveLength(2))
    await emitItemEvent('job.item.completed')
    await waitFor(() => expect(pending).toHaveLength(3))

    pending[2].resolve({
      data: [item({ status: 'completed', stored_file_id: 'stored-file-1' })],
      pagination: { page: 1, page_size: 25, total: 1 },
    })
    expect(await screen.findByText('Completado')).toBeInTheDocument()

    pending[1].resolve({
      data: [item({ status: 'pending', stored_file_id: null })],
      pagination: { page: 1, page_size: 25, total: 1 },
    })
    await new Promise((resolve) => setTimeout(resolve, 250))
    expect(screen.getByText('Completado')).toBeInTheDocument()
    expect(screen.queryByText('Pendiente')).not.toBeInTheDocument()
  })

  it('el fallback REST reconcilia la tabla cuando WebSocket no está conectado', async () => {
    vi.useFakeTimers()
    realtime.connected = false
    mockApi([item({ status: 'pending', stored_file_id: null })])
    renderPage()
    await act(async () => {
      await Promise.resolve()
      await Promise.resolve()
    })
    const calls = itemsCalls().length

    await act(async () => {
      await vi.advanceTimersByTimeAsync(5200)
      await Promise.resolve()
    })

    expect(api.get.mock.calls.filter(([path]) => path === '/download-jobs/job-1').length).toBeGreaterThan(1)
    expect(itemsCalls().length).toBeGreaterThan(calls)
  }, 10000)

  it('el fallback REST actualiza el progreso del trabajo y la tabla', async () => {
    vi.useFakeTimers()
    realtime.connected = false
    let jobCall = 0
    let itemsCall = 0
    api.get.mockImplementation((path) => {
      if (path === '/download-jobs/job-1') {
        jobCall += 1
        return Promise.resolve({ ...job, progress: jobProgress(jobCall === 1 ? 10 : 60) })
      }
      if (path.startsWith('/download-jobs/job-1/items')) {
        itemsCall += 1
        const status = itemsCall === 1 ? 'pending' : 'completed'
        return Promise.resolve({
          data: [item({ status, stored_file_id: status === 'completed' ? 'stored-file-1' : null })],
          pagination: { page: 1, page_size: 25, total: 1 },
        })
      }
      return Promise.reject(new Error(`ruta inesperada ${path}`))
    })
    renderPage()
    await act(async () => {
      await Promise.resolve()
      await Promise.resolve()
    })
    expect(screen.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '10')
    expect(screen.getByText('Pendiente')).toBeInTheDocument()

    await act(async () => {
      await vi.advanceTimersByTimeAsync(5200)
      await Promise.resolve()
    })

    expect(jobCalls().length).toBeGreaterThan(1)
    expect(itemsCalls().length).toBeGreaterThan(1)
    expect(screen.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '60')
    expect(screen.getByText('Completado')).toBeInTheDocument()
  }, 10000)

  it('detiene el fallback REST cuando WebSocket vuelve a conectar', async () => {
    vi.useFakeTimers()
    realtime.connected = false
    mockApi([item({ status: 'pending', stored_file_id: null })])
    renderPage()
    await act(async () => {
      await Promise.resolve()
      await Promise.resolve()
    })

    await act(async () => {
      await vi.advanceTimersByTimeAsync(5200)
      await Promise.resolve()
    })
    expect(jobCalls().length).toBeGreaterThan(1)

    realtime.connected = true
    await act(async () => {
      realtime.refs.onSnapshot({ progress: jobProgress(20), progress_revision: 4 })
    })
    const jobCallsAfterReconnect = jobCalls().length
    const itemsCallsAfterReconnect = itemsCalls().length

    await act(async () => {
      await vi.advanceTimersByTimeAsync(12000)
      await Promise.resolve()
    })

    expect(jobCalls()).toHaveLength(jobCallsAfterReconnect)
    expect(itemsCalls()).toHaveLength(itemsCallsAfterReconnect)
  }, 10000)

  it('no consulta REST periódicamente mientras WebSocket está conectado', async () => {
    vi.useFakeTimers()
    realtime.connected = true
    mockApi([item({ status: 'pending', stored_file_id: null })])
    renderPage()
    await act(async () => {
      await Promise.resolve()
      await Promise.resolve()
    })
    const jobCallsBefore = jobCalls().length
    const itemsCallsBefore = itemsCalls().length

    await act(async () => {
      await vi.advanceTimersByTimeAsync(12000)
      await Promise.resolve()
    })

    expect(jobCalls()).toHaveLength(jobCallsBefore)
    expect(itemsCalls()).toHaveLength(itemsCallsBefore)
  }, 10000)

  it('no mantiene polling en un trabajo terminal', async () => {
    vi.useFakeTimers()
    realtime.connected = false
    mockApi([item({ status: 'completed' })], { ...job, status: 'completed' })
    renderPage()
    await act(async () => {
      await Promise.resolve()
      await Promise.resolve()
    })
    const jobCallsBefore = jobCalls().length
    const itemsCallsBefore = itemsCalls().length

    await act(async () => {
      await vi.advanceTimersByTimeAsync(12000)
      await Promise.resolve()
    })

    expect(jobCalls()).toHaveLength(jobCallsBefore)
    expect(itemsCalls()).toHaveLength(itemsCallsBefore)
  }, 10000)

  it('mantiene Acciones sin indicador de sincronización y conserva la cancelación', async () => {
    realtime.connected = false
    mockApi([item()])
    api.post.mockResolvedValue({ ...job, status: 'cancel_requested' })
    renderPage()
    await screen.findByText('Reporte.pdf')

    expect(screen.queryByText('Sincronización por REST')).not.toBeInTheDocument()
    const trigger = screen.getByRole('button', { name: /Acciones/ })
    fireEvent.pointerDown(trigger, { button: 0, ctrlKey: false })
    fireEvent.click(trigger)
    await screen.findByRole('menu')
    fireEvent.click(screen.getByRole('menuitem', { name: 'Cancelar trabajo' }))

    await waitFor(() => expect(api.post).toHaveBeenCalledWith('/download-jobs/job-1/cancel'))
  })

  it('conserva Reintentar fallidos en la vista administrativa', async () => {
    realtime.connected = true
    mockApi([], { ...job, status: 'failed' })
    api.post.mockResolvedValue({ ...job, status: 'queued' })
    renderPage('/app/admin/jobs')
    await screen.findByRole('heading', { name: 'Trabajo JOB-1' })

    const trigger = screen.getByRole('button', { name: /Acciones/ })
    fireEvent.pointerDown(trigger, { button: 0, ctrlKey: false })
    fireEvent.click(trigger)
    await screen.findByRole('menu')
    fireEvent.click(screen.getByRole('menuitem', { name: 'Reintentar fallidos' }))

    await waitFor(() => expect(api.post).toHaveBeenCalledWith('/download-jobs/job-1/retry-failed'))
  })
})
