import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react'
import { api } from '../services/api'
import { isAdministrativeAccount, isWorkerAccount } from '../features/auth/roles'

const AuthContext = createContext(null)

export function AuthProvider({ children }) {
  const [user, setUser] = useState(null)
  const [permissions, setPermissions] = useState([])
  const [mustRotate, setMustRotate] = useState(false)
  const [hasLocalCredentials, setHasLocalCredentials] = useState(false)
  const [pendingProfile, setPendingProfile] = useState(false)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(null)
  const refreshPromiseRef = useRef(null)
  const userRef = useRef(null)

  const clear = useCallback(() => {
    userRef.current = null
    setUser(null)
    setPermissions([])
    setMustRotate(false)
    setHasLocalCredentials(false)
    setPendingProfile(false)
  }, [])

  const apply = useCallback((data) => {
    userRef.current = data.user
    setUser(data.user)
    setPermissions(data.permissions || [])
    setMustRotate(Boolean(data.must_rotate_password))
    setHasLocalCredentials(Boolean(data.has_local_credentials))
    setPendingProfile(Boolean(data.pending_profile))
  }, [])

  const refresh = useCallback(async () => {
    if (refreshPromiseRef.current) return refreshPromiseRef.current
    const request = (async () => {
      try {
        const data = await api.get('/auth/me')
        apply(data)
        setError(null)
        return data
      } catch (err) {
        if (err.status === 401 || err.status === 403) {
          clear()
        } else {
          setError(err)
        }
        return null
      } finally {
        setLoading(false)
        refreshPromiseRef.current = null
      }
    })()
    refreshPromiseRef.current = request
    return request
  }, [apply, clear])

  // Aplica el perfil confirmado por el PATCH sin aceptar roles ni permisos del cuerpo.
  const syncProfile = useCallback((updated) => {
    const current = userRef.current
    if (!current || !updated) return false
    const merged = { ...current }
    for (const field of ['first_name', 'last_name', 'display_name', 'area_id', 'area_name',
      'position_id', 'position_name', 'status', 'updated_at']) {
      if (Object.prototype.hasOwnProperty.call(updated, field)) merged[field] = updated[field]
    }
    userRef.current = merged
    setUser(merged)
    if (Object.prototype.hasOwnProperty.call(updated, 'status')) {
      setPendingProfile(updated.status === 'pending_profile')
    }
    setError(null)
    return true
  }, [])

  useEffect(() => {
    refresh()
  }, [refresh])

  const logout = useCallback(async () => {
    try {
      await api.post('/auth/logout')
    } catch {
      // Puede que la sesión ya no exista; el estado local se limpia de todos modos.
    } finally {
      clear()
    }
  }, [clear])

  const value = useMemo(
    () => ({
      user,
      permissions,
      mustRotate,
      hasLocalCredentials,
      pendingProfile,
      loading,
      error,
      refresh,
      apply,
      syncProfile,
      logout,
      clear,
      isAdmin: Boolean(user?.roles?.includes('admin')),
      isAdministrative: isAdministrativeAccount(user),
      isWorker: isWorkerAccount(user),
      can: (permission) => permissions.includes(permission),
    }),
    [user, permissions, mustRotate, hasLocalCredentials, pendingProfile, loading, error, refresh, apply,
      syncProfile, logout, clear],
  )

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>
}

export function useAuth() {
  const context = useContext(AuthContext)
  if (!context) throw new Error('useAuth must be used inside AuthProvider')
  return context
}
