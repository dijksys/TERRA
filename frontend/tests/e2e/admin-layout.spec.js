import { expect, test } from '@playwright/test'
import { ADMIN_PERMISSIONS } from '../fixtures/permissions'
import { selectOption } from './helpers/select'

const longArea = 'Secretaría de Administración y Finanzas Municipales'
const longPosition = 'Coordinación de Modernización Administrativa, Transparencia y Gobierno Digital'
const longEmail = 'nombre.apellido.extremadamente.largo@municipio.gob.mx'

const adminUser = {
  id: '11111111-1111-4111-8111-111111111111',
  first_name: 'Ada',
  last_name: 'Admin',
  display_name: 'Ada Admin',
  email: 'ada@example.test',
  area_id: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',
  area_name: longArea,
  position_id: 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb',
  position_name: 'Administradora',
  status: 'active',
  roles: ['admin'],
  last_login_at: '2026-11-03T12:00:00Z',
}

const workerUser = {
  ...adminUser,
  id: '22222222-2222-4222-8222-222222222222',
  display_name: 'María Fernanda de los Ángeles Rodríguez Hernández',
  first_name: 'María Fernanda',
  email: longEmail,
  position_name: longPosition,
  roles: ['user'],
}

const recentActivity = Array.from({ length: 24 }, (_, index) => ({
  id: `event-${index}`,
  action: `Acción administrativa ${index + 1}`,
  actor_name: 'Ada Admin',
  target_type: 'document',
  target_id: `abcdef${index}12345678`,
  created_at: '2026-11-03T12:00:00Z',
}))

const dashboard = {
  active_users: 1248,
  pending_profiles: 27,
  suspended_users: 13,
  areas: 24,
  positions: 186,
  queued_jobs: 12,
  running_jobs: 7,
  waiting_authorization_jobs: 3,
  completed_jobs: 14444,
  failed_jobs: 29,
  stored_bytes: 9876543210,
  connected_drives: 1123,
  reauth_drives: 9,
  oldest_queue_age_seconds: 36000,
  oldest_queued_age_seconds: 36000,
  oldest_waiting_authorization_age_seconds: 1200,
  queue_warning_threshold_seconds: 900,
  recent_activity: recentActivity,
}

const adminWorkers = Array.from({ length: 6 }, (_, index) => ({
  id: `33333333-3333-4333-8333-33333333333${index}`,
  display_name: 'María Fernanda de los Ángeles Rodríguez Hernández de la Cruz',
  email: longEmail,
  area_name: longArea,
  position_name: longPosition,
  status: ['active', 'pending_profile', 'suspended'][index % 3],
  last_login_at: '2026-11-03T12:00:00Z',
}))

const workerJobs = Array.from({ length: 5 }, (_, index) => ({
  id: `abcdef${index}12345678`,
  drive_owner_name: workerUser.display_name,
  area_name: longArea,
  position_name: longPosition,
  scope_type: 'selected_folders',
  roots: [{ google_folder_id: `folder-${index}`, source_path: `Documentos / ${longArea}` }],
  status: ['queued', 'downloading', 'completed', 'failed', 'waiting_authorization'][index],
  total_items: 14823,
  completed_items: 9200,
  failed_items: 3,
  skipped_items: 4,
  downloaded_bytes: 9876543210,
  total_bytes: 12345678901,
  created_at: '2026-11-03T12:00:00Z',
  requested_by_name: 'Ada Admin',
}))

const connection = {
  status: 'connected',
  google_email: longEmail,
  connected_at: '2026-01-02T10:00:00Z',
  last_refreshed_at: '2026-11-03T12:00:00Z',
  scopes: 'https://www.googleapis.com/auth/drive.readonly',
  has_refresh_token: true,
  policy_consent_version: '2026-01',
  policy_consent_at: '2026-11-03T12:00:00Z',
}

const policy = {
  version: '2026-01',
  published_at: '2026-01-01T10:00:00Z',
  content: 'Política institucional aprobada. '.repeat(60),
}

function payloadFor(url, asAdmin) {
  const path = new URL(url).pathname
  if (path.endsWith('/auth/me')) {
    return {
      user: asAdmin ? adminUser : workerUser,
      permissions: ADMIN_PERMISSIONS,
      has_local_credentials: asAdmin,
      must_rotate_password: false,
      pending_profile: false,
    }
  }
  if (path.endsWith('/admin/dashboard')) return dashboard
  if (path.endsWith('/admin/users')) return { data: adminWorkers, pagination: { total: 1234 } }
  if (path.endsWith('/admin/areas') || path.endsWith('/public/areas')) {
    return { data: [{ id: 'a1', name: longArea, status: 'active', position_count: 24, user_count: 148 }] }
  }
  if (/\/areas\/[^/]+\/positions$/.test(path)) {
    return { data: [{ id: 'p1', name: longPosition, status: 'active' }] }
  }
  if (path.endsWith('/me/drive/connection')) return { connection, policy }
  if (path.endsWith('/download-jobs') || path.endsWith('/admin/download-jobs')) {
    return { data: workerJobs, pagination: { total: workerJobs.length } }
  }
  return { data: [], pagination: { total: 0 } }
}

async function mockApi(context, asAdmin = true) {
  await context.route('**/api/v1/**', (route) =>
    route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify(payloadFor(route.request().url(), asAdmin)),
    }),
  )
}

async function readLayout(page) {
  return page.evaluate(() => {
    const rect = (element) => {
      const box = element.getBoundingClientRect()
      return { top: box.top, right: box.right, bottom: box.bottom, left: box.left, width: box.width, height: box.height }
    }
    const scroll = document.querySelector('[data-testid="admin-scroll"]')
    const workspace = document.querySelector('[data-testid="admin-workspace"]')
    const sidebar = document.querySelector('[data-testid="admin-sidebar"]')
    const nav = sidebar?.querySelector('nav')
    const doc = document.documentElement
    const lastActivity = [...document.querySelectorAll('[data-testid="admin-scroll"] li')].at(-1)
    const pageHeader = document.querySelector('[data-testid="admin-scroll"] h1')?.parentElement?.parentElement
    return {
      viewport: { width: window.innerWidth, height: window.innerHeight },
      document: {
        scrollHeight: doc.scrollHeight,
        clientHeight: doc.clientHeight,
        scrollWidth: doc.scrollWidth,
        clientWidth: doc.clientWidth,
        scrollY: window.scrollY,
      },
      shell: (() => {
        const inner = document.querySelector('#root > div > div')
        return inner ? rect(inner) : null
      })(),
      workspace: workspace ? rect(workspace) : null,
      sidebar: sidebar ? rect(sidebar) : null,
      pageHeaderDirection: pageHeader ? getComputedStyle(pageHeader).flexDirection : null,
      scroll: scroll
        ? {
            ...rect(scroll),
            scrollHeight: scroll.scrollHeight,
            clientHeight: scroll.clientHeight,
            scrollWidth: scroll.scrollWidth,
            clientWidth: scroll.clientWidth,
            overflowY: getComputedStyle(scroll).overflowY,
            scrollbarWidth: getComputedStyle(scroll).scrollbarWidth,
          }
        : null,
      nav: nav
        ? {
            ...rect(nav),
            scrollWidth: nav.scrollWidth,
            clientWidth: nav.clientWidth,
            overflowY: getComputedStyle(nav).overflowY,
          }
        : null,
      lastActivity: lastActivity ? rect(lastActivity) : null,
      kpiColumns: (() => {
        const main = document.querySelector('[data-testid="admin-scroll"] main')
        const grid = [...main.querySelectorAll('div')].find((element) => getComputedStyle(element).display === 'grid')
        return grid ? getComputedStyle(grid).gridTemplateColumns.split(' ').length : null
      })(),
    }
  })
}

test('el panel administrativo usa dos superficies separadas y rounded', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 600 })
  await mockApi(page)
  await page.goto('/app/admin')

  await expect(page.getByRole('heading', { name: 'Dashboard', level: 1 })).toBeVisible()
  const sidebar = page.getByTestId('admin-sidebar')
  const workspace = page.getByTestId('admin-workspace')
  await expect(sidebar).toBeVisible()
  await expect(workspace).toBeVisible()
  await expect(sidebar.getByRole('link', { name: 'Trabajadores' })).toBeVisible()
  await expect(sidebar.getByRole('button', { name: 'Cerrar sesión' })).toBeVisible()
  await expect(workspace.locator('header').first()).toContainText('Panel administrativo')
  await expect(workspace.locator('header').first()).toContainText('Dashboard')

  const sidebarBox = await sidebar.boundingBox()
  const workspaceBox = await workspace.boundingBox()
  expect(sidebarBox.x).toBeGreaterThan(0)
  expect(sidebarBox.y).toBeGreaterThan(0)
  expect(workspaceBox.x).toBeGreaterThan(sidebarBox.x + sidebarBox.width)
  expect(workspaceBox.y).toBeGreaterThan(0)

  for (const surface of [sidebar, workspace]) {
    const radius = await surface.evaluate((element) => parseFloat(getComputedStyle(element).borderRadius))
    expect(radius).toBeGreaterThanOrEqual(20)
  }

  const layout = await readLayout(page)
  expect(layout.document.scrollHeight).toBeLessThanOrEqual(layout.document.clientHeight)
  expect(layout.document.scrollWidth).toBeLessThanOrEqual(layout.document.clientWidth)
  expect(layout.scroll.scrollHeight).toBeGreaterThan(layout.scroll.clientHeight)
  expect(layout.scroll.overflowY).not.toBe('hidden')

  const scrolled = await page.getByTestId('admin-scroll').evaluate((element) => {
    element.scrollTop = element.scrollHeight
    return element.scrollTop
  })
  expect(scrolled).toBeGreaterThan(0)

  expect(layout.nav.scrollWidth).toBeLessThanOrEqual(layout.nav.clientWidth)
  expect(layout.nav.width).toBeLessThanOrEqual(sidebarBox.width)

  const navScrolled = await sidebar.locator('nav').evaluate((element) => {
    element.scrollTop = 120
    return element.scrollTop
  })
  expect(navScrolled).toBeGreaterThan(0)
})

test('la sidebar inicia en 72 px, expande a 280 px y reduce el workspace', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  await mockApi(page)
  await page.goto('/app/admin')
  await expect(page.getByRole('heading', { name: 'Dashboard', level: 1 })).toBeVisible()

  const sidebar = page.getByTestId('admin-sidebar')
  const panel = sidebar.getByTestId('sidebar-panel')
  const workspace = page.getByTestId('admin-workspace')
  const collapsed = await Promise.all([sidebar.boundingBox(), workspace.boundingBox()])
  const [sidebarBefore, workspaceBefore] = collapsed
  expect(sidebarBefore.width).toBeGreaterThanOrEqual(71)
  expect(sidebarBefore.width).toBeLessThanOrEqual(73)

  const workersLabel = panel.getByRole('link', { name: 'Trabajadores' }).getByText('Trabajadores')
  expect(await workersLabel.evaluate((element) => getComputedStyle(element).display)).toBe('none')

  await panel.hover()
  await expect.poll(async () => (await sidebar.boundingBox()).width).toBeGreaterThanOrEqual(279)
  await expect.poll(async () => (await sidebar.boundingBox()).width).toBeLessThanOrEqual(281)
  expect(await workersLabel.evaluate((element) => getComputedStyle(element).display)).not.toBe('none')
  await expect(panel.getByTestId('sidebar-brand').getByText('Gestión documental')).toBeVisible()
  await expect(panel.getByRole('button', { name: 'Cerrar sesión' })).toContainText('Cerrar sesión')
  await expect(panel.getByTestId('sidebar-user')).toContainText('Ada Admin')

  const workspaceExpanded = await workspace.boundingBox()
  expect(workspaceExpanded.x).toBeGreaterThan(workspaceBefore.x + 150)
  expect(workspaceExpanded.width).toBeLessThan(workspaceBefore.width - 150)

  await page.mouse.move(1200, 450)
  await expect.poll(async () => {
    const [sidebarBox, workspaceBox] = await Promise.all([sidebar.boundingBox(), workspace.boundingBox()])
    return Math.max(
      Math.abs(sidebarBox.width - sidebarBefore.width),
      Math.abs(workspaceBox.x - workspaceBefore.x),
      Math.abs(workspaceBox.width - workspaceBefore.width),
    )
  }).toBeLessThanOrEqual(1)
})

test('la sidebar se contrae al salir aunque el enlace conserve el foco', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  await mockApi(page)
  await page.goto('/app/admin')
  await expect(page.getByRole('heading', { name: 'Dashboard', level: 1 })).toBeVisible()

  const sidebar = page.getByTestId('admin-sidebar')
  const panel = sidebar.getByTestId('sidebar-panel')

  await panel.hover()
  await expect.poll(async () => (await sidebar.boundingBox()).width).toBeGreaterThanOrEqual(279)
  await panel.getByRole('link', { name: 'Trabajadores' }).click()
  await expect(page).toHaveURL(/\/app\/admin\/workers$/)
  await expect(panel.getByRole('link', { name: 'Trabajadores' })).toBeFocused()

  await page.mouse.move(1200, 450)
  await expect.poll(async () => (await sidebar.boundingBox()).width).toBeLessThanOrEqual(73)
  await expect(panel.getByRole('link', { name: 'Trabajadores' })).toBeFocused()

  await panel.hover()
  await expect.poll(async () => (await sidebar.boundingBox()).width).toBeGreaterThanOrEqual(279)
  await panel.getByRole('link', { name: 'Trabajadores' }).click()
  await expect(panel.getByRole('link', { name: 'Trabajadores' })).toBeFocused()

  await page.mouse.move(1200, 450)
  await expect.poll(async () => (await sidebar.boundingBox()).width).toBeLessThanOrEqual(73)
})

test('el footer oculta el texto de logout en mini y lo muestra expandido', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  await mockApi(page)
  await page.goto('/app/admin')
  await expect(page.getByRole('heading', { name: 'Dashboard', level: 1 })).toBeVisible()

  const sidebar = page.getByTestId('admin-sidebar')
  const panel = sidebar.getByTestId('sidebar-panel')
  const footer = panel.getByTestId('sidebar-footer')
  const logout = panel.getByRole('button', { name: 'Cerrar sesión' })
  const logoutText = panel.getByText('Cerrar sesión')
  const toggle = panel.getByRole('button', { name: 'Activar modo oscuro' })

  await expect(logout).toBeVisible()
  expect(await logoutText.evaluate((element) => getComputedStyle(element).display)).toBe('none')
  expect(await logout.locator('svg').isVisible()).toBe(true)

  const collapsedBox = await logout.boundingBox()
  expect(Math.abs(collapsedBox.width - 44)).toBeLessThanOrEqual(1)
  expect(Math.abs(collapsedBox.height - 44)).toBeLessThanOrEqual(1)
  expect(await footer.evaluate((element) => element.scrollWidth <= element.clientWidth + 1)).toBe(true)

  await panel.hover()
  await expect.poll(async () => (await sidebar.boundingBox()).width).toBeGreaterThanOrEqual(279)
  await expect(logoutText).toBeVisible()
  await expect(toggle).toBeVisible()
  const [logoutBox, toggleBox] = await Promise.all([logout.boundingBox(), toggle.boundingBox()])
  expect(Math.abs(logoutBox.y - toggleBox.y)).toBeLessThanOrEqual(1)
  expect(await footer.evaluate((element) => element.scrollWidth <= element.clientWidth + 1)).toBe(true)
})

test('la navegación por teclado funciona sin expandir la sidebar', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  await mockApi(page)
  await page.goto('/app/admin')
  await expect(page.getByRole('heading', { name: 'Dashboard', level: 1 })).toBeVisible()

  const sidebar = page.getByTestId('admin-sidebar')
  const panel = sidebar.getByTestId('sidebar-panel')

  await page.keyboard.press('Tab')
  const dashboard = panel.getByRole('link', { name: 'Dashboard' })
  await expect(dashboard).toBeFocused()
  expect(await dashboard.evaluate((element) => element.matches(':focus-visible'))).toBe(true)
  expect((await sidebar.boundingBox()).width).toBeLessThanOrEqual(73)

  await page.keyboard.press('Tab')
  const workers = panel.getByRole('link', { name: 'Trabajadores' })
  await expect(workers).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL(/\/app\/admin\/workers$/)
  await expect(workers).toBeFocused()
  expect((await sidebar.boundingBox()).width).toBeLessThanOrEqual(73)
  await expect(panel.getByRole('button', { name: 'Cerrar sesión' })).toBeVisible()
  await expect(panel.getByRole('button', { name: 'Activar modo oscuro' })).toBeVisible()
})

test.describe('sidebar en dispositivo táctil de escritorio', () => {
  test.use({ hasTouch: true, viewport: { width: 1280, height: 800 } })

  test('se muestra expandida sin depender de hover', async ({ page }) => {
    await mockApi(page)
    await page.goto('/app/admin')
    await expect(page.getByRole('heading', { name: 'Dashboard', level: 1 })).toBeVisible()

    const sidebar = page.getByTestId('admin-sidebar')
    const panel = sidebar.getByTestId('sidebar-panel')
    const sidebarBox = await sidebar.boundingBox()
    expect(sidebarBox.width).toBeGreaterThanOrEqual(279)
    expect(sidebarBox.width).toBeLessThanOrEqual(281)

    const workspaceBox = await page.getByTestId('admin-workspace').boundingBox()
    expect(workspaceBox.x).toBeGreaterThan(sidebarBox.x + sidebarBox.width)
    await expect(panel.getByTestId('sidebar-brand').getByText('Gestión documental')).toBeVisible()
  })
})

test('el shell ocupa el ancho disponible y se limita en monitores ultrapanorámicos', async ({ page }) => {
  await mockApi(page)

  for (const [width, height] of [[1920, 1080], [1648, 900], [1536, 864], [1440, 900]]) {
    await page.setViewportSize({ width, height })
    await page.goto('/app/admin')
    await expect(page.getByRole('heading', { name: 'Dashboard', level: 1 })).toBeVisible()
    const layout = await readLayout(page)
    expect(layout.shell.width, `shell estrecho en ${width}`).toBeGreaterThan(width * 0.96)
    expect(layout.shell.left, `margen excesivo en ${width}`).toBeLessThanOrEqual(24)
    expect(layout.workspace.width / layout.shell.width, `workspace desaprovechado en ${width}`).toBeGreaterThan(0.8)
    expect(layout.document.scrollWidth).toBeLessThanOrEqual(layout.document.clientWidth)
  }

  await page.setViewportSize({ width: 2560, height: 1200 })
  await page.goto('/app/admin')
  await expect(page.getByRole('heading', { name: 'Dashboard', level: 1 })).toBeVisible()
  const layout = await readLayout(page)
  expect(layout.shell.width, 'el shell debe tener un máximo en 2560').toBeLessThanOrEqual(1921)
  expect(layout.shell.left).toBeGreaterThan(200)
  expect(layout.document.scrollWidth).toBeLessThanOrEqual(layout.document.clientWidth)
})

test('el workspace es el único dueño del scroll en todos los anchos', async ({ page }) => {
  test.setTimeout(60_000)
  const widths = [
    [320, 700], [360, 640], [375, 812], [390, 844], [430, 932], [480, 600],
    [640, 600], [768, 768], [820, 768], [860, 768], [861, 768], [900, 768], [960, 540], [1024, 768],
    [1097, 617], [1180, 768], [1280, 800], [1366, 768], [1440, 900], [1536, 864],
    [1648, 900], [1707, 960], [1745, 982], [1920, 1080],
    [1920, 600], [1280, 600], [1024, 500], [768, 600],
  ]
  await mockApi(page)

  for (const [width, height] of widths) {
    await page.setViewportSize({ width, height })
    await page.goto('/app/admin')
    await expect(page.getByRole('heading', { name: 'Dashboard', level: 1 })).toBeVisible()

    const layout = await readLayout(page)
    const label = `${width}x${height}`

    expect(layout.document.scrollHeight, `documento scrollea en ${label}`).toBeLessThanOrEqual(layout.document.clientHeight)
    expect(layout.document.scrollWidth, `scroll horizontal en ${label}`).toBeLessThanOrEqual(layout.document.clientWidth)
    expect(layout.workspace.top, `workspace fuera del viewport en ${label}`).toBeGreaterThanOrEqual(0)
    expect(layout.workspace.bottom, `workspace fuera del viewport en ${label}`).toBeLessThanOrEqual(height)
    expect(layout.scroll.scrollHeight, `contenido sin scroll en ${label}`).toBeGreaterThan(layout.scroll.clientHeight)
    expect(layout.scroll.overflowY, label).toBe('auto')

    if (width >= 861) {
      const sidebar = page.getByTestId('admin-sidebar')
      await expect(sidebar).toBeVisible()
      expect(layout.nav.width, `nav desborda sidebar en ${label}`).toBeLessThanOrEqual(layout.sidebar.width)
      expect(layout.nav.right, `nav desborda sidebar en ${label}`).toBeLessThanOrEqual(layout.sidebar.right + 1)
      expect(layout.nav.scrollWidth, `nav con scroll horizontal en ${label}`).toBeLessThanOrEqual(layout.nav.clientWidth)
    } else {
      await expect(page.getByTestId('admin-sidebar')).toBeHidden()
    }

    const headerTop = await page.getByTestId('admin-workspace').locator('header').first().evaluate((element) => element.getBoundingClientRect().top)
    await page.getByTestId('admin-scroll').evaluate((element) => {
      element.scrollTop = element.scrollHeight
    })
    const after = await readLayout(page)
    expect(after.document.scrollY, `window scrolleó en ${label}`).toBe(0)
    expect(after.lastActivity, `última actividad no alcanzable en ${label}`).toBeTruthy()
    expect(after.lastActivity.bottom, `última actividad recortada en ${label}`).toBeLessThanOrEqual(after.scroll.bottom + 1)
    const headerAfter = await page.getByTestId('admin-workspace').locator('header').first().evaluate((element) => element.getBoundingClientRect().top)
    expect(headerAfter, `header se movió en ${label}`).toBe(headerTop)
  }
})

test('las cuadrículas responden al ancho del workspace, no al del viewport', async ({ page }) => {
  await mockApi(page)

  await page.setViewportSize({ width: 800, height: 768 })
  await page.goto('/app/admin')
  await expect(page.getByRole('heading', { name: 'Dashboard', level: 1 })).toBeVisible()
  expect((await readLayout(page)).kpiColumns).toBe(2)

  await page.setViewportSize({ width: 1180, height: 768 })
  await page.goto('/app/admin')
  await expect(page.getByRole('heading', { name: 'Dashboard', level: 1 })).toBeVisible()
  expect((await readLayout(page)).kpiColumns).toBe(3)

  await page.setViewportSize({ width: 768, height: 768 })
  await page.goto('/app/admin')
  await expect(page.getByRole('heading', { name: 'Dashboard', level: 1 })).toBeVisible()
  expect((await readLayout(page)).kpiColumns).toBe(2)
})

test('PageHeader se apila cuando el workspace es estrecho', async ({ page }) => {
  await mockApi(page)

  await page.setViewportSize({ width: 1024, height: 768 })
  await page.goto('/app/admin')
  await expect(page.getByRole('heading', { name: 'Dashboard', level: 1 })).toBeVisible()
  expect((await readLayout(page)).pageHeaderDirection).toBe('row')

  await page.setViewportSize({ width: 700, height: 768 })
  await page.goto('/app/admin')
  await expect(page.getByRole('heading', { name: 'Dashboard', level: 1 })).toBeVisible()
  expect((await readLayout(page)).pageHeaderDirection).toBe('column')
})

test('la búsqueda y los filtros no colapsan ni desbordan', async ({ page }) => {
  await mockApi(page)

  for (const [width, height] of [[1440, 900], [1024, 768], [768, 768]]) {
    await page.setViewportSize({ width, height })
    await page.goto('/app/admin/workers')
    await expect(page.getByRole('heading', { name: 'Trabajadores', level: 1 })).toBeVisible()

    const input = page.getByPlaceholder('Nombre, correo, área o cargo')
    const select = page.getByLabel('Filtrar por estado')
    const inputBox = await input.boundingBox()
    const selectBox = await select.boundingBox()
    expect(inputBox.width, `buscador colapsado en ${width}`).toBeGreaterThan(200)
    expect(selectBox.width, `filtro desproporcionado en ${width}`).toBeGreaterThan(150)
    expect(selectBox.width, `filtro desbordado en ${width}`).toBeLessThanOrEqual(500)
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width)
  }
})

test('las tablas largas scrollean dentro de su contenedor', async ({ page }) => {
  await mockApi(page)

  for (const [width, height] of [[320, 700], [390, 844], [768, 768]]) {
    await page.setViewportSize({ width, height })
    await page.goto('/app/admin/workers')
    await expect(page.getByRole('heading', { name: 'Trabajadores', level: 1 })).toBeVisible()

    const wrap = page.locator('.table-wrap')
    await expect(wrap).toBeVisible()
    expect(await wrap.evaluate((element) => getComputedStyle(element).overflowX)).toBe('auto')
    expect(await wrap.evaluate((element) => element.scrollWidth)).toBeGreaterThan(await wrap.evaluate((element) => element.clientWidth))
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width)

    const scrolled = await wrap.evaluate((element) => {
      element.scrollLeft = 120
      return element.scrollLeft
    })
    expect(scrolled).toBeGreaterThan(0)
  }
})

test('los textos largos del panel del trabajador no desbordan', async ({ page }) => {
  await mockApi(page, false)

  for (const [path, width, height] of [['/app/profile', 320, 700], ['/app/drive', 390, 844], ['/app', 320, 700], ['/app/jobs', 390, 844]]) {
    await page.setViewportSize({ width, height })
    await page.goto(path)
    await expect(page.locator('h1').first()).toBeVisible()
    expect(await page.evaluate(() => document.documentElement.scrollWidth), `${path} desborda en ${width}`).toBeLessThanOrEqual(width)
  }
})

test('el modal se limita a la altura y desplaza su contenido', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 500 })
  await mockApi(page)
  await page.goto('/app/admin/organization')
  await expect(page.getByRole('heading', { name: 'Áreas y cargos', level: 1 })).toBeVisible()

  await page.getByRole('button', { name: 'Nueva área' }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog).toBeVisible()

  const body = page.getByTestId('modal-body')
  expect(await body.evaluate((element) => element.classList.contains('admin-scroll-container'))).toBeFalsy()
  await body.evaluate((element) => {
    element.innerHTML = '<div style="height: 900px">Contenido extenso</div>'
  })

  const metrics = await dialog.evaluate((element) => {
    const rect = element.getBoundingClientRect()
    const content = element.querySelector('[data-testid="modal-body"]')
    const footer = element.lastElementChild
    return {
      top: rect.top,
      bottom: rect.bottom,
      maxHeight: getComputedStyle(element).maxHeight,
      bodyOverflow: getComputedStyle(content).overflowY,
      bodyScrollable: content.scrollHeight > content.clientHeight,
      footerVisible: footer.getBoundingClientRect().bottom <= rect.bottom + 1,
    }
  })
  expect(metrics.top).toBeGreaterThanOrEqual(0)
  expect(metrics.bottom).toBeLessThanOrEqual(500)
  expect(metrics.maxHeight).not.toBe('none')
  expect(metrics.bodyOverflow).toBe('auto')
  expect(metrics.bodyScrollable).toBeTruthy()
  expect(metrics.footerVisible).toBeTruthy()

  const scrolled = await body.evaluate((element) => {
    element.scrollTop = element.scrollHeight
    return element.scrollTop
  })
  expect(scrolled).toBeGreaterThan(0)
  await expect(page.getByRole('button', { name: 'Guardar' })).toBeVisible()
})

test('el modal de cuenta administrativa oculta la barra y conserva el scroll con rueda', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 500 })
  await mockApi(page)
  await page.goto('/app/admin/workers')
  await expect(page.getByRole('heading', { name: 'Trabajadores', level: 1 })).toBeVisible()

  await page.getByRole('tab', { name: 'Usuarios administrativos' }).click()
  await expect(page.getByTestId('administrative-accounts-toolbar')).toBeVisible()
  await page.getByRole('button', { name: 'Nuevo usuario administrativo' }).click()
  const dialog = page.getByRole('dialog')
  const body = page.getByTestId('modal-body')
  await expect(dialog).toBeVisible()
  await expect(body).toHaveClass(/admin-scroll-container/)

  const metrics = await dialog.evaluate((element) => {
    const rect = element.getBoundingClientRect()
    const content = element.querySelector('[data-testid="modal-body"]')
    const header = element.firstElementChild
    const footer = element.lastElementChild
    return {
      top: rect.top,
      bottom: rect.bottom,
      maxHeight: getComputedStyle(element).maxHeight,
      bodyOverflow: getComputedStyle(content).overflowY,
      scrollbarWidth: getComputedStyle(content).scrollbarWidth,
      webkitScrollbar: getComputedStyle(content, '::-webkit-scrollbar').display,
      bodyScrollable: content.scrollHeight > content.clientHeight,
      horizontalOverflow: content.scrollWidth > content.clientWidth,
      headerVisible: header.getBoundingClientRect().top >= rect.top &&
        header.getBoundingClientRect().bottom <= rect.bottom,
      footerVisible: footer.getBoundingClientRect().bottom <= rect.bottom + 1 &&
        footer.getBoundingClientRect().top >= rect.top,
    }
  })

  expect(metrics.top).toBeGreaterThanOrEqual(0)
  expect(metrics.bottom).toBeLessThanOrEqual(500)
  expect(metrics.maxHeight).not.toBe('none')
  expect(metrics.bodyOverflow).toBe('auto')
  expect(metrics.scrollbarWidth).toBe('none')
  expect(metrics.webkitScrollbar).toBe('none')
  expect(metrics.bodyScrollable).toBeTruthy()
  expect(metrics.horizontalOverflow).toBeFalsy()
  expect(metrics.headerVisible).toBeTruthy()
  expect(metrics.footerVisible).toBeTruthy()
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390)

  expect(await body.evaluate((element) => element.scrollTop)).toBe(0)
  await body.hover()
  await page.mouse.wheel(0, 500)
  await expect.poll(() => body.evaluate((element) => element.scrollTop)).toBeGreaterThan(0)
  await expect(page.getByRole('heading', { name: 'Nuevo usuario administrativo' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Cancelar' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Crear cuenta' })).toBeVisible()

  await page.mouse.wheel(0, -1000)
  await expect.poll(() => body.evaluate((element) => element.scrollTop)).toBe(0)

  await body.hover()
  await page.mouse.wheel(0, 2000)
  await expect(page.getByLabel('Confirmar contraseña')).toBeInViewport()
  await page.getByRole('button', { name: 'Crear cuenta' }).click()
  await expect(page.getByText('Ingrese los nombres.')).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Nuevo usuario administrativo' })).toBeVisible()
})

test('la barra de cuentas administrativas mantiene orden y responsive', async ({ page }) => {
  await mockApi(page)
  for (const [width, height] of [[1440, 900], [1280, 800], [1024, 768], [768, 900], [390, 844], [320, 700]]) {
    await page.setViewportSize({ width, height })
    await page.goto('/app/admin/workers')
    await page.getByRole('tab', { name: 'Usuarios administrativos' }).click()
    const toolbar = page.getByTestId('administrative-accounts-toolbar')
    await expect(toolbar).toBeVisible()
    const order = await toolbar.evaluate((element) => [...element.querySelectorAll(
      '[data-testid="administrative-accounts-search"], [aria-label="Filtrar por rol"], [aria-label="Filtrar por estado"], [data-testid="create-administrative-account-button"]',
    )].map((control) => control.getAttribute('data-testid') || control.getAttribute('aria-label')))
    expect(order, `orden de controles a ${width}px`).toEqual([
      'administrative-accounts-search',
      'Filtrar por rol',
      'Filtrar por estado',
      'create-administrative-account-button',
    ])
    const metrics = await page.evaluate(() => {
      const rect = (selector) => {
        const element = document.querySelector(selector)
        const box = element.getBoundingClientRect()
        return { x: box.x, y: box.y, right: box.right, bottom: box.bottom, width: box.width, height: box.height }
      }
      return {
        toolbar: rect('[data-testid="administrative-accounts-toolbar"]'),
        search: rect('[data-testid="administrative-accounts-search"]'),
        role: rect('[aria-label="Filtrar por rol"]'),
        status: rect('[aria-label="Filtrar por estado"]'),
        button: rect('[data-testid="create-administrative-account-button"]'),
        documentOverflow: document.documentElement.scrollWidth > document.documentElement.clientWidth,
      }
    })
    expect(metrics.documentOverflow, `overflow a ${width}px`).toBeFalsy()
    const sequence = [metrics.search, metrics.role, metrics.status, metrics.button]
    for (const control of sequence) {
      expect(control.x).toBeGreaterThanOrEqual(metrics.toolbar.x - 1)
      expect(control.right).toBeLessThanOrEqual(metrics.toolbar.right + 1)
    }
    if (Math.abs(metrics.search.y - metrics.role.y) <= 2) {
      if (width >= 1440) {
        expect(metrics.search.width, `buscador flexible a ${width}px`).toBeGreaterThan(metrics.role.width * 2)
      } else {
        expect(metrics.search.width, `buscador utilizable a ${width}px`).toBeGreaterThan(120)
      }
    }
    expect(metrics.button.x + metrics.button.width).toBeLessThanOrEqual(metrics.toolbar.right + 1)
  }

  await page.evaluate(() => localStorage.setItem('terra-theme', 'dark'))
  await page.reload()
  await page.getByRole('tab', { name: 'Usuarios administrativos' }).click()
  await expect(page.getByTestId('administrative-accounts-toolbar')).toBeVisible()
  await expect(page.locator('html')).toHaveClass(/dark/)
  expect(await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth)).toBeFalsy()
})

test('la ruta legacy de almacenamiento redirige a trabajos', async ({ page }) => {
  await mockApi(page)
  await page.goto('/app/admin/storage')
  await expect(page).toHaveURL(/\/app\/admin\/jobs$/)
  await expect(page.getByRole('heading', { name: 'Trabajos', level: 1 })).toBeVisible()
})

test('la navegación administrativa conserva todos los módulos y el drawer móvil', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 700 })
  await mockApi(page)
  await page.goto('/app/admin')
  await expect(page.getByTestId('admin-sidebar')).toBeHidden()

  await page.getByLabel('Abrir menú').click()
  const drawer = page.getByTestId('admin-drawer')
  await expect(drawer).toBeVisible()
  for (const label of ['GENERAL', 'ORGANIZACIÓN', 'GESTIÓN DOCUMENTAL', 'CONTROL INSTITUCIONAL', 'CUENTA Y SEGURIDAD']) {
    await expect(drawer.getByRole('heading', { name: label })).toBeVisible()
  }
  for (const label of ['Dashboard', 'Trabajadores', 'Áreas y cargos', 'Conexiones Drive', 'Descargas', 'Trabajos', 'Auditoría', 'Reportes', 'Política', 'Seguridad']) {
    await expect(drawer.getByRole('link', { name: label, exact: true })).toBeVisible()
  }
  await expect(drawer.getByRole('link', { name: 'Almacenamiento' })).toHaveCount(0)
  await expect(drawer.getByRole('button', { name: 'Cerrar sesión' })).toBeVisible()
  await expect(drawer.getByText('Cerrar sesión')).toBeVisible()
  await expect(drawer.getByRole('button', { name: 'Activar modo oscuro' })).toBeVisible()
  expect(await drawer.getByRole('link', { name: 'Dashboard', exact: true }).count()).toBe(1)
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth)
  expect(overflow).toBeFalsy()
})

test('los indicadores del dashboard abren los filtros correspondientes', async ({ page }) => {
  await mockApi(page)
  await page.setViewportSize({ width: 1440, height: 900 })
  await page.goto('/app/admin')

  await expect(page.getByText('Cola con espera prolongada')).toBeVisible()
  await expect(page.getByText('Trabajos esperando autorización')).toBeVisible()
  await expect(page.getByText('Conexiones que requieren reconexión')).toBeVisible()
  await expect(page.getByText('Trabajos fallidos o parciales')).toBeVisible()

  await page.getByRole('link', { name: /Trabajadores activos/ }).click()
  await expect(page).toHaveURL(/\/app\/admin\/workers\?status=active$/)
  await expect(page.getByRole('combobox', { name: 'Filtrar por estado' })).toContainText('Activos')
  await selectOption(page, 'Filtrar por área', longArea)
  await expect(page).toHaveURL(/area_id=a1/)
  await selectOption(page, 'Filtrar por cargo', longPosition)
  await expect(page).toHaveURL(/position_id=p1/)
  await expect(page.getByRole('combobox', { name: 'Filtrar por estado' })).toContainText('Activos')

  await page.goto('/app/admin')
  await page.getByRole('link', { name: /Trabajos en curso/ }).click()
  await expect(page).toHaveURL(/\/app\/admin\/jobs\?status=active$/)
  await expect(page.getByRole('combobox', { name: 'Filtrar por estado' })).toContainText('En curso')

  await page.goto('/app/admin')
  await page.getByRole('link', { name: /Fallidos \/ parciales/ }).click()
  await expect(page).toHaveURL(/\/app\/admin\/jobs\?status=attention$/)
  await expect(page.getByRole('combobox', { name: 'Filtrar por estado' })).toContainText('Fallidos / parciales')

  await page.goto('/app/admin')
  await page.getByRole('link', { name: /Requieren reconexión/ }).click()
  await expect(page).toHaveURL(/\/app\/admin\/connections\?status=reauthorization_required$/)
  await expect(page.getByRole('combobox', { name: 'Filtrar conexiones' })).toContainText('Requieren reconexión')

  await page.goto('/app/admin')
  await page.getByRole('link', { name: 'Revisar cola' }).click()
  await expect(page).toHaveURL(/\/app\/admin\/jobs\?status=queued$/)

  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/app/admin')
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390)
})
