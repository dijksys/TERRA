# Arquitectura del backend

## Organización

```
backend/
├── cmd/
│   ├── api/main.go        # HTTP
│   ├── worker/main.go     # cola y transferencias
│   ├── bootstrap/main.go  # primer administrador
│   └── migrate/main.go    # migraciones dentro del contenedor API
├── internal/
│   ├── auth/              # identidad, sesiones, CSRF, Turnstile, RBAC
│   ├── users/
│   ├── organization/
│   ├── drive/             # OAuth documental + adaptador Drive v3
│   ├── downloads/         # trabajos, cola, worker, progreso y archivos
│   ├── realtime/          # WebSocket, hub, LISTEN/NOTIFY y suscripciones
│   ├── reports/           # catálogo, filtros, PDF y XLSX institucionales
│   ├── storage/
│   ├── admin/
│   ├── audit/
│   ├── platform/
│   │   ├── config, db, apperr, httpx, logx, crypto,
│   │   ├── password, ratelimit, migrate, oauthstate,
│   │   ├── googleoauth, principal, validate
│   └── server/router.go
└── migrations/
```

Los módulos exponen tipos de dominio, un repositorio PostgreSQL y un servicio de casos de uso.
Los handlers traducen HTTP ↔ casos de uso; no contienen SQL ni reglas de negocio.

## Dependencias

```mermaid
flowchart TD
    server --> auth
    server --> users
    server --> organization
    server --> drive
    server --> downloads
    server --> admin
    server --> reports
    auth --> users
    auth --> platform
    users --> organization
    drive --> users
    downloads --> drive
    downloads --> storage
    admin --> users
    admin --> organization
    admin --> drive
    admin --> downloads
    reports --> audit
    reports --> organization
    reports --> downloads
    organization --> audit
    auth --> audit
    drive --> audit
    downloads --> audit
```

`principal` no importa módulos de dominio, evitando ciclos. `drive` no decide autorización
administrativa; eso vive en `downloads.Create` y en las políticas HTTP.

## Frontend ↔ backend

| Contrato | Ubicación |
|---|---|
| Rutas | `internal/server/router.go` |
| DTOs de respuesta | tipos con tags JSON en cada módulo |
| Errores | `apperr` → `{"error":{code,message,fields}}` |
| Tiempo real | `realtime.Service` (`GET /api/v1/realtime`) |
| Resumen de trabajos | `downloads.Repository.Summary` (`GET /api/v1/download-jobs/summary`) |
| Búsqueda de trabajadores | `users.Repository.List` (`GET /api/v1/admin/users`) |
| Descarga de documentos | `downloads.Handler.FileContent` (`GET /api/v1/files/{id}/content`) |
| Reportes institucionales | `reports.Handler` (`GET /api/v1/admin/reports`) |
| OpenAPI | `docs/api/openapi.yaml` |

## Reglas de diseño aplicadas

- `context.Context` en todas las operaciones de I/O.
- Errores tipados y traducción única a HTTP.
- Retornos tempranos y funciones pequeñas.
- Interfaces orientadas al consumidor solo donde hay variación real (p. ej. `httpx.Middleware`).
- SQL en repositorios, no en handlers.
- Migraciones con restricciones; reglas críticas también en PostgreSQL.
- Logger estructurado con `service` y `request_id`.
- Sin estado crítico en memoria: solo rate limits y el limitador de cuota (proceso único).

## Historial de trabajadores

`admin.Service.UpdateUser` y `users.Service.UpdateOwnProfile` abren una transacción,
bloquean al trabajador con `SELECT ... FOR UPDATE`, comparan snapshots reales y escriben el
evento con `audit.Repository.RecordTx` antes del commit. Si la auditoría falla, la
actualización se revierte. `audit.Repository.ListWorkerActivity` filtra por objetivo y
acción sobre `audit_events`, sanea los snapshots y alimenta el campo `activity` del detalle
sin crear una segunda fuente de datos ni exigir permisos de auditoría adicionales.

## Reportes

`internal/reports` mantiene un catálogo cerrado de cinco informes (`workers`, `downloads`,
`drive_connections`, `audit`, `organization`). El repositorio contiene el SQL; el servicio
valida filtros, resuelve el alcance desde `principal.Current()` y coordina exportaciones;
los handlers solo traducen HTTP. La auditoría reutiliza `audit.Repository` con su allowlist
y sanitización. Las exportaciones se generan bajo demanda con `gpdf` (PDF A4, tablas
multipágina con cabecera repetida y numeración) y `excelize/v2` (hojas Resumen/Datos,
formatos de fecha y número, filtros y panel congelado). El límite es 20 000 filas por
exportación; no se trunca silenciosamente.

La entrega de un archivo exige que `admin.report.exported` se haya persistido mediante
`audit.Repository.RecordStrict`; si falla la serialización o PostgreSQL, el documento no se
entrega. Las vistas previas no generan eventos. `APP_TIMEZONE` (por defecto
`America/Lima`) define los límites inclusivos `>= from` y `< toExclusive` y la hora local
mostrada en PDF/XLSX; el nombre técnico del archivo conserva UTC.

El límite de 20 000 filas mantiene la generación XLSX en memoria con Excelize. La prueba de
referencia `BenchmarkBuildXLSXMaxRows` mide aproximadamente 0,35 s y 110 MB en el entorno
local; no se aumenta el límite ni se introduce streaming sin una necesidad medida superior.

## Enlaces originales y manifiestos

`drive_nodes.web_view_link` conserva el enlace devuelto por Google en `webViewLink`; solo se
persisten URLs HTTPS de dominios `*.google.com`, sin credenciales y sin reconstruirlas. En el
escaneo, el worker copia ese valor validado a `download_items.source_web_view_link`, que actúa
como snapshot histórico del trabajo. `UpsertNodeWithLink` devuelve el enlace efectivo tras
el COALESCE (nuevo válido o último conocido), evitando consultas adicionales por archivo.
La repetición del escaneo no sobrescribe un enlace ya guardado y solo completa valores nulos.

`GET /api/v1/download-jobs/{id}/items/export?format=csv|pdf` genera el manifiesto completo sin
depender de la paginación ni del filtro de la interfaz. CSV usa `encoding/csv` con BOM UTF-8 y
neutraliza fórmulas en nombres; PDF usa gpdf con anotaciones `/Link` y acciones `/URI` reales.
La exportación se audita obligatoriamente como `download_job.items.exported` mediante
`RecordStrict`; si falla la auditoría no se entrega el archivo.

## Worker

- Procesa un trabajo a la vez; dentro usa un pool acotado por `WORKER_CONCURRENCY`.
- El límite por cuenta se comparte mediante `AccountLimiter` en el proceso.
- Heartbeat cada `WORKER_HEARTBEAT_SECONDS`; lease de `WORKER_LEASE_SECONDS`.
- La cancelación se detecta en el heartbeat y aborta `context` (incluye transferencia).
- Los errores se clasifican en transitorios, permanentes y reautenticación.
- Un lease perdido no modifica el trabajo; el nuevo propietario continúa.
- Cada elemento conserva el `webViewLink` observado durante el escaneo, incluido si luego se
  omite o falla; nunca se reconstruye a partir del identificador.

## Configuración

`config.Load()` valida todo al arrancar: `POSTGRES_*` (construye el DSN interno), `SESSION_SECRET`,
OAuth, Turnstile y una clave AES de 32 bytes. La distribución local no exige HTTPS.
