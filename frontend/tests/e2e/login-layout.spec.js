import { expect, test } from '@playwright/test'
import { ADMIN_PERMISSIONS } from '../fixtures/permissions'

test.use({ colorScheme: 'light' })

async function mockTurnstile(page) {
  await page.route('https://challenges.cloudflare.com/**', (route) =>
    route.fulfill({
      status: 200,
      contentType: 'text/javascript',
      body: `
        window.turnstile = {
          render(container, options) {
            window.__turnstileOptions = options;
            if (container) {
              const box = document.createElement('div');
              box.textContent = 'Verificación de seguridad';
              box.style.cssText = 'display:flex;align-items:center;justify-content:center;width:300px;height:65px;border:1px dashed #94a3b8;border-radius:8px;font:12px sans-serif;color:#64748b;background:#f8fafc';
              container.appendChild(box);
            }
            return 1;
          },
          reset() {},
          remove() {},
        };
      `,
    }),
  )
}

test('el login mantiene la jerarquía vertical y no desborda', async ({ page }) => {
  await mockTurnstile(page)

  for (const width of [1920, 1440, 1366, 1024, 768, 390, 360]) {
    await page.setViewportSize({ width, height: width <= 390 ? 844 : 900 })
    await page.goto('/')
    await expect(page.getByRole('heading', { name: 'Iniciar sesión' })).toBeVisible()
    await expect(page.getByRole('heading', { name: 'Trabajadores' })).toBeVisible()
    await expect(page.getByRole('heading', { name: 'Administración' })).toBeVisible()
    await expect(page.getByPlaceholder('Usuario')).toHaveValue('')
    await expect(page.getByText('TERRA', { exact: true })).toHaveCount(0)
    await expect(page.getByText('Gestión documental')).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Continuar con Google' })).toBeVisible()

    const password = page.locator('#password')
    await password.fill('ClaveVisible-123')
    await page.getByRole('button', { name: 'Mostrar contraseña' }).click()
    await expect(password).toHaveAttribute('type', 'text')
    await expect(password).toHaveValue('ClaveVisible-123')
    const geometry = await page.evaluate(() => {
      const input = document.querySelector('#password')
      const button = input.parentElement.querySelector('button[aria-controls="password"]')
      const inputBox = input.getBoundingClientRect()
      const buttonBox = button.getBoundingClientRect()
      return {
        paddingRight: parseFloat(getComputedStyle(input).paddingRight),
        buttonWidth: buttonBox.width,
        inside: buttonBox.left >= inputBox.left && buttonBox.right <= inputBox.right + 1,
      }
    })
    expect(geometry.inside).toBeTruthy()
    expect(geometry.paddingRight).toBeGreaterThanOrEqual(geometry.buttonWidth)
    await page.getByRole('button', { name: 'Ocultar contraseña' }).click()
    await expect(password).toHaveAttribute('type', 'password')

    if (width >= 1024) {
      const contentCenter = await page.evaluate(() => {
        const content = document.querySelector('main > div')
        const rect = content.getBoundingClientRect()
        return (rect.top + rect.bottom) / 2
      })
      const viewportCenter = (await page.viewportSize()).height / 2
      expect(Math.abs(contentCenter - viewportCenter), `centrado a ${width}px`).toBeLessThanOrEqual(90)
    }

    const workers = await page.getByRole('heading', { name: 'Trabajadores' }).boundingBox()
    const admin = await page.getByRole('heading', { name: 'Administración' }).boundingBox()
    const footer = page.getByTestId('login-footer')
    const legal = await page.getByRole('link', { name: 'Política de privacidad' }).boundingBox()
    const note = page.getByTestId('login-google-password-note')
    await expect(note).toBeVisible()
    await expect(note).toContainText('La contraseña de tu cuenta de Google se introduce únicamente en Google.')
    expect(workers.y, `trabajadores antes de administración a ${width}px`).toBeLessThan(admin.y)
    expect(legal.y, `legal debajo de administración a ${width}px`).toBeGreaterThan(admin.y)
    const footerBox = await footer.boundingBox()
    const noteBox = await note.boundingBox()
    expect(noteBox.y, `aviso debajo del footer a ${width}px`).toBeGreaterThanOrEqual(footerBox.y + footerBox.height - 1)
    expect(await footer.getByRole('link').count()).toBe(4)
    for (const link of await footer.getByRole('link').all()) {
      expect(await link.getAttribute('href')).toBeTruthy()
    }
    expect(await note.evaluate((element) => getComputedStyle(element).textAlign)).toBe('center')
    expect(Math.abs((noteBox.x + noteBox.width / 2) - (width / 2)), `aviso centrado a ${width}px`).toBeLessThanOrEqual(2)

    const { client, scroll, cardWidth } = await page.evaluate(() => {
      const card = document.querySelector('main > div > section')
      return {
        client: document.documentElement.clientWidth,
        scroll: document.documentElement.scrollWidth,
        cardWidth: card.getBoundingClientRect().width,
      }
    })
    expect(scroll, `desbordamiento a ${width}px`).toBeLessThanOrEqual(client + 1)
    expect(cardWidth).toBeLessThanOrEqual(460)
  }

  await page.setViewportSize({ width: 1440, height: 1000 })
  await page.goto('/')
  await page.screenshot({ path: '/tmp/terra-login-1440.png' })

  await page.setViewportSize({ width: 390, height: 1200 })
  await page.goto('/')
  await page.screenshot({ path: '/tmp/terra-login-390.png' })

  await page.setViewportSize({ width: 1440, height: 1000 })
  await page.evaluate(() => localStorage.setItem('terra-theme', 'dark'))
  await page.reload()
  await expect(page.getByRole('heading', { name: 'Iniciar sesión' })).toBeVisible()
  await page.locator('#password').fill('Oscura-123')
  await page.getByRole('button', { name: 'Mostrar contraseña' }).click()
  await expect(page.locator('#password')).toHaveAttribute('type', 'text')
  await page.getByRole('button', { name: 'Ocultar contraseña' }).click()
  const darkNote = page.getByTestId('login-google-password-note')
  await expect(darkNote).toBeVisible()
  const contrast = await darkNote.evaluate((element) => {
    const color = getComputedStyle(element).color.match(/[\d.]+/g).slice(0, 3).map(Number)
    const background = getComputedStyle(document.body).backgroundColor.match(/[\d.]+/g).slice(0, 3).map(Number)
    const luminance = (channels) => channels.map((value) => {
      const channel = value / 255
      return channel <= 0.03928 ? channel / 12.92 : ((channel + 0.055) / 1.055) ** 2.4
    }).reduce((sum, value, index) => sum + value * [0.2126, 0.7152, 0.0722][index], 0)
    const first = luminance(color)
    const second = luminance(background)
    return (Math.max(first, second) + 0.05) / (Math.min(first, second) + 0.05)
  })
  expect(contrast).toBeGreaterThanOrEqual(3)
  await page.screenshot({ path: '/tmp/terra-login-dark-1440.png' })
})

test('el aviso de contraseña de Google vive solo en el Login', async ({ page }) => {
  for (const path of [
    '/politica-de-privacidad',
    '/terminos-y-condiciones',
    '/aviso-legal',
    '/politica-de-cookies',
  ]) {
    await page.goto(path)
    await expect(page.getByTestId('login-google-password-note')).toHaveCount(0)
  }

  await page.route('**/api/v1/**', (route) => {
    const path = new URL(route.request().url()).pathname
    if (path.endsWith('/auth/me')) {
      return route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          user: { id: 'admin-1', display_name: 'Ada Admin', email: 'ada@example.test', status: 'active', roles: ['admin'], area_name: 'Sistemas' },
          permissions: ADMIN_PERMISSIONS,
          has_local_credentials: true,
          must_rotate_password: false,
          pending_profile: false,
        }),
      })
    }
    if (path.endsWith('/admin/dashboard')) {
      return route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          active_users: 0, pending_profiles: 0, suspended_users: 0, areas: 0, positions: 0,
          queued_jobs: 0, running_jobs: 0, waiting_authorization_jobs: 0, completed_jobs: 0,
          failed_jobs: 0, stored_bytes: 0, connected_drives: 0, reauth_drives: 0,
          oldest_queue_age_seconds: 0, recent_activity: [],
        }),
      })
    }
    return route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ data: [], pagination: { total: 0 } }),
    })
  })
  await page.goto('/app/admin')
  await expect(page.getByRole('heading', { name: 'Dashboard', level: 1 })).toBeVisible()
  await expect(page.getByTestId('login-google-password-note')).toHaveCount(0)
})
