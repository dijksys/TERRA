# Verificación de la migración 0013

`schema_migrations` identifica cada migración por nombre y no guarda checksum. Una
instalación que ya aplicó `0013_worker_history_audit_unification.sql` **no vuelve a
ejecutarla** aunque el archivo cambie. No se debe borrar ni recrear
`organization_history` para forzar el control de ambigüedad.

## Instalación existente

Ejecutar solo consultas de lectura:

```sql
SELECT version, applied_at FROM schema_migrations
WHERE version = '0013_worker_history_audit_unification.sql';

SELECT to_regclass('public.organization_history') AS legacy_table;

SELECT count(*) AS eventos_historicos,
       count(DISTINCT metadata_json->>'legacy_organization_history_id') AS registros_enlazados,
       count(*) FILTER (WHERE metadata_json->>'legacy_organization_history_id' IS NULL) AS sin_registro
FROM audit_events
WHERE metadata_json->>'origin' = 'organization_history';

SELECT metadata_json->>'legacy_organization_history_id' AS registro, count(*) AS eventos
FROM audit_events
WHERE metadata_json->>'origin' = 'organization_history'
GROUP BY 1 HAVING count(*) > 1;

SELECT action, metadata_json->>'kind' AS kind, count(*)
FROM audit_events
WHERE metadata_json->>'origin' = 'organization_history'
GROUP BY 1, 2 ORDER BY 1, 2;
```

Resultado esperado:

- `legacy_table` es `NULL`.
- No existen registros legacy duplicados.
- Los eventos de trabajador y las cuentas administrativas históricas aparecen separados.
- Los eventos sin estado no inventan una transición.

## Límite de la verificación

## Evidencia para eventos sin changed_fields

- `user.profile.updated` antiguo solo se acepta si conserva snapshots `before` y `after`.
- `admin.user.updated` antiguo sin snapshots solo se acepta cuando sus metadatos
  demuestran que no hubo transición de estado y los IDs posteriores coinciden.
- Si existe `before` o `after`, ambos son objetos completos con `area` y `position`, y sus
  IDs deben coincidir con `organization_history`.
- Un snapshot incompleto no se considera válido; un `null` explícito sí representa una
  ausencia legítima.

Sin un backup anterior a 0013 no es posible reconstruir el contenido original de
`organization_history` ni demostrar retrospectivamente que cada emparejamiento fue
correcto. El control reforzado de ambigüedad solo se ejecuta en bases que aún no hayan
aplicado 0013; se valida en las pruebas de integración sobre un esquema anterior recreado.

## Indicadores personales y tipos de integridad

Consultas adicionales de solo lectura:

```sql
SELECT count(*) FILTER (
           WHERE COALESCE(metadata_json->'changed_fields', '[]'::jsonb) ? 'first_name'
       ) AS con_nombre,
       count(*) FILTER (
           WHERE COALESCE(metadata_json->'changed_fields', '[]'::jsonb) ? 'last_name'
       ) AS con_apellidos,
       count(*) FILTER (WHERE action = 'user.profile.updated') AS perfil_actualizado
FROM audit_events
WHERE metadata_json->>'origin' = 'organization_history';
```

La verificación distingue:

- **Integridad cuantitativa:** existe un evento enlazado por cada registro original.
- **Integridad referencial:** cada `legacy_organization_history_id` es único y apunta al
  trabajador correcto.
- **Integridad semántica:** los snapshots y `changed_fields` describen el mismo cambio.
  Esta última no puede demostrarse retroactivamente sin el contenido original o un
  backup anterior a 0013.

La versión anterior de 0013 pudo descartar `first_name` y `last_name` al reconstruir
`changed_fields`. Si la consulta devuelve `con_nombre=0` y `con_apellidos=0`, esos
indicadores históricos no son recuperables desde los datos actuales. No se deben
inventar ni crear una migración que simule su recuperación.

## Estados en eventos de perfil

La versión endurecida de 0013 reconstruye `before.status` y `after.status` con esta
prioridad:

1. `metadata_json.before.status` o `metadata_json.after.status`.
2. `metadata_json.previous_status` o `metadata_json.status`.
3. JSON null si ninguna fuente contiene el estado.

`changed_fields.status` se conserva si ya existía o si alguna fuente demuestra una
transición real. La igualdad de estados no genera un cambio ficticio.

En la base local, los siete eventos `user.profile.updated` con
`origin=organization_history` tienen las claves `before.status` y `after.status`
presentes con valor JSON null, sin `previous_status` ni `status` superiores. Esos estados
no son recuperables desde los datos actuales y no se deben inferir con el estado vigente
del trabajador.
