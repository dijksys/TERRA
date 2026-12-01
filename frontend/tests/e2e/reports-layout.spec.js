import { expect, test } from '@playwright/test'
import { ADMIN_PERMISSIONS } from '../fixtures/permissions'
import { selectOption } from './helpers/select'

const admin = {
  id: '11111111-1111-4111-8111-111111111111',
  display_name: 'Ada Admin',
  email: 'ada@example.test',
  status: 'active',
  roles: ['admin'],
  area_name: 'Sistemas',
}

const catalog = {
  data: [
    { id: 'workers', title: 'Trabajadores', description: 'Estado actual de los trabajadores registrados y su distribución.', uses_period: true, period_field: 'Fecha de registro', statuses: ['active', 'suspended'], scope: 'institutional' },
    { id: 'downloads', title: 'Actividad de descargas', description: 'Trabajos, contadores y volumen procesado.', uses_period: true, period_field: 'Fecha de creación', statuses: ['completed', 'failed'], scope: 'institutional' },
    { id: 'drive_connections', title: 'Conexiones de Drive', description: 'Estado de las conexiones y reautorizaciones.', uses_period: true, period_field: 'Fecha de conexión', statuses: ['connected'], scope: 'institutional' },
    { id: 'audit', title: 'Auditoría institucional', description: 'Trazabilidad según el alcance autorizado.', uses_period: true, period_field: 'Fecha del acontecimiento', statuses: [], scope: 'institutional' },
    { id: 'organization', title: 'Resumen organizacional', description: 'Catálogo actual de áreas, cargos y trabajadores.', uses_period: false, statuses: ['active'], scope: 'institutional' },
  ],
  areas: [
    { id: 'area-1', name: 'Recursos Humanos', status: 'active' },
    { id: 'area-2', name: 'Sistemas', status: 'inactive' },
  ],
}

const workersPreview = {
  report: 'workers',
  title: 'Trabajadores',
  scope: 'institutional',
  period_label: 'Todo el periodo',
  area_label: 'Todas las áreas',
  columns: [
    { key: 'name', label: 'Trabajador', type: 'text' },
    { key: 'area', label: 'Área', type: 'text' },
    { key: 'status', label: 'Estado', type: 'text' },
    { key: 'created_at', label: 'Registro', type: 'date' },
  ],
  data: [
    { id: 'worker-1', name: 'María Rodríguez', area: 'Recursos Humanos', status: 'active', created_at: '2026-11-01T10:00:00Z' },
  ],
  summary: [
    { label: 'Trabajadores', value: '1' },
    { label: 'Activos', value: '1' },
  ],
  pagination: { page: 1, page_size: 25, total: 1 },
}

async function mockReports(page, permissions = ADMIN_PERMISSIONS, user = admin) {
  let lastPreview = ''
  await page.route('**/api/v1/**', (route) => {
    const url = new URL(route.request().url())
    const path = url.pathname
    const json = (body, status = 200) => route.fulfill({ status, contentType: 'application/json', body: JSON.stringify(body) })
    if (path.endsWith('/auth/me')) {
      return json({ user, permissions, has_local_credentials: true, must_rotate_password: false, pending_profile: false })
    }
    if (path === '/api/v1/admin/reports') return json(catalog)
    if (path.endsWith('/preview')) {
      lastPreview = url.search
      return json(workersPreview)
    }
    if (path.includes('/export')) {
      const format = url.searchParams.get('format')
      return route.fulfill({
        status: 200,
        contentType: format === 'xlsx' ? 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' : 'application/pdf',
        headers: { 'Content-Disposition': `attachment; filename="terra-workers.${format}"` },
        body: format === 'xlsx' ? 'XLSX' : '%PDF-1.4',
      })
    }
    if (/\/admin\/areas\/[^/]+\/positions$/.test(path)) {
      return json({ data: [{ id: 'position-1', name: 'Analista' }] })
    }
    return json({ data: [], pagination: { total: 0 } })
  })
  return { lastPreview: () => lastPreview }
}

test('Reportes presenta catálogo, filtros, resultados y exportaciones', async ({ page }) => {
  const state = await mockReports(page)
  await page.goto('/app/admin/reports')
  await expect(page.getByRole('heading', { name: 'Reportes', level: 1 })).toBeVisible()
  await expect(page.getByRole('button', { name: /Trabajadores/ })).toBeVisible()
  await expect(page.getByRole('button', { name: /Auditoría institucional/ })).toBeVisible()
  await expect(page.getByText('María Rodríguez')).toBeVisible()
  await expect(page.getByText('Alcance institucional')).toBeVisible()

  await expect(page.getByRole('link', { name: 'Descargar PDF' })).toHaveAttribute('href', /\/admin\/reports\/workers\/export\?format=pdf/)
  await expect(page.getByRole('link', { name: 'Exportar Excel' })).toHaveAttribute('href', /format=xlsx/)

  await selectOption(page, 'Área', 'Recursos Humanos')
  await selectOption(page, 'Estado', 'Activo')
  await page.getByRole('button', { name: 'Aplicar' }).click()
  await expect.poll(() => state.lastPreview()).toContain('area_id=area-1')
  await expect.poll(() => state.lastPreview()).toContain('status=active')

  const pdfDownload = page.waitForEvent('download')
  await page.getByRole('link', { name: 'Descargar PDF' }).click()
  expect((await pdfDownload).suggestedFilename()).toBe('terra-workers.pdf')

  const xlsxDownload = page.waitForEvent('download')
  await page.getByRole('link', { name: 'Exportar Excel' }).click()
  expect((await xlsxDownload).suggestedFilename()).toBe('terra-workers.xlsx')
})

test('filtra la auditoría por acción y conserva el filtro en las descargas', async ({ page }) => {
  const state = await mockReports(page)
  await page.goto('/app/admin/reports')
  await page.getByRole('button', { name: /Auditoría institucional/ }).click()
  await page.getByLabel('Acción').fill('admin.report.exported')
  await page.getByRole('button', { name: 'Aplicar' }).click()
  await expect.poll(() => state.lastPreview()).toContain('action=admin.report.exported')
  await expect(page.getByRole('link', { name: 'Descargar PDF' })).toHaveAttribute('href', /action=admin.report.exported/)
  await expect(page.getByRole('link', { name: 'Exportar Excel' })).toHaveAttribute('href', /action=admin.report.exported/)
})

test('Reportes se adapta a móvil y True Black sin overflow', async ({ page }) => {
  await mockReports(page)
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/app/admin/reports')
  await expect(page.getByRole('heading', { name: 'Reportes', level: 1 })).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth)).toBeFalsy()

  await page.evaluate(() => localStorage.setItem('terra-theme', 'dark'))
  await page.reload()
  await expect(page.getByRole('heading', { name: 'Reportes', level: 1 })).toBeVisible()
  await expect(page.locator('html')).toHaveClass(/dark/)
  const colors = await page.evaluate(() => {
    const card = document.querySelector('.card')
    return { body: getComputedStyle(document.body).backgroundColor, card: getComputedStyle(card).backgroundColor }
  })
  expect(colors.body).toBe('rgb(0, 0, 0)')
  expect(colors.card).toBe('rgb(16, 16, 16)')
  expect(await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth)).toBeFalsy()
})

test('un trabajador no accede al módulo de Reportes', async ({ page }) => {
  await mockReports(page, ['me.read', 'me.profile.write', 'me.jobs.read'], {
    id: 'user-1', display_name: 'Tra Bajador', email: 'tra@example.test', status: 'active', roles: ['user'], area_name: 'Sistemas',
  })
  await page.goto('/app/admin/reports')
  await expect(page.getByText('Acceso no autorizado')).toBeVisible()
  await expect(page.getByTestId('worker-sidebar').getByRole('link', { name: 'Reportes' })).toHaveCount(0)
})
