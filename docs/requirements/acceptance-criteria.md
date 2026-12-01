# Criterios de aceptación — distribución local

## Arquitectura

- [x] Un único `deploy/compose.yaml`.
- [x] Exactamente `web`, `api`, `worker`, `db`.
- [x] API y worker comparten imagen con comandos independientes.
- [x] `web` usa Vite dev server y proxy `/api`/WebSocket.
- [x] API monta documentos en solo lectura; worker en escritura.
- [x] PostgreSQL usa volumen persistente.
- [x] Reiniciar el stack conserva base y documentos.
- [x] Migraciones y bootstrap se ejecutan dentro de `api`.
- [x] No se requieren Go, Node, npm ni PostgreSQL en el host.

## Identidad

- [ ] Login Google y onboarding con una cuenta real (requiere redirect URIs).
- [x] Login administrativo emite sesión y cookies; CSRF obligatorio.
- [x] Turnstile inválido es rechazado.
- [x] Rate limit responde 429.
- [x] Bootstrap idempotente; no sobrescribe credenciales.
- [x] Suspensión invalida sesiones.
- [x] Cargo de otra área o inactivo rechazado.

## Drive

- [ ] Dos cuentas reales conectadas y árboles reconstruidos (manual).
- [x] Autorización con `drive.readonly`, `offline`, `consent`, PKCE y state.
- [x] Verificación del `sub` de Google.
- [x] Token inválido → `reauthorization_required` y `waiting_authorization`.
- [x] Paginación y exclusión de papelera.
- [x] Exportación nativa y descarga binaria implementadas.
- [x] Shortcuts sin ciclos ni duplicación.

## Descargas

- [x] Creación HTTP 202 sin descargar en la petición.
- [x] Trabajo independiente del navegador.
- [x] Cola con `SKIP LOCKED`, lease y recuperación.
- [x] Idempotency-Key repetida devuelve el mismo trabajo.
- [x] Cancelación en cola y transferencia.
- [x] Estados parciales/completados correctos.
- [ ] Reinicio a mitad de transferencia con Drive real (manual).
- [x] Estructura original y carpetas vacías.
- [x] Snapshots independientes.

## Almacenamiento

- [x] Traversal, rutas absolutas y symlinks rechazados por pruebas.
- [x] Colisiones con sufijo determinista.
- [x] `.part` no se publica como final.
- [x] SHA-256 y MD5 cuando existe.
- [x] Acceso 401/403 correcto.
- [x] Acceso administrativo auditado.

## Interfaz

- [x] Rutas separadas por rol.
- [x] Selector de carpetas y solapamiento.
- [x] Dashboard, historial, almacenamiento y auditoría.
- [x] WebSocket, reconexión y fallback REST.
- [x] Estados loading/empty/error/partial/completed.
- [x] Responsive.
- [x] E2E Playwright dentro de Docker.

## Reportes

- [x] Catálogo cerrado de cinco informes con filtros validados en backend.
- [x] Permisos completos para admin/read_only y operacionales para moderator.
- [x] Trabajadores sin acceso a la ruta ni a los endpoints.
- [x] Vista previa paginada con resumen, tabla y estados loading/empty/error.
- [x] Exportación PDF y XLSX con los mismos filtros y alcance.
- [x] PDF institucional A4, cabecera/pie, tabla multipágina y numeración.
- [x] XLSX con hojas Resumen/Datos, filtros, panel congelado y formatos.
- [x] Límite explícito de 20 000 filas, sin truncamiento silencioso.
- [x] Exportaciones auditadas obligatoriamente como `admin.report.exported`; sin auditoría no hay archivo.
- [x] Vistas previas sin eventos de auditoría.
- [x] Moderador solo ve exportaciones operacionales; admin/solo lectura ven ambas.
- [x] Filtros de fecha y generación documental usan `APP_TIMEZONE` (America/Lima).
- [x] Navegación y ruta protegidas por permisos; responsive y True Black.
- [x] Pruebas backend de alcance, filtros, cabeceras y generación de archivos.
- [x] Pruebas frontend de catálogo, filtros, exportaciones y estados.

## Enlaces originales y manifiestos

- [x] `drive_nodes.web_view_link` y `download_items.source_web_view_link` conservan el enlace original.
- [x] El worker lo guarda para archivos completados, pendientes, omitidos y fallidos.
- [x] El enlace se valida como HTTPS de dominio Google y no se reconstruye.
- [x] El detalle separa Abrir en Google Drive de la descarga local.
- [x] CSV exporta todos los elementos, con BOM, escape y prevención de fórmulas.
- [x] PDF exporta el manifiesto con enlaces `/Link` y `/URI` reales y varias páginas.
- [x] Las exportaciones se auditan obligatoriamente y se limitan de forma explícita.
- [x] La migración 0012 se aplica sobre una base existente y hace backfill de valores disponibles.

## Pruebas

- [x] Backend unit + `go vet` en `api`.
- [x] Backend integration con `terra_test` aislado.
- [x] Frontend unit e integration con Vitest/RTL.
- [x] Frontend lint, build y cobertura.
- [x] E2E Playwright + Chromium en `web`.
- [x] `./terra test all` ejecutado.
- [x] Resultados en `artifacts/`.

## Operación

- [x] `./terra` con check, doctor, build, init, up, down, restart, status, logs,
  shell, db, migrate, bootstrap, test, backup, restore, help.
- [x] Recuperación tras eliminar contenedores conservando el volumen.
- [x] `down --remove` conserva volúmenes.
- [x] Copia de seguridad, verificación y restauración local.
- [x] `bash -n` y ShellCheck sin advertencias.
- [x] Documentación en `docs/development/`.
- [x] Compose sin configuración productiva ni staging.
- [x] `frontend/Dockerfile` orientado al servidor de desarrollo Vite.
- [x] `backend/Dockerfile` con target `production` para validación técnica de la
  imagen runtime, sin release ni despliegue.
- [x] `.env.example` exclusivamente local.
- [x] `.env.production.example` eliminado.
- [x] CI Docker-only valida el target `production` del backend; no publica ni despliega.
