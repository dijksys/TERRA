import { expect, test } from '@playwright/test'
import { ADMIN_PERMISSIONS, WORKER_PERMISSIONS } from '../fixtures/permissions'

const adminUser = {
  id: 'admin-1',
  display_name: 'Ada Admin',
  email: 'ada@example.test',
  status: 'active',
  roles: ['admin'],
  area_name: 'Sistemas',
}

const workerUser = {
  ...adminUser,
  id: 'worker-1',
  display_name: 'Tra Bajador',
  email: 'worker@example.test',
  roles: ['user'],
}

const policy = {
  version: '2026-01',
  published_at: '2026-01-01T10:00:00Z',
  content: Array.from(
    { length: 80 },
    (_, index) => `Cláusula ${index + 1}: contenido institucional para validar el desplazamiento interno.`,
  ).join('\n\n'),
}

const auditEvent = {
  id: 1,
  action: 'auth.admin.login',
  actor_name: 'Ada Admin',
  actor_user_id: '11111111-1111-4111-8111-111111111111',
  target_type: 'user',
  target_id: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',
  metadata: {},
  created_at: '2026-11-07T18:00:00Z',
}

const areas = Array.from({ length: 30 }, (_, index) => ({
  id: `area-${index + 1}`,
  name: `Área institucional ${index + 1}`,
  status: 'active',
}))

const workers = Array.from({ length: 6 }, (_, index) => ({
  id: `worker-${index}`,
  display_name: `Trabajador con nombre institucional extenso ${index + 1}`,
  email: `trabajador.extenso.${index + 1}@municipio.gob.mx`,
  area_name: 'Secretaría de Administración y Finanzas Municipales',
  position_name: 'Coordinación de Modernización Administrativa',
  status: index % 2 === 0 ? 'active' : 'suspended',
  last_login_at: '2026-11-07T18:00:00Z',
}))

async function mockApi(page, role = 'admin', policyData = policy) {
  await page.route('**/api/v1/**', (route) => {
    const path = new URL(route.request().url()).pathname
    if (path.endsWith('/auth/me')) {
      return route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          user: role === 'user' ? workerUser : adminUser,
          permissions: role === 'user' ? WORKER_PERMISSIONS : ADMIN_PERMISSIONS,
          has_local_credentials: role !== 'user',
          must_rotate_password: false,
          pending_profile: false,
        }),
      })
    }
    if (path.endsWith('/public/policy')) {
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(policyData) })
    }
    if (path.endsWith('/me/drive/connection')) {
      return route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          connection: {
            status: 'connected',
            google_email: 'worker@example.test',
            connected_at: '2026-01-01T10:00:00Z',
            last_refreshed_at: '2026-11-07T18:00:00Z',
            scopes: 'https://www.googleapis.com/auth/drive.readonly',
            has_refresh_token: true,
            policy_consent_version: policy.version,
            policy_consent_at: '2026-11-07T18:00:00Z',
          },
          policy: policyData,
        }),
      })
    }
    if (path.endsWith('/admin/audit-events')) {
      return route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ data: [auditEvent], pagination: { page: 1, page_size: 25, total: 1 } }),
      })
    }
    if (path.endsWith('/admin/areas')) {
      return route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ data: areas, pagination: { total: areas.length } }),
      })
    }
    if (path.endsWith('/admin/users')) {
      return route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ data: workers, pagination: { total: workers.length } }),
      })
    }
    return route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ data: [], pagination: { total: 0 } }),
    })
  })
}

async function scrollbarState(locator) {
  return locator.evaluate((element) => ({
    overflowX: getComputedStyle(element).overflowX,
    overflowY: getComputedStyle(element).overflowY,
    scrollbarWidth: getComputedStyle(element).scrollbarWidth,
    webkitScrollbar: getComputedStyle(element, '::-webkit-scrollbar').display,
    scrollHeight: element.scrollHeight,
    clientHeight: element.clientHeight,
    scrollWidth: element.scrollWidth,
    clientWidth: element.clientWidth,
  }))
}

async function expectHiddenScrollbar(locator) {
  const state = await scrollbarState(locator)
  expect(state.scrollbarWidth).toBe('none')
  expect(state.webkitScrollbar).toBe('none')
  return state
}

async function scrollVertically(locator) {
  const scrolled = await locator.evaluate((element) => {
    element.scrollTop = Math.min(120, element.scrollHeight - element.clientHeight)
    return element.scrollTop
  })
  expect(scrolled).toBeGreaterThan(0)
}

test('viewport, body, #root y descendientes ocultan la barra global', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 })
  await mockApi(page)
  await page.goto('/app/admin')
  await expect(page.getByRole('heading', { name: 'Dashboard', level: 1 })).toBeVisible()

  const styles = await page.evaluate(() => {
    const measure = (element) => ({
      scrollbarWidth: getComputedStyle(element).scrollbarWidth,
      webkitScrollbar: getComputedStyle(element, '::-webkit-scrollbar').display,
    })
    return {
      html: measure(document.documentElement),
      body: measure(document.body),
      root: measure(document.getElementById('root')),
      descendant: measure(document.querySelector('#root main')),
    }
  })

  for (const style of Object.values(styles)) {
    expect(style.scrollbarWidth).toBe('none')
    expect(style.webkitScrollbar).toBe('none')
  }

  const cssSource = await page.request.get(`${new URL(page.url()).origin}/src/styles/index.css`)
  expect(await cssSource.text()).toContain('-ms-overflow-style')

  const result = await page.evaluate(async () => {
    const probe = document.createElement('div')
    probe.style.height = '1800px'
    document.body.appendChild(probe)
    const before = {
      scrollHeight: document.documentElement.scrollHeight,
      clientHeight: document.documentElement.clientHeight,
    }
    window.scrollTo(0, 120)
    await new Promise((resolve) => requestAnimationFrame(resolve))
    const scrollY = window.scrollY
    window.scrollTo(0, 0)
    probe.remove()
    return { before, scrollY }
  })

  expect(result.before.scrollHeight).toBeGreaterThan(result.before.clientHeight)
  expect(result.scrollY).toBeGreaterThan(0)
})

test('los portales fuera de #root ocultan la barra y conservan scroll', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 })
  await mockApi(page)
  await page.goto('/app/admin')
  await expect(page.getByRole('heading', { name: 'Dashboard', level: 1 })).toBeVisible()

  const result = await page.evaluate(() => {
    const portal = document.createElement('div')
    portal.style.cssText = 'position:fixed;left:0;top:0;width:120px;height:90px;overflow-y:auto;'
    const content = document.createElement('div')
    content.style.height = '600px'
    content.textContent = 'Contenido de portal'
    portal.appendChild(content)
    document.body.appendChild(portal)

    const style = getComputedStyle(portal)
    const webkitScrollbar = getComputedStyle(portal, '::-webkit-scrollbar').display
    const metrics = {
      scrollbarWidth: style.scrollbarWidth,
      webkitScrollbar,
      scrollHeight: portal.scrollHeight,
      clientHeight: portal.clientHeight,
    }
    portal.scrollTop = 180
    metrics.scrollTop = portal.scrollTop
    portal.remove()
    return metrics
  })

  expect(result.scrollHeight).toBeGreaterThan(result.clientHeight)
  expect(result.scrollbarWidth).toBe('none')
  expect(result.webkitScrollbar).toBe('none')
  expect(result.scrollTop).toBeGreaterThan(0)
})

test('workspace y navegación ocultan la barra y conservan scroll vertical', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 500 })
  await mockApi(page)
  await page.goto('/app/admin/workers')
  await expect(page.getByRole('heading', { name: 'Trabajadores', level: 1 })).toBeVisible()

  const workspace = page.getByTestId('admin-scroll')
  await workspace.evaluate((element) => {
    const block = document.createElement('div')
    block.style.height = '900px'
    element.querySelector('main').appendChild(block)
  })
  const workspaceState = await expectHiddenScrollbar(workspace)
  expect(workspaceState.overflowY).toBe('auto')
  expect(workspaceState.scrollHeight).toBeGreaterThan(workspaceState.clientHeight)
  await scrollVertically(workspace)

  const navigation = page.locator('.app-sidebar-navigation')
  await navigation.evaluate((element) => {
    const block = document.createElement('div')
    block.style.height = '900px'
    element.appendChild(block)
  })
  const navigationState = await expectHiddenScrollbar(navigation)
  expect(navigationState.overflowY).toBe('auto')
  expect(navigationState.scrollHeight).toBeGreaterThan(navigationState.clientHeight)
  await scrollVertically(navigation)
})

test('el modal global oculta la barra y mantiene el scroll del cuerpo', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 500 })
  await mockApi(page)
  await page.goto('/app/admin/organization')
  await expect(page.getByRole('heading', { name: 'Áreas y cargos', level: 1 })).toBeVisible()
  await page.getByRole('button', { name: 'Nueva área' }).click()

  const body = page.getByTestId('modal-body')
  await expect(body).toHaveClass(/scrollbar-hidden/)
  await body.evaluate((element) => {
    element.innerHTML = '<div style="height: 900px">Contenido extenso</div>'
  })
  const state = await expectHiddenScrollbar(body)
  expect(state.overflowY).toBe('auto')
  expect(state.scrollHeight).toBeGreaterThan(state.clientHeight)
  await scrollVertically(body)
})

test('el modal de auditoría conserva scroll y barra oculta', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  await mockApi(page)
  await page.goto('/app/admin/audit')
  await expect(page.getByRole('heading', { name: 'Auditoría', level: 1 })).toBeVisible()
  await page.getByRole('button', { name: 'Ver detalle de Inicio de sesión administrativo' }).click()

  const body = page.getByTestId('audit-detail-body')
  await expect(body).toHaveClass(/admin-scroll-container/)
  await body.evaluate((element) => {
    const block = document.createElement('div')
    block.style.height = '900px'
    element.appendChild(block)
  })
  const state = await expectHiddenScrollbar(body)
  expect(state.overflowY).toBe('auto')
  expect(state.scrollHeight).toBeGreaterThan(state.clientHeight)
  await scrollVertically(body)
})

test('política, textarea y select usan la utilidad global', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  await mockApi(page)
  await page.goto('/app/admin/policy')
  await expect(page.getByRole('heading', { name: 'Política institucional', level: 1 })).toBeVisible()

  const documentBody = page.locator('div.scrollbar-hidden').filter({ hasText: 'Cláusula 1:' }).first()
  const documentState = await expectHiddenScrollbar(documentBody)
  expect(documentState.overflowY).toBe('auto')
  expect(documentState.scrollHeight).toBeGreaterThan(documentState.clientHeight)
  await scrollVertically(documentBody)

  const textarea = page.getByLabel('Contenido aprobado')
  await expect(textarea).toHaveClass(/scrollbar-hidden/)
  await textarea.fill(
    Array.from({ length: 120 }, (_, index) => `Línea de contenido ${index + 1}`).join('\n'),
  )
  const textareaState = await expectHiddenScrollbar(textarea)
  expect(textareaState.scrollHeight).toBeGreaterThan(textareaState.clientHeight)
  await scrollVertically(textarea)

  await page.goto('/app/admin/workers')
  await expect(page.getByRole('heading', { name: 'Trabajadores', level: 1 })).toBeVisible()
  await page.getByRole('combobox', { name: 'Filtrar por área' }).click()
  const viewport = page.locator('.select-viewport')
  await expect(viewport).toBeVisible()
  await expect(viewport).toHaveClass(/scrollbar-hidden/)
  await expect(page.getByRole('option', { name: 'Área institucional 30' })).toBeVisible()
  const viewportState = await expectHiddenScrollbar(viewport)
  expect(viewportState.overflowY).toBe('auto')
  expect(viewportState.scrollHeight).toBeGreaterThan(viewportState.clientHeight)
  await scrollVertically(viewport)
})

test('el drawer móvil conserva scroll vertical sin barra', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 500 })
  await mockApi(page)
  await page.goto('/app/admin')
  await page.getByLabel('Abrir menú').click()

  const drawer = page.getByTestId('admin-drawer')
  await expect(drawer).toBeVisible()
  const navigation = drawer.locator('.app-sidebar-navigation')
  await navigation.evaluate((element) => {
    const block = document.createElement('div')
    block.style.height = '900px'
    element.appendChild(block)
  })

  const state = await expectHiddenScrollbar(navigation)
  expect(state.overflowY).toBe('auto')
  expect(state.scrollHeight).toBeGreaterThan(state.clientHeight)
  await scrollVertically(navigation)
  await expect(drawer.getByRole('button', { name: 'Cerrar sesión' })).toBeVisible()
})

test('el acordeón de política separa encabezado y contenido sin scroll interno', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  await mockApi(page, 'user')
  await page.goto('/app/drive')
  await expect(page.getByRole('heading', { name: 'Conexión de Google Drive', level: 1 })).toBeVisible()

  const details = page.locator('details').filter({ hasText: 'Leer el contenido de la política' })
  const summary = details.locator('summary')
  const content = details.locator('div').last()
  await expect(summary).toBeVisible()
  expect(await details.evaluate((element) => element.open)).toBe(false)
  await expect(content).toBeHidden()

  const consentBefore = await page.getByText(/Aceptó esta versión el/).textContent()
  await summary.click()
  await expect(content).toBeVisible()
  expect(await details.evaluate((element) => element.open)).toBe(true)

  const [summaryBox, contentBox] = await Promise.all([summary.boundingBox(), content.boundingBox()])
  const gap = contentBox.y - (summaryBox.y + summaryBox.height)
  expect(gap, 'separación entre encabezado y contenido').toBeGreaterThanOrEqual(10)
  expect(gap, 'separación entre encabezado y contenido').toBeLessThanOrEqual(14)
  expect(contentBox.width).toBeLessThanOrEqual(summaryBox.width + 1)

  const style = await content.evaluate((element) => {
    const computed = getComputedStyle(element)
    return {
      maxHeight: computed.maxHeight,
      overflowY: computed.overflowY,
      whiteSpace: computed.whiteSpace,
      borderRadius: computed.borderRadius,
      borderWidth: computed.borderTopWidth,
      background: computed.backgroundColor,
      color: computed.color,
      scrollHeight: element.scrollHeight,
      clientHeight: element.clientHeight,
    }
  })
  expect(style.maxHeight).toBe('none')
  expect(style.overflowY).toBe('visible')
  expect(style.scrollHeight).toBeLessThanOrEqual(style.clientHeight + 1)
  expect(style.whiteSpace).toBe('pre-wrap')
  expect(style.borderRadius).not.toBe('0px')
  expect(parseFloat(style.borderWidth)).toBeGreaterThan(0)
  expect(style.color).not.toBe(style.background)
  expect(await content.textContent()).toBe(policy.content)

  const summaryBackground = await summary.evaluate((element) => getComputedStyle(element).backgroundColor)
  expect(style.background).not.toBe(summaryBackground)

  await page.waitForTimeout(250)
  const chevronRotation = await summary.locator('svg').evaluate((element) => {
    const computed = getComputedStyle(element)
    return `${computed.rotate} ${computed.transform}`
  })
  expect(chevronRotation).toContain('180deg')
  expect(await page.getByText(/Aceptó esta versión el/).textContent()).toBe(consentBefore)

  const overflow = await page.evaluate(() => ({
    scrollWidth: document.documentElement.scrollWidth,
    clientWidth: document.documentElement.clientWidth,
  }))
  expect(overflow.scrollWidth).toBeLessThanOrEqual(overflow.clientWidth)

  await summary.click()
  await expect(content).toBeHidden()
  await page.waitForTimeout(250)
  const closedRotation = await summary.locator('svg').evaluate((element) => {
    const computed = getComputedStyle(element)
    return `${computed.rotate} ${computed.transform}`
  })
  expect(closedRotation.trim()).toBe('none none')
})

test('la altura del contenido se adapta a políticas cortas y extensas en todos los tamaños', async ({ page }) => {
  const shortPolicy = {
    ...policy,
    content: 'Política breve aprobada.\n\nSegundo párrafo con una sola línea.',
  }
  const measure = async () => {
    const content = page.locator('details').filter({ hasText: 'Leer el contenido de la política' }).locator('div').last()
    await content.locator('..').locator('summary').click()
    return content.evaluate((element) => ({
      height: element.getBoundingClientRect().height,
      textHeight: element.scrollHeight,
      maxHeight: getComputedStyle(element).maxHeight,
      overflowY: getComputedStyle(element).overflowY,
    }))
  }

  await mockApi(page, 'user', shortPolicy)
  await page.goto('/app/drive')
  for (const width of [1440, 768, 390]) {
    await page.setViewportSize({ width, height: 900 })
    const short = await measure()
    expect(short.height, `política corta a ${width}px`).toBeLessThan(160)
    expect(Math.abs(short.height - short.textHeight)).toBeLessThanOrEqual(3)
    expect(short.maxHeight).toBe('none')
    expect(short.overflowY).toBe('visible')
    await page.locator('details').filter({ hasText: 'Leer el contenido de la política' }).locator('summary').click()
    const overflow = await page.evaluate(() => ({
      scrollWidth: document.documentElement.scrollWidth,
      clientWidth: document.documentElement.clientWidth,
    }))
    expect(overflow.scrollWidth, `desbordamiento a ${width}px`).toBeLessThanOrEqual(overflow.clientWidth)
  }

  await page.unroute('**/api/v1/**')
  await mockApi(page, 'user')
  await page.evaluate(() => localStorage.setItem('terra-theme', 'dark'))
  await page.reload()
  await expect(page.locator('html')).toHaveClass(/dark/)
  const long = await measure()
  expect(long.height).toBeGreaterThan(1000)
  expect(Math.abs(long.height - long.textHeight)).toBeLessThanOrEqual(3)
  expect(long.maxHeight).toBe('none')
  expect(long.overflowY).toBe('visible')
})

test('el contenido de la política no desborda con cadenas largas', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 800 })
  await mockApi(page, 'user', { ...policy, content: `Inicio ${'X'.repeat(400)} fin` })
  await page.goto('/app/drive')
  await page.getByText('Leer el contenido de la política').click()
  const content = page.locator('details').filter({ hasText: 'Leer el contenido de la política' }).locator('div').last()
  await expect(content).toContainText('fin')
  const overflow = await content.evaluate((element) => ({
    scrollWidth: element.scrollWidth,
    clientWidth: element.clientWidth,
  }))
  expect(overflow.scrollWidth).toBeLessThanOrEqual(overflow.clientWidth)
  const documentOverflow = await page.evaluate(() => ({
    scrollWidth: document.documentElement.scrollWidth,
    clientWidth: document.documentElement.clientWidth,
  }))
  expect(documentOverflow.scrollWidth).toBeLessThanOrEqual(documentOverflow.clientWidth)
})

test('las tablas conservan scroll horizontal sin barra visible', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await mockApi(page)
  await page.goto('/app/admin/workers')
  await expect(page.getByRole('heading', { name: 'Trabajadores', level: 1 })).toBeVisible()

  const wrap = page.locator('.table-wrap')
  const state = await expectHiddenScrollbar(wrap)
  expect(state.overflowX).toBe('auto')
  expect(state.scrollWidth).toBeGreaterThan(state.clientWidth)
  const scrolled = await wrap.evaluate((element) => {
    element.scrollLeft = 120
    return element.scrollLeft
  })
  expect(scrolled).toBeGreaterThan(0)
})

test('la utilidad de scrollbar es independiente del tema', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 500 })
  await mockApi(page)
  await page.goto('/app/admin/workers')
  await page.evaluate(() => localStorage.setItem('terra-theme', 'dark'))
  await page.reload()
  await expect(page.locator('html')).toHaveClass(/dark/)

  const workspace = page.getByTestId('admin-scroll')
  await workspace.evaluate((element) => {
    const block = document.createElement('div')
    block.style.height = '900px'
    element.querySelector('main').appendChild(block)
  })
  const state = await expectHiddenScrollbar(workspace)
  expect(state.scrollHeight).toBeGreaterThan(state.clientHeight)
  await scrollVertically(workspace)
})

const extensivePolicy = {
  ...policy,
  content: Array.from({ length: 100 }, (_, index) => {
    const clause = index + 1
    return [
      `Cláusula ${clause}: disposición institucional sobre la gestión documental y el resguardo de la información.`,
      'La institución conserva la titularidad de los documentos y define los plazos de retención aplicables a cada serie documental.',
      'El consentimiento OAuth no sustituye la aprobación de esta política ni las obligaciones de conservación y auditoría.',
    ].join('\n\n')
  }).join('\n\n'),
}

async function policyPanel(page) {
  const details = page.locator('details').filter({ hasText: 'Leer el contenido de la política' })
  if (!(await details.evaluate((element) => element.open))) {
    await details.locator('summary').click()
  }
  return details.locator('div').last()
}

async function lastClauseInView(page, content, text) {
  return content.evaluate(
    (element, clause) => {
      const walker = document.createTreeWalker(element, NodeFilter.SHOW_TEXT)
      let node
      while ((node = walker.nextNode())) {
        const index = node.nodeValue.indexOf(clause)
        if (index >= 0) {
          const range = document.createRange()
          range.setStart(node, index)
          range.setEnd(node, index + clause.length)
          const box = range.getBoundingClientRect()
          const workspace = document.querySelector('[data-testid="worker-scroll"]')
          return {
            top: box.top,
            bottom: box.bottom,
            workspaceTop: workspace.getBoundingClientRect().top,
            workspaceBottom: workspace.getBoundingClientRect().bottom,
            viewportBottom: window.innerHeight,
          }
        }
      }
      return null
    },
    text,
  )
}

test('una política de 100 cláusulas crece sin scroll interno y se recorre con el workspace', async ({ browser }) => {
  test.setTimeout(180_000)
  const viewports = [
    { width: 1440, height: 900, name: '1440x900' },
    { width: 1024, height: 768, name: '1024x768' },
    { width: 768, height: 900, name: '768x900' },
    { width: 390, height: 844, name: '390x844' },
    { width: 360, height: 800, name: '360x800' },
  ]

  for (const theme of ['light', 'dark']) {
    for (const viewport of viewports) {
      const context = await browser.newContext({
        viewport: { width: viewport.width, height: viewport.height },
        hasTouch: viewport.width <= 390,
        isMobile: viewport.width <= 390,
      })
      await context.addInitScript((value) => localStorage.setItem('terra-theme', value), theme)
      const page = await context.newPage()
      const label = `${viewport.name} ${theme}`
      await mockApi(page, 'user', extensivePolicy)
      await page.goto('/app/drive')
      await expect(page.getByRole('heading', { name: 'Conexión de Google Drive', level: 1 })).toBeVisible()
      await page.getByText('Leer el contenido de la política').click()

      const content = await policyPanel(page)
      await expect(content).toContainText('Cláusula 100')
      const workspace = page.getByTestId('worker-scroll')

      const contentState = await content.evaluate((element) => {
        const computed = getComputedStyle(element)
        return {
          maxHeight: computed.maxHeight,
          overflowY: computed.overflowY,
          scrollHeight: element.scrollHeight,
          clientHeight: element.clientHeight,
          height: element.getBoundingClientRect().height,
          scrollWidth: element.scrollWidth,
          clientWidth: element.clientWidth,
        }
      })
      expect(contentState.maxHeight, label).toBe('none')
      expect(contentState.overflowY, label).toBe('visible')
      expect(Math.abs(contentState.scrollHeight - contentState.clientHeight), label).toBeLessThanOrEqual(2)
      expect(contentState.height, label).toBeGreaterThan(viewport.height)
      expect(contentState.scrollWidth, label).toBeLessThanOrEqual(contentState.clientWidth)

      const innerScroll = await content.evaluate((element) => {
        element.scrollTop = 500
        return element.scrollTop
      })
      expect(innerScroll, `scroll interno en ${label}`).toBe(0)

      const workspaceState = await expectHiddenScrollbar(workspace)
      expect(workspaceState.overflowY, label).toBe('auto')
      expect(workspaceState.scrollHeight, label).toBeGreaterThan(workspaceState.clientHeight)

      const box = await content.boundingBox()
      await workspace.evaluate((element) => {
        element.scrollTop = 0
      })
      await page.mouse.move(box.x + box.width / 2, Math.min(box.y + 120, viewport.height - 80))
      await page.mouse.wheel(0, 600)
      await page.waitForTimeout(150)
      const wheelScroll = await workspace.evaluate((element) => element.scrollTop)
      expect(wheelScroll, `rueda en ${label}`).toBeGreaterThan(0)
      expect(await content.evaluate((element) => element.scrollTop), `scroll interno tras rueda en ${label}`).toBe(0)

      if (viewport.width <= 390) {
        const client = await context.newCDPSession(page)
        await workspace.evaluate((element) => {
          element.scrollTop = 0
        })
        await client.send('Emulation.setTouchEmulationEnabled', { enabled: true, maxTouchPoints: 1 })
        const touchX = Math.round(box.x + box.width / 2)
        await client.send('Input.dispatchTouchEvent', {
          type: 'touchStart',
          touchPoints: [{ x: touchX, y: Math.round(viewport.height * 0.7) }],
        })
        for (let y = Math.round(viewport.height * 0.68); y >= viewport.height * 0.35; y -= 40) {
          await client.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: [{ x: touchX, y }] })
        }
        await client.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] })
        await page.waitForTimeout(300)
        const touchScroll = await workspace.evaluate((element) => element.scrollTop)
        expect(touchScroll, `gesto táctil en ${label}`).toBeGreaterThan(0)
        expect(await content.evaluate((element) => element.scrollTop), `scroll interno tras toque en ${label}`).toBe(0)
      }

      await content.evaluate((element) => element.scrollIntoView({ block: 'end' }))
      const lastClause = await lastClauseInView(page, content, 'Cláusula 100')
      expect(lastClause, `última cláusula en ${label}`).not.toBeNull()
      expect(lastClause.bottom, `última cláusula visible en ${label}`).toBeLessThanOrEqual(
        Math.min(lastClause.workspaceBottom, lastClause.viewportBottom) + 1,
      )
      expect(lastClause.top, `última cláusula dentro del área visible en ${label}`).toBeGreaterThanOrEqual(
        lastClause.workspaceTop - 1,
      )

      await page.waitForTimeout(400)
      await workspace.evaluate((element) => {
        element.scrollTop = 0
      })
      await page.waitForTimeout(100)
      expect(await workspace.evaluate((element) => element.scrollTop), `retorno al inicio en ${label}`).toBe(0)

      const overflow = await page.evaluate(() => ({
        scrollWidth: document.documentElement.scrollWidth,
        clientWidth: document.documentElement.clientWidth,
      }))
      expect(overflow.scrollWidth, `desbordamiento horizontal en ${label}`).toBeLessThanOrEqual(overflow.clientWidth)
      await context.close()
    }
  }
})
