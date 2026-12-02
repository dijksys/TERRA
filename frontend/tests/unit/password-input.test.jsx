import { fireEvent, render, screen, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { PasswordInput } from '../../src/components/ui'

function FormHarness({ onSubmit = vi.fn(), disabled = false, two = false }) {
  return (
    <form onSubmit={onSubmit}>
      <PasswordInput
        id="password"
        name="password"
        autoComplete="current-password"
        defaultValue="Secreta-123"
        disabled={disabled}
        aria-label="Contraseña"
      />
      {two ? (
        <PasswordInput
          id="confirm"
          name="confirm"
          autoComplete="new-password"
          defaultValue="Secreta-456"
          aria-label="Confirmar contraseña"
        />
      ) : null}
      <button type="submit">Enviar</button>
    </form>
  )
}

describe('PasswordInput', () => {
  it('inicia oculto, alterna visibilidad y conserva el valor', () => {
    render(<FormHarness />)
    const input = screen.getByLabelText('Contraseña')
    expect(input).toHaveAttribute('type', 'password')
    expect(input).toHaveValue('Secreta-123')

    const button = screen.getByRole('button', { name: 'Mostrar contraseña' })
    fireEvent.click(button)
    expect(input).toHaveAttribute('type', 'text')
    expect(input).toHaveValue('Secreta-123')
    expect(button).toHaveAttribute('aria-label', 'Ocultar contraseña')
    expect(button).toHaveAttribute('aria-pressed', 'true')
    expect(button).toHaveAttribute('aria-controls', 'password')

    fireEvent.click(button)
    expect(input).toHaveAttribute('type', 'password')
    expect(input).toHaveValue('Secreta-123')
    expect(button).toHaveAttribute('aria-pressed', 'false')
  })

  it('no envía el formulario y soporta foco de teclado', () => {
    const onSubmit = vi.fn((event) => event.preventDefault())
    render(<FormHarness onSubmit={onSubmit} />)
    const button = screen.getByRole('button', { name: 'Mostrar contraseña' })
    button.focus()
    expect(button).toHaveFocus()
    fireEvent.click(button)
    expect(onSubmit).not.toHaveBeenCalled()
    expect(screen.getByLabelText('Contraseña')).toHaveAttribute('type', 'text')
  })

  it('deshabilita el control con el campo y conserva autocomplete', () => {
    render(<FormHarness disabled />)
    const input = screen.getByLabelText('Contraseña')
    expect(input).toBeDisabled()
    expect(input).toHaveAttribute('autocomplete', 'current-password')
    expect(screen.getByRole('button', { name: 'Mostrar contraseña' })).toBeDisabled()
  })

  it('mantiene estado independiente entre instancias', () => {
    render(<FormHarness two />)
    const password = screen.getByLabelText('Contraseña')
    const confirm = screen.getByLabelText('Confirmar contraseña')
    const [first, second] = screen.getAllByRole('button', { name: 'Mostrar contraseña' })

    fireEvent.click(first)
    expect(password).toHaveAttribute('type', 'text')
    expect(confirm).toHaveAttribute('type', 'password')
    expect(within(first.closest('.relative')).getByLabelText('Ocultar contraseña')).toBeInTheDocument()
    expect(second).toHaveAttribute('aria-pressed', 'false')
  })
})
