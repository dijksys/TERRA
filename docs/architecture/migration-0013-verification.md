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

Sin un backup anterior a 0013 no es posible reconstruir el contenido original de
`organization_history` ni demostrar retrospectivamente que cada emparejamiento fue
correcto. El control reforzado de ambigüedad solo se ejecuta en bases que aún no hayan
aplicado 0013; se valida en las pruebas de integración sobre un esquema anterior recreado.
