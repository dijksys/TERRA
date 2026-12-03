# Requisitos funcionales

Convención: `RF-xx` se referencia en pruebas y criterios de aceptación.

## Identidad y acceso

| ID | Requisito | Implementación |
|---|---|---|
| RF-01 | Trabajadores inician sesión con Google; identidad por `sub`. | `auth.CompleteLogin` |
| RF-02 | El correo debe estar verificado cuando se usa como contacto. | `auth.CompleteLogin` |
| RF-03 | Onboarding obligatorio: nombres, apellidos, área y cargo. | `/me/profile`, `ProfileForm` |
| RF-04 | Errores específicos por campo y cargo dependiente del área. | Validación backend + UI |
| RF-05 | Administradores usan credenciales locales con Argon2id y Turnstile. | `/auth/admin/login` |
| RF-06 | Rotación obligatoria de la contraseña inicial. | `must_rotate_password` |
| RF-07 | Sesiones server-side con cookie HttpOnly, SameSite y CSRF. | `sessions`, `RequireAuth` |
| RF-08 | Suspender/desactivar invalida sesiones y conserva historial. | Trigger PostgreSQL |
| RF-09 | Primer administrador por bootstrap idempotente de un solo uso. | `cmd/bootstrap` |

## Organización y autorización

| ID | Requisito | Implementación |
|---|---|---|
| RF-10 | CRUD lógico de áreas y cargos; no borrado físico de elementos asociados. | `organization` |
| RF-11 | Un cargo pertenece a un área; el cargo del usuario debe pertenecer a su área. | FK compuesta + validación |
| RF-12 | Los cambios de estado, área y cargo generan un único evento con actor, fecha y snapshots. | `audit_events` + `RecordTx` |
| RF-13 | Roles de sistema `admin`/`user`, separados de los cargos. | `system_roles`, `user_roles` |
| RF-14 | Todos los permisos se verifican en backend. | `RequireAuth/Active/Admin` + checks por recurso |

## Google Drive

| ID | Requisito | Implementación |
|---|---|---|
| RF-15 | Login y autorización documental son procesos OAuth separados. | Dos flujos y redirect URIs |
| RF-16 | Solo `drive.readonly`; no `drive.file` ni escritura. | Configuración + verificación de scope |
| RF-17 | La cuenta Drive debe coincidir con el `sub` de la sesión. | `CompleteConnect` |
| RF-18 | Refresh tokens cifrados en servidor, nunca en el navegador. | AES-256-GCM |
| RF-19 | Estados de conexión `connected`, `reauthorization_required`, `revoked`, `error`. | `drive_connections.status` |
| RF-20 | Desconectar revoca el token y bloquea nuevos trabajos. | `DELETE /me/drive/connection` |
| RF-21 | Política institucional versionada aceptada personalmente por el trabajador. | `policy_versions`, `drive_connections` |
| RF-22 | Exploración paginada de Mi unidad, excluyendo papelera. | `API.ListChildren` |
| RF-23 | Selector administrativo de carpetas con validación de pertenencia. | `Browse`, `PathToRoot` |
| RF-24 | Atajos resueltos sin ciclos ni duplicación de contenido. | Referencia registrada, sin recorrido |
| RF-25 | Exportación Docs→DOCX, Sheets→XLSX, Slides→PPTX; Vids fuera del MVP. | `ExportMime`, `OpenDownload` |

## Descargas

| ID | Requisito | Implementación |
|---|---|---|
| RF-26 | Crear trabajo valida permisos, conexión, política, alcance y capacidad; responde 202. | `downloads.Create` |
| RF-27 | Modalidades: Mi unidad completa y carpetas seleccionadas. | `scope_type` |
| RF-28 | Normalizar raíces solapadas conservando solo la padre. | `NormalizeRoots` |
| RF-29 | Cola persistente en PostgreSQL con `SKIP LOCKED`. | `ClaimNext` |
| RF-30 | Lease, heartbeat y recuperación de trabajos abandonados. | `lease_expires_at`, worker |
| RF-31 | Idempotencia por `Idempotency-Key`. | Índice único + replay |
| RF-32 | Cancelación en cola, exploración, transferencia y reintento. | `cancel_requested`, context |
| RF-33 | Reintentos con backoff, jitter, `Retry-After` y máximo de intentos. | `handleItemError` |
| RF-34 | Limitación de inicio por cuenta compartida entre trabajos. | `AccountLimiter` |
| RF-35 | Estados de trabajo y elementos definidos en la especificación. | `domain.go` |
| RF-36 | Un trabajo no se marca completado con elementos incompletos. | Verificación final |
| RF-37 | Un error individual no detiene innecesariamente el trabajo. | Fallos por elemento + estado parcial |

## Almacenamiento

| ID | Requisito | Implementación |
|---|---|---|
| RF-38 | Clasificación área/cargo/trabajador/snapshot por IDs estables. | `storage.JobRoot` |
| RF-39 | Preservar la estructura original desde Mi unidad. | Segmentos + `Mi unidad` |
| RF-40 | Conservar carpetas vacías. | `EnsureDir` durante scan |
| RF-41 | No sobrescribir snapshots de otros trabajos. | Path con `job-<uuid>` |
| RF-42 | Sanitizar nombres, bloquear traversal, rutas absolutas, symlinks y nombres reservados. | `storage` + tests |
| RF-43 | Colisiones con sufijo determinista por ID de Drive. | `UniqueName` |
| RF-44 | Escritura `.part` + streaming + SHA-256 + rename atómico. | Worker |
| RF-45 | Documentos accesibles solo por API autenticada y auditada, desde el detalle del trabajo. | `/files/{id}/content` |

Los listados globales `/admin/storage` y `/me/stored-files` fueron retirados. La
tabla `stored_files` y el pipeline de escritura se conservan; la navegación de
archivos se realiza desde los trabajos y snapshots.

## Administración, progreso y auditoría

| ID | Requisito | Implementación |
|---|---|---|
| RF-46 | Dashboard con métricas operativas. | `/admin/dashboard` |
| RF-47 | Historial de trabajos con filtros y detalle. | `/download-jobs`, UI |
| RF-48 | Progreso real por bytes y tiempo real por WebSocket; REST como fuente de verdad y respaldo. | `/api/v1/realtime`, `download_job_progress` |
| RF-49 | Auditoría de operaciones sensibles sin secretos ni contenido. | `audit_events` |
| RF-50 | Panel del trabajador limitado a sus propios recursos. | Checks de propietario/solicitante |

## Reportes institucionales

| ID | Requisito | Implementación |
|---|---|---|
| RF-51 | Catálogo cerrado de informes: trabajadores, descargas, conexiones, auditoría y organización. | `reports.catalog` |
| RF-52 | Permisos completos y operacionales independientes para consulta y exportación. | `admin.reports.*` en RBAC |
| RF-53 | El alcance se resuelve en backend desde los permisos; el cliente no puede elevarlo. | `reports.Service.scopeFor` |
| RF-54 | Vista previa y exportación comparten filtros, validación y alcance. | `reports.Service.Preview/Export` |
| RF-55 | Exportaciones PDF/XLSX con cabeceras de descarga, límite explícito y auditoría `admin.report.exported`. | `reports.buildPDF`, `reports.buildXLSX` |
| RF-56 | La auditoría operacional conserva allowlist y sanitización; el resumen organizacional es institucional. | `audit.Repository`, `reports.allowedForScope` |
| RF-57 | Toda exportación exige persistir `admin.report.exported`; si falla la auditoría no se entrega el archivo. | `audit.RecordStrict`, `reports.Service.Export` |
| RF-58 | Las vistas previas no generan eventos de auditoría. | `reports.Service.Preview` |
| RF-59 | El moderador solo consulta exportaciones operacionales; las institucionales se excluyen por `metadata.scope`. | `audit.Repository.List` |
| RF-60 | `APP_TIMEZONE` define los límites de fecha y la hora local de PDF/XLSX. | `config.Timezone`, `httpx.ParseDateRange` |
| RF-61 | El informe de auditoría admite filtro de acción exacta en vista previa y exportación. | handler/frontend de reportes |
| RF-62 | Cada elemento conserva el `webViewLink` original validado como snapshot histórico. | migración 0012, worker y `download_items` |
| RF-63 | El detalle permite abrir el original en Drive y descargar el archivo local de forma independiente. | `JobDetailPage` |
| RF-64 | Cada trabajo exporta manifiesto completo CSV/PDF con enlaces clicables y auditoría obligatoria. | `downloads/export*`, `download_job.items.exported` |
