import { expect, test } from '@playwright/test'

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
    const legal = await page.getByRole('link', { name: 'Política de privacidad' }).boundingBox()
    expect(workers.y, `trabajadores antes de administración a ${width}px`).toBeLessThan(admin.y)
    expect(legal.y, `legal debajo de administración a ${width}px`).toBeGreaterThan(admin.y)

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
  await page.screenshot({ path: '/tmp/terra-login-dark-1440.png' })
})
